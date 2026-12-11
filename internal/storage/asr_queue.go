package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

const nativeASRPrefix = "go-asr-v1:"

func ASRSession(projectID string) string { return "galgame-asr:" + projectID }

type ASRCreate struct {
	Assets   *[]string `json:"assetIds"`
	Language *string   `json:"language"`
	Force    bool      `json:"force"`
}

// ASRModelPlan comes from one Core public catalog snapshot. It is never a
// caller-supplied connection, URL or provider credential.
type ASRModelPlan struct {
	SettingsRevision int64  `json:"settings_revision"`
	ModelID          string `json:"model_id"`
	ProviderID       string `json:"provider_id"`
	ProviderName     string `json:"provider_name"`
	ConnectionID     string `json:"connection_id"`
	Model            string `json:"model"`
	ByteLimit        int64  `json:"byte_limit"`
	Language         string `json:"language"`
}
type NativeASRIntent struct {
	Schema        int                      `json:"schema_version"`
	Authorization apphost.JobAuthorization `json:"authorization"`
	Model         ASRModelPlan             `json:"model"`
	Input         *ASRExactInput           `json:"input"`
}
type ASRExactInput struct {
	Name  string `json:"name"`
	MIME  string `json:"mime_type"`
	SHA   string `json:"sha256"`
	Bytes int64  `json:"byte_size"`
}

func (s *Store) EnqueueASR(ctx context.Context, owner, projectID string, body ASRCreate, plan ASRModelPlan, proof apphost.JobAuthorization, token string, authorize func(context.Context) error) ([]ASRTask, error) {
	if plan.ModelID == "" || plan.ConnectionID == "" || plan.Model == "" || plan.ByteLimit < 1 || plan.ByteLimit > 100<<20 {
		return nil, fault.New(422, "asr_model_unavailable", "语音识别模型尚未就绪")
	}
	if proof.OwnerID != owner || proof.AccountID == "" || proof.SessionID == "" || token == "" || authorize == nil {
		return nil, fault.New(401, "unauthorized", "任务需要有效的 Core 应用会话")
	}
	if body.Assets != nil && len(*body.Assets) > 500 {
		return nil, fault.New(422, "validation_error", "一次最多选择 500 份素材")
	}
	language := plan.Language
	if body.Language != nil {
		language = *body.Language
	}
	if language != "auto" && language != "zh" && language != "ja" {
		return nil, fault.New(422, "validation_error", "识别语言无效")
	}
	if err := s.resumeProjectUploads(ctx, owner, projectID); err != nil {
		return nil, err
	}
	if err := authorize(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, projectID, ""); err != nil {
		return nil, err
	}
	originals, err := s.files.StoryCatalog(ctx, owner, projectID, "")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(originals, func(i, j int) bool {
		a, b := originals[i], originals[j]
		if a.DisplayName != b.DisplayName {
			return a.DisplayName < b.DisplayName
		}
		return a.ID < b.ID
	})
	requested := map[string]bool{}
	if body.Assets != nil {
		for _, id := range *body.Assets {
			requested[id] = true
		}
	}
	pending, err := s.unsettledOriginals(ctx, owner, projectID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		settings, err := readASRSettings(ctx, tx, projectID)
		if err != nil {
			return err
		}
		if settings.Revision != plan.SettingsRevision || settings.Model == nil || *settings.Model != plan.ModelID {
			return fault.New(409, "asr_settings_changed", "语音识别设置已变化")
		}
		metadata, err := readCatalogMetadata(ctx, tx, projectID)
		if err != nil {
			return err
		}
		for _, a := range originals {
			if a.Kind != "audio" || body.Assets != nil && !requested[a.ID] {
				continue
			}
			if pending[a.ID] {
				return fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
			}
			m, ok := metadata[a.ID]
			if !ok || m.Category != "voice" || !body.Force && m.TranscriptStatus == "ready" {
				continue
			}
			var prior, priorOwner, status, priorLanguage string
			var priorModel sql.NullString
			var force bool
			err := tx.QueryRowContext(ctx, "SELECT t.id,t.owner_user_id,t.status,t.model_id,t.language,t.force FROM galgame_asset_transcription_tasks t JOIN galgame_asr_dispatches d ON d.task_id=t.id WHERE t.project_id=? AND t.asset_id=? ORDER BY t.created_at DESC LIMIT 1", projectID, a.ID).Scan(&prior, &priorOwner, &status, &priorModel, &priorLanguage, &force)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil {
				if priorOwner != owner {
					return fault.New(409, "asr_task_scope_conflict", "语音识别任务存在冲突归属")
				}
				if status != "queued" && status != "running" {
					return fault.New(409, "asr_result_unconfirmed", "原识别结果尚待核对，不重复提交")
				}
				if priorModel.String != plan.ModelID || priorLanguage != language || force != body.Force {
					return fault.New(409, "asr_asset_busy", "同一素材已有不同设置的识别任务")
				}
				var assertion string
				if err := tx.QueryRowContext(ctx, "SELECT assertion FROM galgame_asr_dispatches WHERE task_id=? AND owner_user_id=?", prior, owner).Scan(&assertion); err != nil {
					return err
				}
				if strings.HasPrefix(assertion, nativeASRPrefix) {
					work, err := readASRWork(ctx, tx, owner, prior)
					if err != nil {
						return err
					}
					if work.Intent.Authorization.AccountID != proof.AccountID {
						return fault.New(401, "unauthorized", "原任务账号与当前授权不符")
					}
					work.Intent.Authorization = proof
					raw, err := json.Marshal(work.Intent)
					if err != nil {
						return err
					}
					if _, err := tx.ExecContext(ctx, "UPDATE galgame_asr_dispatches SET assertion=?,input=?,checked_at=? WHERE owner_user_id=? AND task_id=?", nativeASRPrefix+token, string(raw), now(), owner, prior); err != nil {
						return err
					}
					if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_transcription_tasks SET error=NULL,revision=revision+1 WHERE owner_user_id=? AND id=? AND error IS NOT NULL AND revision<?", owner, prior, math.MaxInt64); err != nil {
						return err
					}
				}
				ids = append(ids, prior)
				continue
			}
			id := uuid.NewString()
			stamp := now()
			_, err = tx.ExecContext(ctx, "INSERT INTO galgame_asset_transcription_tasks(id,owner_user_id,project_id,asset_id,provider_id,provider_name,model_id,model_slug,language,force,status,result_segments,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,'queued','[]',0,?)", id, owner, projectID, a.ID, plan.ProviderID, plan.ProviderName, plan.ModelID, plan.Model, language, body.Force, stamp)
			if err != nil {
				return err
			}
			effective := plan
			effective.Language = language
			input, err := json.Marshal(NativeASRIntent{Schema: 1, Authorization: proof, Model: effective})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_asr_dispatches(task_id,owner_user_id,assertion,asset_revision,transcript_revision,byte_limit,input,checked_at) VALUES(?,?,?,?,?,?,?,?)", id, owner, nativeASRPrefix+token, a.Revision, m.TranscriptRevision, plan.ByteLimit, string(input), stamp); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET transcript_status='queued',updated_at=? WHERE project_id=? AND asset_id=?", stamp, projectID, a.ID); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]ASRTask, 0, len(ids))
	for _, id := range ids {
		task, err := readASRTask(ctx, s.db, owner, projectID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, nil
}
