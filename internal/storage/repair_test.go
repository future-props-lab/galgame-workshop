package storage

import (
	"context"
	"encoding/json"
	"testing"
)

func TestStoryFileRepairAdmitsNewLibraryFileAndKeepsHistoricalOriginal(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	addFile(t, adb, "old-file", "owner")
	addFile(t, adb, "new-file", "owner")
	addFile(t, adb, "foreign", "other")
	if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, "old-file"), context.Context.Err); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpgradePortraits(ctx, "owner", p.ID, 1, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	repaired, err := s.RepairFile(ctx, "owner", p.ID, "voice", "new-file", 2, context.Context.Err)
	if err != nil || repaired.Revision != 3 {
		t.Fatal(err)
	}
	var value map[string]any
	if json.Unmarshal(repaired.Document, &value) != nil || value["assets"].([]any)[0].(map[string]any)["fileId"] != "new-file" {
		t.Fatal("repair changed wrong field")
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 1 || count(t, adb, "SELECT count(*) FROM asset_reference_pins") != 2 {
		t.Fatal("repair changed snapshot policy or lost historical original")
	}
	if _, err := s.RepairFile(ctx, "owner", p.ID, "voice", "old-file", 2, context.Context.Err); err == nil {
		t.Fatal("stale repair overwrote story")
	}
	if _, err := s.RepairFile(ctx, "owner", p.ID, "voice", "foreign", 3, context.Context.Err); err == nil {
		t.Fatal("foreign original repaired into story")
	}
	addFile(t, adb, "other-project", "owner")
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id='other-project' WHERE id='other-project'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RepairFile(ctx, "owner", p.ID, "voice", "other-project", 3, context.Context.Err); err == nil {
		t.Fatal("other project's private original admitted")
	}
	addFile(t, adb, "wrong-kind", "owner")
	if _, err := adb.Exec("UPDATE visual_assets SET media_kind='image',mime_type='image/png' WHERE id='wrong-kind'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RepairFile(ctx, "owner", p.ID, "voice", "wrong-kind", 3, context.Context.Err); err == nil {
		t.Fatal("replacement media kind changed story semantics")
	}
	after, err := s.Story(ctx, "owner", p.ID)
	if err != nil || after.Revision != 3 || string(after.Document) != string(repaired.Document) {
		t.Fatal("failed repair changed saved story", err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("failed repair left reservations")
	}
}
