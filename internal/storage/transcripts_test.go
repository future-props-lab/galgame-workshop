package storage

import (
	"context"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"sync"
	"testing"
)

func TestTranscriptCASIsScopedAndIndependentOfStoryAndOriginal(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	addFile(t, adb, "voice", "owner")
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=?,revision=7 WHERE id='voice'", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_language,transcript_segments,updated_at) VALUES('voice',?,'voice','voices/voice.wav','auto','ready',0,'ja','[{\"speaker\":\"Generated\",\"start_ms\":0,\"end_ms\":1,\"text\":\"old\"}]','2026-01-01')", p.ID); err != nil {
		t.Fatal(err)
	}
	original, _ := s.Story(ctx, "owner", p.ID)
	var group sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for range 8 {
		group.Go(func() {
			out, err := s.PatchTranscript(ctx, "owner", p.ID, "voice", TranscriptEdit{Text: "　Synthetic transcript　"})
			if err == nil {
				if out.Revision != 1 || out.Text != "Synthetic transcript" || out.Language == nil || *out.Language != "ja" || out.Source != "manual" {
					t.Error("manual transcript projection mismatch")
				}
				mu.Lock()
				success++
				mu.Unlock()
				return
			}
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Status != 409 {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if success != 1 {
		t.Fatal("concurrent transcript edits did not resolve to one CAS winner", success)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id='voice' AND transcript_revision=1 AND transcript_status='ready' AND transcript_source='manual' AND transcript_segments='[]'") != 1 {
		t.Fatal("transcript state not atomically saved")
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE id='voice' AND revision=7") != 1 {
		t.Fatal("transcript changed original revision")
	}
	after, _ := s.Story(ctx, "owner", p.ID)
	if string(after.Document) != string(original.Document) || after.Revision != 0 {
		t.Fatal("transcript changed story")
	}
	lang := "zh"
	out, err := s.PatchTranscript(ctx, "owner", p.ID, "voice", TranscriptEdit{Expected: 1, Text: "  ", Language: &lang})
	if err != nil || out.Text != "" || out.Language == nil || *out.Language != "zh" || out.Revision != 2 {
		t.Fatal("empty text or explicit language mismatch", err)
	}
	for _, test := range []struct{ owner, id string }{{"other", "voice"}, {"owner", "missing"}, {"owner", "../voice"}} {
		if _, err := s.PatchTranscript(ctx, test.owner, p.ID, test.id, TranscriptEdit{Expected: 2}); err == nil {
			t.Fatal("foreign/missing transcript accepted")
		}
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_transcript_failure BEFORE UPDATE ON galgame_asset_metadata BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PatchTranscript(ctx, "owner", p.ID, "voice", TranscriptEdit{Expected: 2, Text: "Unpublished"}); err == nil {
		t.Fatal("failed write returned success")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id='voice' AND transcript_revision=2 AND transcript=''") != 1 {
		t.Fatal("failed write lost prior transcript")
	}
}

func TestTranscriptRejectsLibraryAndOtherProjectEvenWithStrayMetadata(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	other := mustCreate(t, s)
	for _, id := range []string{"library", "foreign", "image"} {
		addFile(t, adb, id, "owner")
		if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,'voice','voices/generated.wav','auto','pending',0,'[]','2026-01-01')", id, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=? WHERE id='foreign'", other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=?,media_kind='image' WHERE id='image'", p.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"library", "foreign", "image"} {
		if _, err := s.PatchTranscript(context.Background(), "owner", p.ID, id, TranscriptEdit{}); err == nil {
			t.Fatal("non-project-audio transcript accepted", id)
		}
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE transcript_revision!=0") != 0 {
		t.Fatal("rejected edits changed metadata")
	}
}
