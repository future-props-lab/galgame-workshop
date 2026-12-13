package exporting

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

type authority struct {
	revoked atomic.Bool
	sid     atomic.Value
}

func (*authority) ApplicationID() string { return "dsh-galgame-workshop" }
func (*authority) Exchange(context.Context, string) (client.Credentials, error) {
	return client.Credentials{}, nil
}
func (*authority) Revoke(context.Context, string) error { return nil }
func (a *authority) Introspect(context.Context, string) (client.Session, error) {
	if a.revoked.Load() {
		return client.Session{}, &client.Error{Status: 401}
	}
	return client.Session{ID: a.sid.Load().(string), Account: protocol.Account{ID: "owner", Role: "user", Active: true}, Expires: time.Now().Add(time.Hour).Unix()}, nil
}

type countedRenderer struct {
	actual *video.Renderer
	calls  atomic.Int64
	after  func()
}

func (r *countedRenderer) Render(ctx context.Context, operation string, request video.RenderRequest, progress func(int) error) (*video.Artifact, error) {
	r.calls.Add(1)
	artifact, err := r.actual.Render(ctx, operation, request, progress)
	if err == nil && r.after != nil {
		r.after()
	}
	return artifact, err
}

type rig struct {
	runner       *Runner
	source       *storage.Store
	db, adb, rdb *sql.DB
	project      string
	renderer     *countedRenderer
	authority    *authority
	root         string
}

func fixture(t *testing.T) *rig {
	t.Helper()
	python, script := os.Getenv("FPL_TEST_GALGAME_ENGINE_PYTHON"), os.Getenv("FPL_TEST_GALGAME_ENGINE_SCRIPT")
	if python == "" || script == "" {
		t.Skip("explicit isolated render engine not configured")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	ctx := context.Background()
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(root, "staging")
	os.Mkdir(staging, 0700)
	db, err := schema.Open(ctx, root, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	adb, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	rdb, err := schema.Open(ctx, root, "rendering")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); adb.Close(); rdb.Close() })
	files, err := assets.New(ctx, adb, filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := storage.New(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := video.NewJobs(rdb, filepath.Join(root, "rendering"))
	if err != nil {
		t.Fatal(err)
	}
	auth := &authority{}
	auth.sid.Store("generated-session-1")
	renderer := &countedRenderer{actual: video.NewRenderer(python, script, staging, "/opt/homebrew/bin/ffmpeg", "/opt/homebrew/bin/ffprobe")}
	p, err := source.Create(ctx, "owner", "", "Generated export fixture", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	doc := document.Default()
	doc.Value["chapters"].([]any)[0].(map[string]any)["fragments"].([]any)[0].(map[string]any)["blocks"] = []any{map[string]any{"id": "generated-wait", "type": "wait", "mode": "duration", "durationMs": 400}}
	raw, _ := doc.JSON()
	if _, err := source.Put(ctx, "owner", p.ID, 0, raw, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	runner := &Runner{Business: source, Jobs: jobs, Renderer: renderer, Authority: auth, Tools: mediatools.Tools{FFmpeg: "/opt/homebrew/bin/ffmpeg", FFprobe: "/opt/homebrew/bin/ffprobe"}}
	return &rig{runner: runner, source: source, db: db, adb: adb, rdb: rdb, project: p.ID, renderer: renderer, authority: auth, root: root}
}
func (r *rig) enqueue(t *testing.T) storage.VideoTask {
	t.Helper()
	ctx := context.Background()
	capture, err := r.source.CaptureVideo(ctx, "owner", r.project)
	if err != nil {
		t.Fatal(err)
	}
	options := video.Options{Expected: 1, Locale: "zh", Preset: "720p30", Scope: "route", Capture: video.Capture{Width: 1920, Height: 1080}, Fragments: []string{}, Selections: []video.BranchSelection{}}
	preview, err := video.BuildPreview(ctx, capture.Document.Value, 1, options, capture.Files, capture.Available, capture.Durations, video.Capacity{Free: 100 << 30})
	if err != nil || !preview.Ready {
		t.Fatal(err)
	}
	proof := apphost.JobAuthorization{AccountID: "owner", OwnerID: "owner", Role: "user", SessionID: r.authority.sid.Load().(string)}
	task, err := r.source.EnqueueVideo(ctx, "owner", r.project, storage.VideoCreate{Options: options, Request: "generated-export", Fingerprint: preview.Fingerprint}, capture, preview, proof, "generated-token", func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return task
}
func TestKnownMovieSurvivesSourceProjectionFailureWithoutRerender(t *testing.T) {
	r := fixture(t)
	task := r.enqueue(t)
	ctx := context.Background()
	if _, err := r.db.Exec("CREATE TRIGGER synthetic_video_projection_failure BEFORE UPDATE ON galgame_video_export_tasks WHEN NEW.status='completed' BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	firstError := r.runner.Process(ctx, "owner", task.ID)
	if firstError == nil {
		t.Fatal("source projection failure not exercised")
	}
	if r.renderer.calls.Load() != 1 {
		t.Fatalf("renderer calls=%d; process=%v", r.renderer.calls.Load(), firstError)
	}
	if err := r.runner.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("source failure unexpectedly settled")
	}
	if r.renderer.calls.Load() != 1 {
		t.Fatal("known movie rerendered")
	}
	var originals int
	if err := r.adb.QueryRow("SELECT count(*) FROM visual_assets WHERE galgame_project_id=?", r.project).Scan(&originals); err != nil || originals != 1 {
		t.Fatal("registration duplicated original", originals, err)
	}
	r.db.Exec("DROP TRIGGER synthetic_video_projection_failure")
	if err := r.runner.Jobs.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.runner.Process(ctx, "owner", task.ID); err != nil {
		t.Fatal(err)
	}
	completed, err := r.source.VideoTask(ctx, "owner", r.project, task.ID)
	if err != nil || completed.Status != "completed" || completed.Output == nil || r.renderer.calls.Load() != 1 {
		t.Fatal("known movie not settled", completed, err)
	}
	file, asset, err := r.source.VideoContent(ctx, "owner", r.project, task.ID)
	if err != nil || asset.Kind != "video" {
		t.Fatal(err)
	}
	file.Close()
	if err := r.runner.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if r.renderer.calls.Load() != 1 {
		t.Fatal("released task rerendered")
	}
}
func TestExpiredSessionKeepsKnownMovieUntilExplicitSameAccountReadmission(t *testing.T) {
	r := fixture(t)
	task := r.enqueue(t)
	ctx := context.Background()
	r.renderer.after = func() { r.authority.revoked.Store(true) }
	firstError := r.runner.Process(ctx, "owner", task.ID)
	if firstError == nil {
		t.Fatal("revoked publication accepted")
	}
	if r.renderer.calls.Load() != 1 {
		t.Fatalf("renderer calls=%d; process=%v", r.renderer.calls.Load(), firstError)
	}
	job, err := r.runner.Jobs.Get(ctx, "owner", task.ID)
	if err != nil || job.Outcome == nil || job.Outcome.Status != "completed" {
		t.Fatal("known output lost on revocation", err)
	}
	var n int
	r.adb.QueryRow("SELECT count(*) FROM visual_assets WHERE galgame_project_id=?", r.project).Scan(&n)
	if n != 0 {
		t.Fatal("revoked output published")
	}
	if err := r.runner.Process(ctx, "owner", task.ID); err == nil {
		t.Fatal("revoked session resumed")
	}
	if r.renderer.calls.Load() != 1 {
		t.Fatal("revoked job rerendered")
	}
	r.authority.revoked.Store(false)
	r.authority.sid.Store("generated-session-2")
	proof := apphost.JobAuthorization{AccountID: "owner", OwnerID: "owner", Role: "user", SessionID: "generated-session-2"}
	if err := r.source.ReauthorizeVideo(ctx, "owner", r.project, task.ID, proof, "generated-new-token"); err != nil {
		t.Fatal(err)
	}
	r.renderer.after = nil
	if err := r.runner.Process(ctx, "owner", task.ID); err != nil {
		t.Fatal(err)
	}
	completed, err := r.source.VideoTask(ctx, "owner", r.project, task.ID)
	if err != nil || completed.Status != "completed" || r.renderer.calls.Load() != 1 {
		t.Fatal("explicit readmission lost exact output", err)
	}
}
