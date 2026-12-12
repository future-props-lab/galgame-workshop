package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func runningJob(t *testing.T, jobs *Jobs) (LocalJob, string) {
	t.Helper()
	job, err := jobs.Claim(t.Context(), admitLocalJob(t, jobs))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := jobs.folder(job.Owner, job.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	return job, dir
}

func assertRunning(t *testing.T, jobs *Jobs, job LocalJob) {
	t.Helper()
	current, err := jobs.Get(t.Context(), job.Owner, job.ID)
	if err != nil || current.Status != "running" || current.Outcome != nil {
		t.Fatalf("unexpected projection: %+v, %v", current, err)
	}
}

func TestMissingReceiptHasDistinctLiveAndExclusiveRecovery(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	job, _ := runningJob(t, jobs)
	queued := admitLocalJob(t, jobs)
	ctx := t.Context()
	for range 2 {
		if _, err := jobs.Reconcile(ctx, job.Owner, job.ID); err != nil {
			t.Fatal(err)
		}
		assertRunning(t, jobs, job)
	}
	if err := jobs.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		job  LocalJob
		want string
	}{{job, "interrupted"}, {queued, "queued"}} {
		current, err := jobs.Reconcile(ctx, item.job.Owner, item.job.ID)
		if err != nil || current.Status != item.want {
			t.Fatalf("want %s, got %+v, %v", item.want, current, err)
		}
	}
}

func TestInvalidReceiptNeverFallsBackToInterruption(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	job, dir := runningJob(t, jobs)
	message := "test"
	outcome := RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: "failed", Error: &message}
	raw, err := json.Marshal(outcome)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "result.json")
	for name, body := range map[string]string{
		"truncated": "{",
		"trailing":  string(raw) + "{}",
		"unknown":   strings.Replace(string(raw), "{", `{"unexpected":0,`, 1),
		"scope":     strings.Replace(string(raw), job.Binding, strings.Repeat("b", 64), 1),
		"oversize":  string(raw) + strings.Repeat(" ", 128<<10),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := jobs.Reconcile(t.Context(), job.Owner, job.ID); err == nil {
				t.Fatal("invalid receipt accepted")
			}
			if err := jobs.RecoverExclusive(t.Context()); err == nil {
				t.Fatal("bad receipt treated as absent")
			}
			assertRunning(t, jobs, job)
			if saved, err := os.ReadFile(path); err != nil || string(saved) != body {
				t.Fatal("invalid receipt overwritten", err)
			}
		})
	}
}

func TestPendingMovieMustVerifyBeforeProjection(t *testing.T) {
	jobs, db := localJobsFixture(t)
	job, dir := runningJob(t, jobs)
	ctx := t.Context()
	artifact := generatedArtifact(t)
	defer artifact.Close()
	if _, err := db.Exec("CREATE TRIGGER fail_projection BEFORE UPDATE ON galgame_export_jobs BEGIN SELECT RAISE(ABORT,'stop'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Seal(ctx, job, artifact, "movie.mp4"); err == nil {
		t.Fatal("expected projection failure")
	}
	if _, err := db.Exec("DROP TRIGGER fail_projection"); err != nil {
		t.Fatal(err)
	}
	receipt, err := readRenderOutcome(dir, job)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "output.mp4")
	source := filepath.Join(artifact.directory, "output.mp4")
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if _, err := jobs.Reconcile(ctx, job.Owner, job.ID); err == nil {
			t.Fatal("invalid pending output accepted")
		}
		if err := jobs.RecoverExclusive(ctx); err == nil {
			t.Fatal("invalid movie accepted on restart")
		}
		if _, err := jobs.Record(ctx, job, *receipt); err == nil {
			t.Fatal("record bypassed verification")
		}
		assertRunning(t, jobs, job)
	}
	reject()
	if err := os.Symlink(source, path); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		settled, err := jobs.Reconcile(ctx, job.Owner, job.ID)
		if err != nil || settled.Status != "completed" {
			t.Fatal("failed to project restored movie", err)
		}
		file, err := jobs.OpenOutput(ctx, settled)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil || !bytes.Equal(data, original) {
			t.Fatal("descriptor was not rewound", err)
		}
	}
}

func TestSealProtectsOriginalAndRejectsInvalidNames(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	job, dir := runningJob(t, jobs)
	artifact := generatedArtifact(t)
	defer artifact.Close()
	ctx := t.Context()
	path := filepath.Join(dir, "output.mp4")
	for _, name := range []string{".", "..", "../file.mp4", "folder/file.mp4", `folder\file.mp4`} {
		if _, err := jobs.Seal(ctx, job, artifact, name); err == nil {
			t.Fatal("invalid filename", name)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("linked before validating filename", err)
		}
	}
	if err := os.WriteFile(path, []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Seal(ctx, job, artifact, "movie.mp4"); err == nil {
		t.Fatal("overwrote earlier movie")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "pending" {
		t.Fatal("original was changed", err)
	}
	assertRunning(t, jobs, job)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := jobs.Seal(ctx, job, artifact, "movie.mp4"); err != nil {
			t.Fatal("same-file replay", err)
		}
	}
	if _, err := jobs.Seal(ctx, job, artifact, "other.mp4"); err == nil {
		t.Fatal("different name accepted")
	} else {
		var public *fault.Error
		if !errors.As(err, &public) || public.Status != 409 {
			t.Fatalf("wrong conflict response: %v", err)
		}
	}
}

func TestVerifiedOutputHonorsCancellation(t *testing.T) {
	artifact := generatedArtifact(t)
	defer artifact.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if f, err := openVerifiedOutput(ctx, artifact.directory, "output.mp4", artifact.Bytes, artifact.SHA); f != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}

func TestPendingFailureReceiptStopsLateSealBeforeLinking(t *testing.T) {
	jobs, _ := localJobsFixture(t)
	job, dir := runningJob(t, jobs)
	ctx := t.Context()
	message := "prior failure"
	prior := RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: "failed", Error: &message}
	raw, err := json.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	artifact := generatedArtifact(t)
	defer artifact.Close()
	if _, err := jobs.Seal(ctx, job, artifact, "late.mp4"); err == nil {
		t.Fatal("conflicting pending receipt ignored")
	}
	if _, err := os.Lstat(filepath.Join(dir, "output.mp4")); !os.IsNotExist(err) {
		t.Fatal("linked conflicting file", err)
	}
	assertRunning(t, jobs, job)
	projected, err := jobs.Reconcile(ctx, job.Owner, job.ID)
	if err != nil || projected.Status != "failed" {
		t.Fatal("original receipt was lost", err)
	}
}

func TestEngineReceiptWithWrongDigestDoesNotSeal(t *testing.T) {
	jobs, db := localJobsFixture(t)
	job, dir := runningJob(t, jobs)
	ctx := t.Context()
	if _, err := db.Exec("UPDATE galgame_export_jobs SET payload=? WHERE id=?", `{"filename":"engine.mp4"}`, job.ID); err != nil {
		t.Fatal(err)
	}
	work, err := jobs.WorkDirectory(job)
	if err != nil {
		t.Fatal(err)
	}
	artifact := generatedArtifact(t)
	defer artifact.Close()
	if err := os.Link(artifact.File.Name(), filepath.Join(work, "output.mp4")); err != nil {
		t.Fatal(err)
	}
	packet := engineMessage{Schema: 1, Type: "result", Request: "test", Receipt: &EngineReceipt{Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding},
		Output: &renderOutput{Name: "output.mp4", Bytes: artifact.Bytes, SHA: strings.Repeat("0", 64), MIME: artifact.MIME, Width: artifact.Width, Height: artifact.Height, Duration: artifact.Duration}}
	writePacket := func() {
		body, err := json.Marshal(packet)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "engine-result.json"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writePacket()
	if _, err := jobs.Reconcile(ctx, job.Owner, job.ID); err == nil {
		t.Fatal("invalid engine output accepted")
	}
	assertRunning(t, jobs, job)
	for _, name := range []string{"result.json", "output.mp4"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected %s: %v", name, err)
		}
	}
	packet.Output.SHA = artifact.SHA
	writePacket()
	recovered, err := jobs.Reconcile(ctx, job.Owner, job.ID)
	if err != nil || recovered.Status != "completed" || recovered.Outcome.Media.SHA != artifact.SHA {
		t.Fatal("valid engine receipt ignored", err)
	}
}
