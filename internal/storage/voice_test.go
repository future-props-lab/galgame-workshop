package storage

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"testing"
)

func TestVoiceMatchCommitsOneStoryRevisionAndPinsOnlyOwnedAudio(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	for _, id := range []string{"generated-a", "library"} {
		addFile(t, adb, id, "owner")
		if id != "library" {
			if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=? WHERE id=?", p.ID, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,'voice',?,'auto','你好世界','ready',0,'[]','2026-01-01')", id, p.ID, "voice/"+id+".wav"); err != nil {
			t.Fatal(err)
		}
	}
	doc := document.Default()
	doc.Value["characters"] = []any{map[string]any{"id": "actor", "name": "Generated actor"}}
	chapter := doc.Value["chapters"].([]any)[0].(map[string]any)
	fragment := chapter["fragments"].([]any)[0].(map[string]any)
	fragment["blocks"] = []any{map[string]any{"id": "spoken", "type": "dialogue", "characterId": "actor", "text": "你好，世界！"}}
	raw, err := json.Marshal(doc.Value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, raw, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	out, err := s.MatchVoices(ctx, "owner", p.ID, document.VoiceOptions{Expected: 1, Minimum: 0.72}, context.Context.Err)
	if err != nil || out.Revision != 2 || len(out.Matches) != 1 || out.Matches[0].AssetID != "generated-a" || out.Matches[0].Similarity != 1 || len(out.Unmatched) != 0 {
		t.Fatal("voice matching result mismatch", out, err)
	}
	current, err := s.Story(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := document.Normalize(current.Document)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Value["assets"].([]any)) != 1 {
		t.Fatal("unscoped library original entered matched story")
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_pins WHERE asset_id='generated-a'") != 1 || count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 0 {
		t.Fatal("voice references or snapshot policy incorrect")
	}
	_, err = s.MatchVoices(ctx, "owner", p.ID, document.VoiceOptions{Expected: 1, Minimum: 0.72}, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 409 {
		t.Fatal("stale voice matching overwrote story", err)
	}
	if _, err := s.MatchVoices(ctx, "other", p.ID, document.VoiceOptions{Expected: 2}, context.Context.Err); err == nil {
		t.Fatal("foreign owner matched story")
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_match_failure BEFORE UPDATE ON galgame_story_documents BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MatchVoices(ctx, "owner", p.ID, document.VoiceOptions{Expected: 2, Minimum: 0.72}, context.Context.Err); err == nil {
		t.Fatal("failed match returned success")
	}
	after, _ := s.Story(ctx, "owner", p.ID)
	if after.Revision != 2 || string(after.Document) != string(current.Document) {
		t.Fatal("failed match changed saved story")
	}
	if count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("failed match left prepared pins")
	}
}
