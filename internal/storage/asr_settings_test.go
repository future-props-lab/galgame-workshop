package storage

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"sync"
	"testing"
)

func TestASRSettingsPreserveOmittedModelAndExplicitClearWithIndependentCAS(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	ready := func(_ context.Context, id string) (bool, error) { return id == "generated-model", nil }
	initial, err := s.ASRSettings(ctx, "owner", p.ID, ready)
	if err != nil || initial.Model != nil || initial.Ready || initial.Language != "auto" || initial.Concurrency != 2 || initial.Revision != 0 {
		t.Fatal("initial settings differ", err)
	}
	chosen, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Model: json.RawMessage(`"generated-model"`)}, ready, authorize)
	if err != nil || chosen.Model == nil || *chosen.Model != "generated-model" || !chosen.Ready || chosen.Revision != 1 {
		t.Fatal("explicit ready model not saved", err)
	}
	language := "ja"
	changed, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 1, Language: &language}, ready, authorize)
	if err != nil || changed.Model == nil || *changed.Model != "generated-model" || changed.Language != "ja" || changed.Revision != 2 {
		t.Fatal("omitted model cleared selection", err)
	}
	_, err = s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 2, Model: json.RawMessage(`"missing"`)}, ready, authorize)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "asr_model_unavailable" {
		t.Fatal("unavailable model accepted", err)
	}
	cleared, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 2, Model: json.RawMessage(`null`)}, ready, authorize)
	if err != nil || cleared.Model != nil || cleared.Ready || cleared.Language != "ja" || cleared.Revision != 3 {
		t.Fatal("explicit null did not clear only model", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE revision=0") != 1 || count(t, db, "SELECT count(*) FROM galgame_workshop_projects WHERE revision=0") != 1 {
		t.Fatal("ASR settings advanced unrelated versions")
	}
	if _, err := s.ASRSettings(ctx, "other", p.ID, ready); err == nil {
		t.Fatal("foreign ASR settings exposed")
	}
	if _, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 3, Language: &language}, ready, func(context.Context) error { return fault.New(401, "unauthorized", "Synthetic revoked") }); err == nil {
		t.Fatal("revoked settings write committed")
	}
	current, _ := s.ASRSettings(ctx, "owner", p.ID, ready)
	if current.Revision != 3 {
		t.Fatal("denied write changed revision")
	}
}

func TestASRSettingsConcurrentWinnerAndUnspecifiedColumnsKeepMatchingVersion(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	ready := func(context.Context, string) (bool, error) { return true, nil }
	var group sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 8 {
		group.Go(func() {
			n := 4
			_, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Concurrency: &n}, ready, authorize)
			if err == nil {
				mu.Lock()
				wins++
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
	if wins != 1 {
		t.Fatal("ASR CAS winner count incorrect", wins)
	}
	language := "ja"
	// Interleave one competing update before the transaction. Later session
	// checks run inside the transaction and must not re-enter this database.
	advance := sync.OnceValue(func() error {
		_, err := db.Exec("UPDATE galgame_asset_settings SET asr_model_id='generated-model',concurrency=7,revision=2 WHERE project_id=?", p.ID)
		return err
	})
	out, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 2, Language: &language}, ready, func(context.Context) error { return advance() })
	if err != nil || out.Model == nil || *out.Model != "generated-model" || out.Concurrency != 7 || out.Language != "ja" || out.Revision != 3 || !out.Ready {
		t.Fatal("patch overwrote columns from the matching version", out, err)
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_asr_settings_failure BEFORE UPDATE ON galgame_asset_settings BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PatchASRSettings(ctx, "owner", p.ID, ASRSettingsPatch{Expected: 3, Model: json.RawMessage(`null`)}, ready, authorize); err == nil {
		t.Fatal("failed ASR settings write returned success")
	}
	current, err := s.ASRSettings(ctx, "owner", p.ID, ready)
	if err != nil || current.Model == nil || current.Revision != 3 {
		t.Fatal("failed settings write lost selection", err)
	}
}
