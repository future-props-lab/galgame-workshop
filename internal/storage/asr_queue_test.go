package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"strings"
	"sync"
	"testing"
)

func asrFixture(t *testing.T) (*Store, *sql.DB, *sql.DB, Project, ASRModelPlan, apphost.JobAuthorization) {
	t.Helper()
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	_, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Model: json.RawMessage(`"generated-model"`)}, func(context.Context, string) (bool, error) { return true, nil }, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	plan := ASRModelPlan{SettingsRevision: 1, ModelID: "generated-model", ProviderID: "generated-provider", ProviderName: "Generated provider", ConnectionID: "generated-provider", Model: "generated-asr", ByteLimit: 10 << 20, Language: "auto"}
	proof := apphost.JobAuthorization{AccountID: "canonical", OwnerID: "owner", Role: "user", SessionID: "generated-session-id"}
	return s, db, adb, p, plan, proof
}
func addVoice(t *testing.T, db, adb *sql.DB, projectID, id string, scoped bool) {
	t.Helper()
	addFile(t, adb, id, "owner")
	if scoped {
		if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=? WHERE id=?", projectID, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,'voice',?,'auto','pending',0,'[]','2026-01-01')", id, projectID, "voice/"+id+".wav"); err != nil {
		t.Fatal(err)
	}
}
func TestASRBatchAdmissionIsAtomicScopedAndDeduplicatesActiveWork(t *testing.T) {
	s, db, adb, p, plan, proof := asrFixture(t)
	ctx := context.Background()
	addVoice(t, db, adb, p.ID, "first", true)
	addVoice(t, db, adb, p.ID, "second", true)
	addVoice(t, db, adb, p.ID, "unrelated-library", false)
	var group sync.WaitGroup
	responses := make(chan []ASRTask, 8)
	for range 8 {
		group.Go(func() {
			out, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{}, plan, proof, "synthetic-token", func(context.Context) error { return nil })
			if err != nil {
				t.Error(err)
				return
			}
			responses <- out
		})
	}
	group.Wait()
	close(responses)
	var ids [2]string
	for out := range responses {
		if len(out) != 2 {
			t.Fatal("admission widened library scope", len(out))
		}
		if ids[0] != "" && (out[0].ID != ids[0] || out[1].ID != ids[1]) {
			t.Fatal("active ASR work duplicated")
		}
		ids = [2]string{out[0].ID, out[1].ID}
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "synthetic-token") {
			t.Fatal("task DTO exposed credential")
		}
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks") != 2 || count(t, db, "SELECT count(*) FROM galgame_asr_dispatches") != 2 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE transcript_status='queued'") != 2 {
		t.Fatal("task and dispatch admission not atomic")
	}
	var private string
	if err := db.QueryRow("SELECT input FROM galgame_asr_dispatches LIMIT 1").Scan(&private); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(private, "synthetic-token") || !strings.Contains(private, "account_id") {
		t.Fatal("native identity snapshot/credential boundary wrong")
	}
	_, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{Force: true}, plan, proof, "synthetic-token", func(context.Context) error { return nil })
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "asr_asset_busy" {
		t.Fatal("different active settings were silently reused", err)
	}
	empty := []string{}
	out, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{Assets: &empty}, plan, proof, "synthetic-token", func(context.Context) error { return nil })
	if err != nil || len(out) != 0 {
		t.Fatal("empty selection widened to all voices", err)
	}
	if _, err := s.EnqueueASR(ctx, "other", p.ID, ASRCreate{}, plan, proof, "synthetic-token", func(context.Context) error { return nil }); err == nil {
		t.Fatal("foreign task admitted")
	}
	if _, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{}, plan, proof, "synthetic-token", func(context.Context) error { return fault.New(401, "unauthorized", "Synthetic revoked") }); err == nil {
		t.Fatal("revoked task admitted")
	}
}
func TestASRBusyConflictRollsBackEarlierMembersAndUnknownLedgerBlocksReissue(t *testing.T) {
	s, db, adb, p, plan, proof := asrFixture(t)
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	addVoice(t, db, adb, p.ID, "a-new", true)
	addVoice(t, db, adb, p.ID, "z-busy", true)
	selected := []string{"z-busy"}
	prior, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{Assets: &selected}, plan, proof, "synthetic-token", authorize)
	if err != nil || len(prior) != 1 {
		t.Fatal(err)
	}
	if _, err := s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{Force: true}, plan, proof, "synthetic-token", authorize); err == nil {
		t.Fatal("conflicting batch accepted")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks") != 1 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id='a-new' AND transcript_status='pending'") != 1 {
		t.Fatal("conflicting batch published partial task")
	}
	if _, err := db.Exec("UPDATE galgame_asset_transcription_tasks SET status='failed' WHERE id=?", prior[0].ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.EnqueueASR(ctx, "owner", p.ID, ASRCreate{Assets: &selected}, plan, proof, "synthetic-token", authorize)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "asr_result_unconfirmed" {
		t.Fatal("unsettled failed ledger started a new attempt", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks") != 1 {
		t.Fatal("unknown result generated a replacement task")
	}
}
