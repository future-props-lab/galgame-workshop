package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func TestProjectDeletionPreservesLibraryAndErasesOperationBodies(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	a := uploadDocument(t, s, p, "Generated.json")
	addFile(t, adb, "library", "owner")
	if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, "library"), context.Context.Err); err != nil {
		t.Fatal(err)
	}
	batch, err := document.ParseBatch(json.RawMessage(`{"expected_revision":1,"request_id":"saved-operation","operations":[{"entity":"variable","action":"insert","id":"flag","value":{"name":"Generated","type":"boolean","defaultValue":false}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Operations(ctx, "owner", p.ID, batch, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "other", p.ID, 0, context.Context.Err); err == nil {
		t.Fatal("foreign project deleted")
	}
	if err := s.DeleteProject(ctx, "owner", p.ID, 1, context.Context.Err); err == nil {
		t.Fatal("stale project deleted")
	}
	if err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"galgame_workshop_projects", "galgame_story_documents", "galgame_asset_metadata", "galgame_project_asset_references", "galgame_upload_intakes"} {
		if count(t, db, "SELECT count(*) FROM "+table) != 0 {
			t.Fatal("project facts survived explicit deletion", table)
		}
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE id='library'") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets WHERE id=?", a.ID) != 0 {
		t.Fatal("project deletion changed library or kept its private original")
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_pins") != 0 || count(t, adb, "SELECT count(*) FROM asset_file_deletions") != 1 {
		t.Fatal("project deletion lost reference/cleanup accounting")
	}
	var receipt string
	if err := db.QueryRow("SELECT result FROM project_operation_receipts WHERE request_id='saved-operation'").Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if json.Unmarshal([]byte(receipt), &value) != nil || value["__fpl_go_receipt__"] == nil || len(receipt) > 128 {
		t.Fatal("deleted story remains in operation receipt")
	}
	if _, err := s.Operations(ctx, "owner", p.ID, batch, context.Context.Err); err == nil {
		t.Fatal("old operation recreated deleted project")
	}
}

func TestProjectDeletionBlocksPendingUploadsTasksAndUnreleasedResultLedgers(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	member, _ := signedInput(t, "Pending.json", `{}`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	err = s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "project_upload_pending" {
		t.Fatal("unknown upload outcome did not block deletion", err)
	}
	// The test never issued receiver I/O, so this is a known unissued reservation.
	if err := s.RejectUpload(ctx, "owner", pending.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO galgame_asset_transcription_tasks(id,owner_user_id,project_id,asset_id,provider_name,model_slug,language,force,status,result_segments,revision,created_at) VALUES('generated-task','owner',?,'generated-original','Generated provider','generated','auto',0,'queued','[]',0,'2026-01-01')", p.ID); err != nil {
		t.Fatal(err)
	}
	err = s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err)
	if !errors.As(err, &problem) || problem.Code != "project_tasks_pending" {
		t.Fatal("queued task did not block deletion", err)
	}
	if _, err := db.Exec("UPDATE galgame_asset_transcription_tasks SET status='failed' WHERE id='generated-task'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO galgame_asr_dispatches(task_id,owner_user_id,assertion,asset_revision,transcript_revision,byte_limit,input,checked_at) VALUES('generated-task','owner','',0,0,1,'{}','2026-01-01')"); err != nil {
		t.Fatal(err)
	}
	err = s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err)
	if !errors.As(err, &problem) || problem.Code != "project_export_receipt_pending" {
		t.Fatal("unreleased ASR result ledger was discarded", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 || count(t, db, "SELECT count(*) FROM galgame_asr_dispatches") != 1 {
		t.Fatal("rejected delete lost accounting facts")
	}
}

func TestProjectDeletionRollsBackBeforeDecisionAndRecoversAfterDecision(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	uploadDocument(t, s, p, "Generated.json")
	if _, err := db.Exec("CREATE TRIGGER synthetic_project_failure BEFORE DELETE ON galgame_workshop_projects BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err); err == nil {
		t.Fatal("source delete failure ignored")
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets") != 1 || count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("source rollback did not restore all facts")
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_project_failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec("CREATE TRIGGER synthetic_original_removal_failure BEFORE DELETE ON visual_assets BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 503 {
		t.Fatal("receiver delete failure not reported as uncertain confirmation", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 || count(t, adb, "SELECT count(*) FROM visual_assets") != 1 || count(t, adb, "SELECT count(*) FROM asset_file_deletions") != 0 {
		t.Fatal("known delete was undone or receiver partly deleted")
	}
	if _, err := adb.Exec("DROP TRIGGER synthetic_original_removal_failure"); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(ctx, db, s.files)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.References.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reopened.References.ResumePending(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets") != 0 || count(t, adb, "SELECT count(*) FROM asset_file_deletions") != 1 || count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("restart did not settle exact project deletion")
	}
	var project string
	if err := db.QueryRow("SELECT id FROM galgame_workshop_projects").Scan(&project); err != sql.ErrNoRows {
		t.Fatal("deleted project recreated", err)
	}
}
