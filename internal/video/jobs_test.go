package video

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/google/uuid"
)

func localJobsFixture(t *testing.T) (*Jobs, *sql.DB) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	ctx := context.Background()
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "rendering")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	jobs, err := NewJobs(db, filepath.Join(root, "rendering"))
	if err != nil {
		t.Fatal(err)
	}
	return jobs, db
}
func admitLocalJob(t *testing.T, jobs *Jobs) LocalJob {
	t.Helper()
	job, err := jobs.Admit(context.Background(), "owner", uuid.NewString(), uuid.NewString(), strings.Repeat("a", 64), json.RawMessage(`{"generated":true}`))
	if err != nil {
		t.Fatal(err)
	}
	return job
}
func generatedArtifact(t *testing.T) *Artifact {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "output.mp4")
	body := []byte("....ftypisom....generated encoded pixels")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return &Artifact{File: file, Bytes: int64(len(body)), SHA: hex.EncodeToString(sum[:]), MIME: "video/mp4", Width: 1280, Height: 720, Duration: 400, directory: root}
}
func TestKnownLocalRenderResultSurvivesSQLFailureAndReopenWithoutExecution(t *testing.T) {
	jobs, db := localJobsFixture(t)
	ctx := context.Background()
	job := admitLocalJob(t, jobs)
	job, err := jobs.Claim(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	artifact := generatedArtifact(t)
	defer artifact.Close()
	if _, err := db.Exec("CREATE TRIGGER synthetic_render_projection_failure BEFORE UPDATE ON galgame_export_jobs WHEN NEW.media IS NOT NULL BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Seal(ctx, job, artifact, "Generated.mp4"); err == nil {
		t.Fatal("SQL failure not exercised")
	}
	prior, err := jobs.Get(ctx, job.Owner, job.ID)
	if err != nil || prior.Status != "running" || prior.Outcome != nil {
		t.Fatal("SQL rollback changed job", err)
	}
	dir, err := jobs.folder(job.Owner, job.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "result.json")); err != nil {
		t.Fatal("acknowledgement was lost", err)
	}
	db.Exec("DROP TRIGGER synthetic_render_projection_failure")
	reopened, err := NewJobs(db, jobs.root)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	settled, err := reopened.Reconcile(ctx, job.Owner, job.ID)
	if err != nil || settled.Status != "completed" || settled.Outcome == nil || settled.Outcome.Media.SHA != artifact.SHA {
		t.Fatal("known render result not recovered", settled, err)
	}
	file, err := reopened.OpenOutput(ctx, settled)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if err := reopened.Release(ctx, settled); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Release(ctx, settled); err != nil {
		t.Fatal("release replay", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "output.mp4")); !os.IsNotExist(err) {
		t.Fatal("registered output staging not removed", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "result.json")); err != nil {
		t.Fatal("release erased exact outcome", err)
	}
}

func TestUnacknowledgedLocalExecutionInterruptsAndLegacyJobsRemainUntouched(t *testing.T) {
	jobs, db := localJobsFixture(t)
	ctx := context.Background()
	job := admitLocalJob(t, jobs)
	job, err := jobs.Claim(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	legacy := admitLocalJob(t, jobs)
	if _, err := db.Exec("UPDATE galgame_export_jobs SET request_path='/_internal/v1/legacy-render',status='running',assertion='legacy-unknown' WHERE owner_user_id=? AND id=?", legacy.Owner, legacy.ID); err != nil {
		t.Fatal(err)
	}
	if err := jobs.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	interrupted, err := jobs.Get(ctx, job.Owner, job.ID)
	if err != nil || interrupted.Status != "interrupted" || interrupted.Outcome == nil || interrupted.Outcome.Media != nil {
		t.Fatal("unacknowledged local work replayed or invented output", err)
	}
	var status, assertion string
	if err := db.QueryRow("SELECT status,assertion FROM galgame_export_jobs WHERE id=?", legacy.ID).Scan(&status, &assertion); err != nil || status != "running" || assertion != "legacy-unknown" {
		t.Fatal("legacy task modified", err)
	}
	if _, err := jobs.Admit(ctx, legacy.Owner, legacy.ID, legacy.Project, legacy.Binding, json.RawMessage(`{}`)); err == nil {
		t.Fatal("legacy job identity adopted")
	}
	if _, err := jobs.Get(ctx, "other", job.ID); err == nil {
		t.Fatal("foreign job visible")
	}
}

func TestLocalRenderOutcomeRejectsSameSizeChangeAndConflictingAcknowledgement(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	ctx := context.Background()
	job := admitLocalJob(t, jobs)
	job, err := jobs.Claim(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	artifact := generatedArtifact(t)
	defer artifact.Close()
	settled, err := jobs.Seal(ctx, job, artifact, "Generated.mp4")
	if err != nil {
		t.Fatal(err)
	}
	other := *settled.Outcome
	other.Media = &SealedMedia{}
	*other.Media = *settled.Outcome.Media
	other.Media.Filename = "Different.mp4"
	if _, err := jobs.Record(ctx, job, other); err == nil {
		t.Fatal("conflicting local output receipt accepted")
	}
	dir, _ := jobs.folder(job.Owner, job.ID, false)
	path := filepath.Join(dir, "output.mp4")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body[len(body)-1] ^= 1
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if file, err := jobs.OpenOutput(ctx, settled); err == nil {
		file.Close()
		t.Fatal("same-size changed output published")
	}
}

func TestOnlyOneConcurrentWorkerCanClaimLocalExecution(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	ctx := context.Background()
	job := admitLocalJob(t, jobs)
	var group sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for range 8 {
		group.Go(func() {
			if _, err := jobs.Claim(ctx, job); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		})
	}
	group.Wait()
	if success != 1 {
		t.Fatal("native execution claimed more than once", success)
	}
}
