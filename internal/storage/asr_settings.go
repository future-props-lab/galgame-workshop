package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"math"
	"slices"
	"unicode/utf8"
)

type ASRSettings struct {
	Model       *string `json:"modelId"`
	Ready       bool    `json:"modelReady"`
	Language    string  `json:"defaultLanguage"`
	Concurrency int     `json:"concurrency"`
	Revision    int64   `json:"revision"`
}
type ASRSettingsPatch struct {
	Expected    int64           `json:"expectedRevision"`
	Model       json.RawMessage `json:"modelId"`
	Language    *string         `json:"defaultLanguage"`
	Concurrency *int            `json:"concurrency"`
}
type ASRModelReady func(context.Context, string) (bool, error)

func readASRSettings(ctx context.Context, q query, id string) (ASRSettings, error) {
	var out ASRSettings
	var model sql.NullString
	err := q.QueryRowContext(ctx, "SELECT asr_model_id,default_language,concurrency,revision FROM galgame_asset_settings WHERE project_id=?", id).Scan(&model, &out.Language, &out.Concurrency, &out.Revision)
	if model.Valid {
		out.Model = &model.String
	}
	return out, err
}
func (s *Store) ensureASRSettings(ctx context.Context, owner, id string) (ASRSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out ASRSettings
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, id); err != nil {
			return err
		}
		var err error
		out, err = readASRSettings(ctx, tx, id)
		if err != sql.ErrNoRows {
			return err
		}
		if err := requireMetadataWrite(tx.ExecContext(ctx, "INSERT INTO galgame_asset_settings(project_id,asr_model_id,default_language,concurrency,revision,updated_at) VALUES(?,NULL,'auto',2,0,?)", id, now())); err != nil {
			return err
		}
		out = ASRSettings{Language: "auto", Concurrency: 2}
		return nil
	})
	return out, err
}
func asrReady(ctx context.Context, model *string, ready ASRModelReady) (bool, error) {
	if model == nil || *model == "" || !originalID.MatchString(*model) {
		return false, nil
	}
	if ready == nil {
		return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型目录暂不可用")
	}
	return ready(ctx, *model)
}
func (s *Store) ASRSettings(ctx context.Context, owner, id string, ready ASRModelReady) (ASRSettings, error) {
	out, err := s.ensureASRSettings(ctx, owner, id)
	if err != nil {
		return out, err
	}
	out.Ready, err = asrReady(ctx, out.Model, ready)
	return out, err
}

var asrRevisionChanged = errors.New("ASR settings revision changed")

func (s *Store) PatchASRSettings(ctx context.Context, owner, id string, body ASRSettingsPatch, ready ASRModelReady, authorize func(context.Context) error) (ASRSettings, error) {
	var out ASRSettings
	if body.Expected < 0 || body.Expected == math.MaxInt64 || body.Language != nil && !slices.Contains([]string{"auto", "zh", "ja"}, *body.Language) || body.Concurrency != nil && (*body.Concurrency < 1 || *body.Concurrency > 8) {
		return out, fault.New(422, "validation_error", "语音识别设置无效")
	}
	var explicitModel *string
	if len(body.Model) > 0 {
		if json.Unmarshal(body.Model, &explicitModel) != nil {
			return out, fault.New(422, "validation_error", "模型标识无效")
		}
		if explicitModel != nil && (!utf8.ValidString(*explicitModel) || utf8.RuneCountInString(*explicitModel) > 36) {
			return out, fault.New(422, "validation_error", "模型标识无效")
		}
	}
	current, err := s.ensureASRSettings(ctx, owner, id)
	if err != nil {
		return out, err
	}
	out = current
	if len(body.Model) > 0 {
		out.Model = explicitModel
	}
	out.Ready, err = asrReady(ctx, out.Model, ready)
	if err != nil {
		return ASRSettings{}, err
	}
	if len(body.Model) > 0 && explicitModel != nil && !out.Ready {
		return ASRSettings{}, fault.New(400, "asr_model_unavailable", "只能选择已启用的 OpenAI 兼容语音识别模型")
	}
	if authorize == nil {
		return ASRSettings{}, fault.New(403, "forbidden", "语音识别设置需要当前授权")
	}
	if err := authorize(ctx); err != nil {
		return ASRSettings{}, err
	}
	if body.Language != nil {
		out.Language = *body.Language
	}
	if body.Concurrency != nil {
		out.Concurrency = *body.Concurrency
	}
	out.Revision = body.Expected + 1
	plannedModel, plannedReady := out.Model, out.Ready
	s.mu.Lock()
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, id); err != nil {
			return err
		}
		if err := authorize(ctx); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "UPDATE galgame_asset_settings SET asr_model_id=CASE WHEN ? THEN ? ELSE asr_model_id END,default_language=COALESCE(?,default_language),concurrency=COALESCE(?,concurrency),revision=?,updated_at=? WHERE project_id=? AND revision=?", len(body.Model) > 0, explicitModel, body.Language, body.Concurrency, body.Expected+1, now(), id, body.Expected)
		if err := sqlite.RequireOne(result, err, asrRevisionChanged); err != nil {
			return err
		}
		out, err = readASRSettings(ctx, tx, id)
		if err != nil {
			return err
		}
		return authorize(ctx)
	})
	s.mu.Unlock()
	if errors.Is(err, asrRevisionChanged) {
		latest, readErr := s.ASRSettings(ctx, owner, id, ready)
		if readErr != nil {
			return ASRSettings{}, readErr
		}
		return ASRSettings{}, fault.Revision(body.Expected, latest.Revision, latest)
	}
	if err != nil {
		return ASRSettings{}, err
	}
	if plannedModel == nil && out.Model == nil || plannedModel != nil && out.Model != nil && *plannedModel == *out.Model {
		out.Ready = plannedReady
	} else {
		out.Ready, err = asrReady(ctx, out.Model, ready)
	}
	return out, err
}
