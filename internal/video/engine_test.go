package video

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func configuredRenderer(t *testing.T) *Renderer {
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
	return NewRenderer(python, script, root, "/opt/homebrew/bin/ffmpeg", "/opt/homebrew/bin/ffprobe")
}
func TestIsolatedPixelEngineInspectsCapacityAndProducesVerifiedFrame(t *testing.T) {
	renderer := configuredRenderer(t)
	ctx := context.Background()
	capacity, err := renderer.Capacity(ctx)
	if err != nil || len(capacity.Missing) > 0 || capacity.FontIssue != nil || capacity.Free < 0 {
		t.Fatal("capacity unavailable", capacity, err)
	}
	doc := document.Default()
	options := Options{Expected: 0, Locale: "zh", Preset: "720p30", Scope: "route", Capture: Capture{Width: 1920, Height: 1080}}
	preview, err := BuildPreview(ctx, doc.Value, 0, options, nil, nil, nil, capacity)
	if err != nil || !preview.Ready {
		t.Fatal(err, preview.Blockers)
	}
	request := RenderRequest{Document: doc.Value, Payload: map[string]any{"preset": "720p30", "resolvedFragmentIds": preview.Route.Fragments, "captureFrame": options.Capture}, FragmentDurations: preview.Route.Durations, Durations: map[string]int64{}, Total: preview.Route.Duration, Time: 0, Width: 320}
	artifact, err := renderer.Render(ctx, "frame", request, nil)
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(artifact.File)
	if err != nil || config.Width != 320 || config.Height != 180 {
		t.Fatal("incorrect exact frame", config, err)
	}
	directory := artifact.directory
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("frame input/output spool survived close", err)
	}
	entries, err := os.ReadDir(renderer.Staging)
	if err != nil || len(entries) != 0 {
		t.Fatal("engine left private capacity/frame temporary data", err)
	}
}
func TestIsolatedPixelEngineRejectsChangedInputWithoutLeavingFiles(t *testing.T) {
	renderer := configuredRenderer(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic.png")
	if err := os.WriteFile(path, []byte("generated"), 0600); err != nil {
		t.Fatal(err)
	}
	request := RenderRequest{Document: document.Default().Value, Inputs: []Input{{ID: "original", Bytes: 10, Open: func(context.Context) (*os.File, error) { return os.Open(path) }}}}
	if _, err := renderer.Render(ctx, "frame", request, nil); err == nil {
		t.Fatal("changed-size original accepted")
	}
	entries, err := os.ReadDir(renderer.Staging)
	if err != nil || len(entries) != 0 {
		t.Fatal("invalid input left private spool", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := renderer.Capacity(ctx); err != context.Canceled {
		t.Fatal("cancelled capacity spawned engine", err)
	}
}

func TestIsolatedPixelEngineRendersAndVerifiesRealShortMP4(t *testing.T) {
	renderer := configuredRenderer(t)
	ctx := context.Background()
	doc := document.Default()
	doc.Value["chapters"].([]any)[0].(map[string]any)["fragments"].([]any)[0].(map[string]any)["blocks"] = []any{map[string]any{"id": "generated-wait", "type": "wait", "mode": "duration", "durationMs": 400}}
	doc, err := document.Normalize(doc.Value)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Expected: 0, Locale: "zh", Preset: "720p30", Scope: "route", Capture: Capture{Width: 1920, Height: 1080}}
	preview, err := BuildPreview(ctx, doc.Value, 0, options, nil, nil, nil, Capacity{Free: 100 << 30})
	if err != nil || !preview.Ready || preview.Route.Duration != 400 {
		t.Fatal(err, preview)
	}
	request := RenderRequest{Document: doc.Value, Payload: map[string]any{"preset": "720p30", "resolvedFragmentIds": preview.Route.Fragments, "captureFrame": options.Capture}, FragmentDurations: preview.Route.Durations, Durations: map[string]int64{}, Total: 400}
	updates := []int{}
	artifact, err := renderer.Render(ctx, "render", request, func(progress int) error { updates = append(updates, progress); return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer artifact.Close()
	if artifact.MIME != "video/mp4" || artifact.Width != 1280 || artifact.Height != 720 || artifact.Duration < 365 || artifact.Duration > 435 || len(updates) == 0 || artifact.Bytes < 100 {
		t.Fatal("invalid verified MP4", artifact, updates)
	}
	var header [32]byte
	if _, err := artifact.File.Read(header[:]); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(header[:], []byte("ftyp")) {
		t.Fatal("render result is not an MP4")
	}
}

func TestEngineAcknowledgementRecoversMovieBeforeGoRecordedItsResult(t *testing.T) {
	renderer := configuredRenderer(t)
	jobs, _ := localJobsFixture(t)
	ctx := context.Background()
	doc := document.Default()
	doc.Value["chapters"].([]any)[0].(map[string]any)["fragments"].([]any)[0].(map[string]any)["blocks"] = []any{map[string]any{"id": "generated-wait", "type": "wait", "mode": "duration", "durationMs": 400}}
	doc, err := document.Normalize(doc.Value)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Expected: 0, Locale: "zh", Preset: "720p30", Scope: "route", Capture: Capture{Width: 1920, Height: 1080}}
	preview, err := BuildPreview(ctx, doc.Value, 0, options, nil, nil, nil, Capacity{Free: 100 << 30})
	if err != nil {
		t.Fatal(err)
	}
	job, err := jobs.Admit(ctx, "owner", uuid.NewString(), uuid.NewString(), strings.Repeat("a", 64), json.RawMessage(`{"filename":"Recovered.mp4"}`))
	if err != nil {
		t.Fatal(err)
	}
	job, err = jobs.Claim(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := jobs.WorkDirectory(job)
	if err != nil {
		t.Fatal(err)
	}
	request := RenderRequest{Document: doc.Value, Payload: map[string]any{"preset": "720p30", "resolvedFragmentIds": preview.Route.Fragments, "captureFrame": options.Capture}, FragmentDurations: preview.Route.Durations, Durations: map[string]int64{}, Total: 400, Directory: directory, Receipt: &EngineReceipt{Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding}}
	artifact, err := renderer.Render(ctx, "render", request, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected := artifact.SHA
	if err := artifact.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(directory, "engine-result.json")); err != nil {
		t.Fatal("engine acknowledgement was not durable before stdout", err)
	}
	// No Jobs.Seal call occurs: emulate the Go reader disappearing before it
	// received or projected the terminal worker message.
	if err := jobs.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, err := jobs.Get(ctx, job.Owner, job.ID)
	if err != nil || recovered.Outcome == nil || recovered.Outcome.Status != "completed" || recovered.Outcome.Media.SHA != expected {
		t.Fatal("known movie became interrupted or rerendered", err)
	}
	if err := jobs.Release(ctx, recovered); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("released job kept full private work inputs", err)
	}
}
