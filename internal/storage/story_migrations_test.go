package storage

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func legacyStoredStory(t *testing.T, s *Store, owner, version string) Project {
	t.Helper()
	p, err := s.Create(context.Background(), owner, "", "Generated legacy project", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	doc := document.Default()
	doc.Value["schemaVersion"] = version
	raw, _ := doc.JSON()
	if _, err := s.db.Exec("UPDATE galgame_story_documents SET document=? WHERE project_id=?", string(raw), p.ID); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestStoryFormatUpgradePreservesProjectStateAndAdvancesOwnedReferenceRevision(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := legacyStoredStory(t, s, "owner", "1.3")
	bad := legacyStoredStory(t, s, "owner", "9")
	foreign := legacyStoredStory(t, s, "other", "1.2")
	if _, err := db.Exec("UPDATE galgame_workshop_projects SET status='completed',revision=9 WHERE id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	status, err := s.MigrationStatus(ctx, "owner")
	if err != nil || status.Pending != 1 || status.Invalid != 1 || status.Total != 2 || status.Current != 0 {
		t.Fatal("inventory changed stored data or owner scope", status, err)
	}
	result, err := s.MigrateStories(ctx, "owner", 100, snapshotAuthorized)
	if err != nil || result.Migrated != 1 || result.Remaining != 0 || result.Invalid != 1 || result.Current != 1 || result.Total != 2 {
		t.Fatal(result, err)
	}
	persisted, err := s.Project(ctx, "owner", p.ID)
	if err != nil || persisted.Status != "completed" || persisted.Revision != 9 {
		t.Fatal("format upgrade changed project facts", persisted, err)
	}
	story, err := s.Story(ctx, "owner", p.ID)
	if err != nil || story.Revision != 1 {
		t.Fatal(err)
	}
	var value map[string]any
	json.Unmarshal(story.Document, &value)
	if value["schemaVersion"] != "1.4" {
		t.Fatal("format not upgraded")
	}
	var resourceRevision int64
	if err := adb.QueryRow("SELECT resource_revision FROM asset_reference_sets WHERE service_id='galgame' AND resource_id=?", p.ID).Scan(&resourceRevision); err != nil || resourceRevision != 1 {
		t.Fatal("format and retention versions diverged", resourceRevision, err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 0 {
		t.Fatal("shape upgrade manufactured history")
	}
	for _, row := range []struct{ id, version string }{{bad.ID, "9"}, {foreign.ID, "1.2"}} {
		var raw string
		if err := db.QueryRow("SELECT document FROM galgame_story_documents WHERE project_id=?", row.id).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal([]byte(raw), &value)
		if value["schemaVersion"] != row.version {
			t.Fatal("invalid or foreign document rewritten")
		}
	}
	if _, err := s.Put(ctx, "owner", p.ID, 1, story.Document, context.Context.Err); err != nil {
		t.Fatal("first ordinary edit failed after format upgrade", err)
	}
}

func TestStoryFormatBatchFailureRollsBackEveryDocumentAndPreparedPin(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	a := legacyStoredStory(t, s, "owner", "1.1")
	b := legacyStoredStory(t, s, "owner", "1.2")
	if _, err := db.Exec("CREATE TRIGGER synthetic_format_failure BEFORE UPDATE ON galgame_story_documents WHEN OLD.project_id='" + b.ID + "' BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateStories(ctx, "owner", 100, snapshotAuthorized); err == nil {
		t.Fatal("format SQL failure not exercised")
	}
	for _, p := range []Project{a, b} {
		if count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE project_id=? AND revision=0", p.ID) != 1 {
			t.Fatal("partial batch committed")
		}
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 || count(t, adb, "SELECT count(*) FROM asset_reference_sets WHERE resource_revision<>0") != 0 {
		t.Fatal("failed batch changed retention or left preparation")
	}
	db.Exec("DROP TRIGGER synthetic_format_failure")
	result, err := s.MigrateStories(ctx, "owner", 100, snapshotAuthorized)
	if err != nil || result.Migrated != 2 {
		t.Fatal("known rollback could not retry safely", result, err)
	}
}

func TestStoryFormatUpgradeRefusesUnverifiedProjectionAndRevocation(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := legacyStoredStory(t, s, "owner", "1.3")
	addFile(t, adb, "retained-original", "owner")
	var doc map[string]any
	json.Unmarshal(assetDoc(t, "retained-original"), &doc)
	doc["schemaVersion"] = "1.3"
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE galgame_story_documents SET document=? WHERE project_id=?", string(raw), p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateStories(ctx, "owner", 100, snapshotAuthorized); err == nil {
		t.Fatal("unverified projection upgraded")
	}
	if _, err := db.Exec("INSERT INTO galgame_project_asset_references(id,project_id,asset_id,created_at) VALUES('generated-reference',?,'retained-original',?)", p.ID, now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateStories(ctx, "owner", 100, func(context.Context) error { return fault.New(401, "unauthorized", "Generated revocation") }); err == nil {
		t.Fatal("revoked upgrade committed")
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE project_id=? AND revision=0", p.ID) != 1 || count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 {
		t.Fatal("revocation changed original or leaked preparation")
	}
	if _, err := db.Exec("UPDATE galgame_story_documents SET revision=? WHERE project_id=?", int64(math.MaxInt64), p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateStories(ctx, "owner", 100, snapshotAuthorized); err == nil {
		t.Fatal("story revision overflow accepted")
	}
}

func TestStoryFormatCASConflictRemainsPendingWithoutChangingProtection(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := legacyStoredStory(t, s, "owner", "1.0")
	if _, err := db.Exec("CREATE TRIGGER synthetic_format_conflict BEFORE UPDATE ON galgame_story_documents BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	result, err := s.MigrateStories(ctx, "owner", 1, snapshotAuthorized)
	if err != nil || result.Migrated != 0 || result.Conflicts != 1 || result.Remaining != 1 {
		t.Fatal("CAS conflict lost pending state", result, err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE project_id=? AND revision=0", p.ID) != 1 || count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 {
		t.Fatal("conflict advanced state or kept preparations")
	}
}

func TestStoryFormatConflictReleasedWhenAnotherDeliveryIsPending(t *testing.T) {
	s, db, files := fixture(t)
	ctx := t.Context()
	legacyStoredStory(t, s, "owner", "1.0")
	legacyStoredStory(t, s, "owner", "1.3")
	// Inventory is read by project ID. The earlier update succeeds but its
	// delivery is delayed, and the later update loses the revision check.
	if _, err := db.Exec(`CREATE TRIGGER hold_later BEFORE UPDATE ON galgame_story_documents
        WHEN OLD.project_id=(SELECT max(project_id) FROM galgame_story_documents)
        BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	holdStoryDelivery(t, db)
	out, err := s.MigrateStories(ctx, "owner", 2, snapshotAuthorized)
	if err == nil || out.Migrated != 1 || out.Conflicts != 1 {
		t.Fatal("expected one pending delivery and one conflict", out, err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_reference_mutations WHERE state='commit'") != 1 ||
		count(t, files, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 {
		t.Fatal("blocked delivery retained the other project's unused reference")
	}
	resumeStoryDelivery(t, db)
	if err := s.References.ResumePending(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TRIGGER hold_later"); err != nil {
		t.Fatal(err)
	}
	retry, err := s.MigrateStories(ctx, "owner", 2, snapshotAuthorized)
	if err != nil || retry.Migrated != 1 || retry.Current != 2 {
		t.Fatal("retry", retry, err)
	}
}
