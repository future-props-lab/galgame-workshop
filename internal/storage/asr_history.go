package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type ASRTask struct {
	ID       string          `json:"id"`
	AssetID  string          `json:"assetId"`
	Provider string          `json:"providerName"`
	Model    string          `json:"modelSlug"`
	Language string          `json:"language"`
	Force    bool            `json:"force"`
	Status   string          `json:"status"`
	Text     *string         `json:"resultText"`
	Segments json.RawMessage `json:"resultSegments"`
	Error    *string         `json:"error"`
	Revision int64           `json:"revision"`
	Created  string          `json:"createdAt"`
	Started  *string         `json:"startedAt"`
	Finished *string         `json:"finishedAt"`
}

const asrTaskColumns = "id,asset_id,provider_name,model_slug,language,force,status,result_text,result_segments,error,revision,CAST(created_at AS TEXT),CAST(started_at AS TEXT),CAST(finished_at AS TEXT)"

func scanASRTask(row interface{ Scan(...any) error }) (ASRTask, error) {
	var task ASRTask
	var text, errorText, started, finished sql.NullString
	var segments string
	if err := row.Scan(&task.ID, &task.AssetID, &task.Provider, &task.Model, &task.Language, &task.Force, &task.Status, &text, &segments, &errorText, &task.Revision, &task.Created, &started, &finished); err != nil {
		if err == sql.ErrNoRows {
			return task, fault.New(404, "not_found", "语音识别任务不存在")
		}
		return task, err
	}
	if text.Valid {
		task.Text = &text.String
	}
	if errorText.Valid {
		task.Error = &errorText.String
	}
	task.Created = timestamp(task.Created)
	if started.Valid {
		value := timestamp(started.String)
		task.Started = &value
	}
	if finished.Valid {
		value := timestamp(finished.String)
		task.Finished = &value
	}
	if segments == "null" {
		segments = "[]"
	}
	if !json.Valid([]byte(segments)) {
		return task, fault.New(422, "invalid_asr_history", "语音识别历史不可读，原文未修改")
	}
	task.Segments = json.RawMessage(segments)
	return task, nil
}
func readASRTask(ctx context.Context, q query, owner, projectID, id string) (ASRTask, error) {
	return scanASRTask(q.QueryRowContext(ctx, "SELECT "+asrTaskColumns+" FROM galgame_asset_transcription_tasks WHERE owner_user_id=? AND project_id=? AND id=?", owner, projectID, id))
}

func (s *Store) ASRHistory(ctx context.Context, owner, id string) ([]ASRTask, error) {
	if _, err := project(ctx, s.db, owner, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+asrTaskColumns+" FROM galgame_asset_transcription_tasks WHERE project_id=? AND owner_user_id=? ORDER BY created_at DESC LIMIT 500", id, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ASRTask{}
	for rows.Next() {
		task, err := scanASRTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}
