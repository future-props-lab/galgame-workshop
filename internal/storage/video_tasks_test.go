package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

func plannedVideo(t *testing.T, s *Store, project string) (VideoCreate, VideoCapture, video.Preview) {
	t.Helper()
	ctx := context.Background()
	capture, err := s.CaptureVideo(ctx, "owner", project)
	if err != nil {
		t.Fatal(err)
	}
	options := video.Options{Expected: capture.Story.Revision, Locale: "zh", Preset: "720p30", Scope: "route", Capture: video.Capture{Width: 1920, Height: 1080}, Fragments: []string{}, Selections: []video.BranchSelection{}}
	preview, err := video.BuildPreview(ctx, capture.Document.Value, capture.Story.Revision, options, capture.Files, capture.Available, capture.Durations, video.Capacity{Free: 100 << 30})
	if err != nil || !preview.Ready {
		t.Fatal(err, preview.Blockers)
	}
	return VideoCreate{Options: options, Request: "generated-export", Fingerprint: preview.Fingerprint}, capture, preview
}
func videoProof() apphost.JobAuthorization {
	return apphost.JobAuthorization{AccountID: "generated-account", OwnerID: "owner", Role: "user", SessionID: "generated-session-id"}
}
func TestConcurrentExportAdmissionCreatesOneFrozenTaskAndReceipt(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	body, capture, preview := plannedVideo(t, s, p.ID)
	var group sync.WaitGroup
	results := make(chan VideoTask, 8)
	for range 8 {
		group.Go(func() {
			task, err := s.EnqueueVideo(ctx, "owner", p.ID, body, capture, preview, videoProof(), "generated-token", snapshotAuthorized)
			if err != nil {
				t.Error(err)
				return
			}
			results <- task
		})
	}
	group.Wait()
	close(results)
	ids := map[string]bool{}
	var task VideoTask
	for result := range results {
		ids[result.ID] = true
		task = result
	}
	if len(ids) != 1 || count(t, db, "SELECT count(*) FROM galgame_video_export_tasks") != 1 || count(t, db, "SELECT count(*) FROM galgame_story_snapshots WHERE reason='video-export'") != 1 || count(t, db, "SELECT count(*) FROM galgame_video_dispatches") != 1 {
		t.Fatal("duplicate task, snapshot or dispatch")
	}
	if task.Status != "queued" || task.Phase != "queued" || task.Revision != 0 || task.StoryRevision != 0 || task.Preset != "720p30" {
		t.Fatal("initial task projection changed", task)
	}
	encoded, _ := json.Marshal(task)
	if string(encoded) == "" || bytes.Contains(encoded, []byte("generated-token")) || bytes.Contains(encoded, []byte("authorization")) || bytes.Contains(encoded, []byte("snapshot_id")) {
		t.Fatal("private task state exposed")
	}
	changed := body
	changed.Preset = "1080p30"
	if _, _, err := s.PriorVideo(ctx, "owner", p.ID, changed); err == nil {
		t.Fatal("different request reused export identity")
	}
	story, err := s.Story(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, story.Document, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	if replay, exists, err := s.PriorVideo(ctx, "owner", p.ID, body); err != nil || !exists || replay.ID != task.ID {
		t.Fatal("immutable admission receipt lost after story edit", err)
	}
	if _, err := s.VideoTask(ctx, "other", p.ID, task.ID); err == nil {
		t.Fatal("foreign task visible")
	}
	if _, err := s.EnqueueVideo(ctx, "owner", p.ID, VideoCreate{Options: body.Options, Request: "new-request", Fingerprint: preview.Fingerprint}, capture, preview, videoProof(), "generated-token", snapshotAuthorized); err == nil {
		t.Fatal("stale capture queued")
	}
}

func TestExportAdmissionRollbackAndQueuedCancellationRetainSafeScope(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	body, capture, preview := plannedVideo(t, s, p.ID)
	if _, err := db.Exec("CREATE TRIGGER synthetic_export_intent_failure BEFORE INSERT ON galgame_video_dispatches BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnqueueVideo(ctx, "owner", p.ID, body, capture, preview, videoProof(), "generated-token", snapshotAuthorized); err == nil {
		t.Fatal("admission failure not exercised")
	}
	if count(t, db, "SELECT count(*) FROM galgame_video_export_tasks") != 0 || count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 0 {
		t.Fatal("failed admission left partial snapshot/task")
	}
	db.Exec("DROP TRIGGER synthetic_export_intent_failure")
	task, err := s.EnqueueVideo(ctx, "owner", p.ID, body, capture, preview, videoProof(), "generated-token", snapshotAuthorized)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := s.CancelVideo(ctx, "owner", p.ID, task.ID)
	if err != nil || cancelled.Status != "cancelled" || !cancelled.Cancel || cancelled.Finished == nil || cancelled.Progress != 0 || cancelled.Revision != 1 {
		t.Fatal("queued cancellation projection", cancelled, err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_video_dispatches") != 0 {
		t.Fatal("known unissued native task retained authority")
	}
	again, err := s.CancelVideo(ctx, "owner", p.ID, task.ID)
	if err != nil || again.Revision != 1 {
		t.Fatal("terminal cancellation rewrote receipt", err)
	}
}

func TestLegacyExportCancellationKeepsUnknownRemoteDispatch(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	body, capture, preview := plannedVideo(t, s, p.ID)
	task, err := s.EnqueueVideo(ctx, "owner", p.ID, body, capture, preview, videoProof(), "generated-token", snapshotAuthorized)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE galgame_video_dispatches SET assertion='legacy-uncertain-assertion' WHERE task_id=?", task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelVideo(ctx, "owner", p.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_video_dispatches WHERE task_id=?", task.ID) != 1 {
		t.Fatal("legacy cancellation erased unknown remote result")
	}
	if err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err); err == nil {
		t.Fatal("project deletion discarded uncertain legacy render")
	}
}
