package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCompletionChecksOriginalAvailabilityAndPackagingPolicy(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	addFile(t, adb, "original", "owner")
	raw := assetDoc(t, "original")
	var doc map[string]any
	json.Unmarshal(raw, &doc)
	doc["assets"].([]any)[0].(map[string]any)["role"] = "soundEffect"
	doc["chapters"].([]any)[0].(map[string]any)["fragments"].([]any)[0].(map[string]any)["blocks"] = []any{map[string]any{"id": "play", "type": "audio", "channel": "sfx", "action": "play", "assetId": "voice"}}
	raw, _ = json.Marshal(doc)
	mustPut(t, s, p.ID, 0, raw)
	completed := "completed"
	_, err := s.Patch(ctx, "owner", p.ID, 0, nil, &completed, context.Context.Err)
	var notReady *NotReady
	if !errors.As(err, &notReady) || notReady.Report.Ready || len(notReady.Report.Errors) == 0 {
		t.Fatal("missing original marked complete", err)
	}
	var seq int
	var name, dbpath string
	if err := adb.QueryRow("PRAGMA database_list").Scan(&seq, &name, &dbpath); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(dbpath))
	path := filepath.Join(root, "accounts", "owner", "library", "assets", "original")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("wav"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES('original',?,'sfx','se/fixture.wav','exclude','pending',0,'[]','2026-01-01')", p.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Patch(ctx, "owner", p.ID, 0, nil, &completed, context.Context.Err)
	if !errors.As(err, &notReady) {
		t.Fatal("referenced exclusion marked complete", err)
	}
	found := false
	for _, v := range notReady.Report.Errors {
		found = found || v.Code == "referenced_asset_excluded"
	}
	if !found {
		t.Fatal("packaging policy absent from readiness")
	}
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET packaging_policy='auto'"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Patch(ctx, "owner", p.ID, 0, nil, &completed, context.Context.Err)
	if err != nil || out.Status != "completed" || out.Revision != 1 {
		t.Fatal("available story cannot complete", err)
	}
	report, err := s.Report(ctx, "owner", p.ID)
	if err != nil || !report.Ready || report.StoryRevision != 1 {
		t.Fatal("readiness version", err)
	}
	manifest, err := s.Manifest(ctx, "owner", p.ID)
	if err != nil || !manifest.Ready || len(manifest.Items) != 1 || manifest.Bytes != 3 {
		t.Fatal("manifest", err)
	}
	if _, err := s.Patch(ctx, "other", p.ID, 1, nil, &completed, context.Context.Err); err == nil {
		t.Fatal("foreign completion")
	}
	title := "Renamed"
	if _, err := s.Patch(ctx, "owner", p.ID, 0, &title, nil, context.Context.Err); err == nil {
		t.Fatal("stale project patch")
	}
}
