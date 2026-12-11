package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"os"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

type ASRSelection struct {
	Owner, ID, Project string
	Concurrency        int
}
type ASRWork struct {
	Task                                         ASRTask
	Owner, Project                               string
	Credential                                   string `json:"-"`
	Intent                                       NativeASRIntent
	AssetRevision, TranscriptRevision, ByteLimit int64
}
type ASRResult struct {
	Status   string                       `json:"status"`
	Text     *string                      `json:"text"`
	Segments []protocol.TranscriptSegment `json:"segments"`
	Error    *string                      `json:"error"`
}

// NoteASR exposes a safe pending explanation without turning an uncertain
// provider result into a failed attempt that could be submitted again.
func (s *Store) NoteASR(ctx context.Context, owner, id, message string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE galgame_asset_transcription_tasks SET error=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND status IN ('queued','running') AND revision<? AND (error IS NULL OR error<>?) AND id IN (SELECT task_id FROM galgame_asr_dispatches WHERE owner_user_id=? AND assertion LIKE ?)", message, owner, id, math.MaxInt64, message, owner, nativeASRPrefix+"%")
	return err
}

func readASRWork(ctx context.Context, q query, owner, id string) (ASRWork, error) {
	var work ASRWork
	var dispatchOwner, credential string
	var raw sql.NullString
	var model, provider sql.NullString
	err := q.QueryRowContext(ctx, "SELECT t.project_id,t.model_id,t.provider_id,d.owner_user_id,d.assertion,d.asset_revision,d.transcript_revision,d.byte_limit,d.input FROM galgame_asset_transcription_tasks t JOIN galgame_asr_dispatches d ON d.task_id=t.id WHERE t.owner_user_id=? AND t.id=?", owner, id).Scan(&work.Project, &model, &provider, &dispatchOwner, &credential, &work.AssetRevision, &work.TranscriptRevision, &work.ByteLimit, &raw)
	if err == sql.ErrNoRows {
		return work, fault.New(404, "not_found", "语音识别任务不存在")
	}
	if err != nil {
		return work, err
	}
	work.Owner = owner
	if dispatchOwner != owner || !strings.HasPrefix(credential, nativeASRPrefix) || !raw.Valid {
		return work, fault.New(409, "legacy_asr_requires_reconcile", "旧识别任务需要原属协议核对，不重新提交")
	}
	work.Credential = strings.TrimPrefix(credential, nativeASRPrefix)
	decoder := json.NewDecoder(strings.NewReader(raw.String))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&work.Intent) != nil || decoder.Decode(new(any)) != io.EOF {
		return work, fault.New(503, "asr_intent_unreadable", "识别输入记录不可读，未重新提交")
	}
	task, err := readASRTask(ctx, q, owner, work.Project, id)
	if err != nil {
		return work, err
	}
	work.Task = task
	intent := work.Intent
	if intent.Schema != 1 || intent.Authorization.OwnerID != owner || intent.Authorization.AccountID == "" || intent.Authorization.SessionID == "" || work.Credential == "" || intent.Model.ModelID != model.String || intent.Model.ProviderID != provider.String || intent.Model.ProviderName != task.Provider || intent.Model.Model != task.Model || intent.Model.Language != task.Language || intent.Model.ConnectionID == "" || intent.Model.ByteLimit != work.ByteLimit || work.ByteLimit < 1 || work.ByteLimit > 100<<20 || work.AssetRevision < 0 || work.TranscriptRevision < 0 {
		return work, fault.New(503, "asr_intent_unreadable", "识别身份、模型或输入记录不符，未重新提交")
	}
	return work, nil
}

// ASRSelections ignores old assertion formats. Their outcomes require their
// original protocol; running the Go worker must never replay those attempts.
func (s *Store) ASRSelections(ctx context.Context) ([]ASRSelection, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT t.owner_user_id,t.id,t.project_id,COALESCE(s.concurrency,2) FROM galgame_asset_transcription_tasks t JOIN galgame_asr_dispatches d ON d.task_id=t.id LEFT JOIN galgame_asset_settings s ON s.project_id=t.project_id WHERE t.status IN ('queued','running') AND t.owner_user_id=d.owner_user_id AND d.assertion LIKE ? ORDER BY d.checked_at,t.created_at,t.id LIMIT 100", nativeASRPrefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ASRSelection{}
	for rows.Next() {
		var row ASRSelection
		if err := rows.Scan(&row.Owner, &row.ID, &row.Project, &row.Concurrency); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *Store) ClaimASR(ctx context.Context, owner, id string) (ASRWork, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var work ASRWork
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		work, err = readASRWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if work.Task.Status != "queued" && work.Task.Status != "running" {
			return fault.New(409, "asr_task_ended", "语音识别任务已结束")
		}
		if _, err := project(ctx, tx, owner, work.Project); err != nil {
			return err
		}
		stamp := now()
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_asr_dispatches SET checked_at=? WHERE owner_user_id=? AND task_id=?", stamp, owner, id); err != nil {
			return err
		}
		if work.Task.Status == "queued" {
			if work.Task.Revision == math.MaxInt64 {
				return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
			}
			if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_transcription_tasks SET status='running',started_at=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND status='queued'", stamp, owner, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET transcript_status='running',updated_at=? WHERE project_id=? AND asset_id=? AND transcript_revision=?", stamp, work.Project, work.Task.AssetID, work.TranscriptRevision); err != nil {
				return err
			}
		}
		work, err = readASRWork(ctx, tx, owner, id)
		return err
	})
	return work, err
}

func (s *Store) ASROriginal(ctx context.Context, work ASRWork) (*os.File, ASRExactInput, error) {
	var input ASRExactInput
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := project(ctx, s.db, work.Owner, work.Project); err != nil {
		return nil, input, err
	}
	if err := s.settleFileChanges(ctx, work.Owner, work.Project, work.Task.AssetID); err != nil {
		return nil, input, err
	}
	files, err := s.files.StoryCatalog(ctx, work.Owner, work.Project, "")
	if err != nil {
		return nil, input, err
	}
	found := false
	for _, a := range files {
		if a.ID == work.Task.AssetID && a.Kind == "audio" && a.Revision == work.AssetRevision {
			found = true
			break
		}
	}
	if !found {
		return nil, input, fault.New(409, "asr_input_changed", "识别原件已变化或缺失")
	}
	f, a, err := s.files.Content(ctx, work.Owner, work.Task.AssetID)
	if err != nil {
		return nil, input, err
	}
	if !a.GalgameProjectID.Valid || a.GalgameProjectID.String != work.Project || a.ProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.Revision != work.AssetRevision || a.Kind != "audio" {
		f.Close()
		return nil, input, fault.New(409, "asr_input_changed", "识别原件已变化或缺失")
	}
	if a.ByteSize < 1 || a.ByteSize > work.ByteLimit {
		f.Close()
		return nil, input, fault.New(413, "asr_input_too_large", "语音原件超过当前模型大小限制")
	}
	return f, ASRExactInput{Name: a.OriginalFilename, MIME: a.MIMEType, Bytes: a.ByteSize}, nil
}

// RememberASRInput binds the original and dispatch admission in one source
// transaction before Core sees any upload or task submission.
func (s *Store) RememberASRInput(ctx context.Context, calls *dispatch.Store, work ASRWork, input ASRExactInput, envelope dispatch.Envelope, fingerprint string) (dispatch.Record, *dispatch.IssuePermit, error) {
	return calls.AdmitOwned(ctx, work.Owner, work.Task.ID, fingerprint, envelope, func(tx *sql.Tx, _ dispatch.Record) error {
		current, err := readASRWork(ctx, tx, work.Owner, work.Task.ID)
		if err != nil {
			return err
		}
		if current.Task.Status != "running" {
			return fault.New(409, "asr_task_ended", "语音识别任务已结束")
		}
		if current.Intent.Input != nil && *current.Intent.Input != input {
			return fault.New(409, "asr_input_changed", "语音识别原件已变化")
		}
		if input.Bytes < 1 || input.Bytes > current.ByteLimit || input.SHA == "" || input.Name == "" || !strings.HasPrefix(input.MIME, "audio/") {
			return fault.New(422, "invalid_asr_input", "语音识别输入描述无效")
		}
		request := envelope.Request
		if request.ApplicationID != "dsh-galgame-workshop" || request.RequestID != current.Task.ID || request.SessionID != ASRSession(current.Project) || request.Kind != "model" || request.Capability != "speech_recognition" || request.ConnectionID != current.Intent.Model.ConnectionID || request.Model != current.Intent.Model.Model || request.Prompt != "" || len(request.Messages) > 0 || len(request.Tools) > 0 || len(request.ResourceIDs) > 0 || envelope.ResourceID != "" || envelope.Input.SHA256 != input.SHA || envelope.Input.Bytes != input.Bytes || envelope.Input.Name != input.Name || envelope.Input.MIME != input.MIME {
			return fault.New(409, "asr_input_changed", "识别调用与原输入范围不符")
		}
		parameters, err := jsonio.PythonJSONCompact(request.Parameters)
		if err != nil {
			return err
		}
		wanted, err := jsonio.PythonJSONCompact(map[string]any{"language": current.Task.Language})
		if err != nil {
			return err
		}
		if !bytes.Equal(parameters, wanted) {
			return fault.New(409, "asr_input_changed", "识别参数与原调用不符")
		}
		current.Intent.Input = &input
		raw, err := json.Marshal(current.Intent)
		if err != nil {
			return err
		}
		written, err := tx.ExecContext(ctx, "UPDATE galgame_asr_dispatches SET input=? WHERE owner_user_id=? AND task_id=?", string(raw), work.Owner, work.Task.ID)
		if err != nil {
			return err
		}
		count, err := written.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return fault.New(503, "asr_input_unconfirmed", "识别输入未确认保存，不启动识别")
		}
		return nil
	})
}

func (s *Store) SettleASR(ctx context.Context, work ASRWork, result ASRResult) error {
	if result.Status != "completed" && result.Status != "failed" {
		return fault.New(422, "invalid_asr_result", "识别结果尚未确定")
	}
	if result.Status == "completed" && result.Text == nil {
		return fault.New(422, "invalid_asr_result", "识别结果缺少正文")
	}
	if result.Segments == nil {
		result.Segments = []protocol.TranscriptSegment{}
	}
	for _, segment := range result.Segments {
		if segment.Start < 0 || segment.End < 0 {
			return fault.New(422, "invalid_asr_result", "识别片段时间无效")
		}
	}
	segments, err := jsonio.PythonJSONCompact(result.Segments)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		current, err := readASRWork(ctx, tx, work.Owner, work.Task.ID)
		if err != nil {
			return err
		}
		if current.Task.Status != "running" {
			return fault.New(409, "asr_task_ended", "语音识别任务已结束")
		}
		if current.Task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		if result.Status == "completed" && current.TranscriptRevision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "转录版本超出存储范围，结果保留待核对")
		}
		stamp := now()
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_transcription_tasks SET status=?,result_text=?,result_segments=?,error=?,finished_at=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND status='running'", result.Status, result.Text, string(segments), result.Error, stamp, work.Owner, work.Task.ID); err != nil {
			return err
		}
		finished := result.Status == "completed"
		if finished {
			// A later manual edit wins even when the original request used force.
			if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET transcript=?,transcript_language=?,transcript_source='asr',transcript_revision=transcript_revision+1,transcript_segments=?,transcript_status='ready',updated_at=? WHERE project_id=? AND asset_id=? AND transcript_revision=? AND transcript_revision<? AND (? OR transcript_source IS NULL OR transcript_source<>'manual')", textutil.Trim(*result.Text), current.Task.Language, string(segments), stamp, current.Project, current.Task.AssetID, current.TranscriptRevision, math.MaxInt64, current.Task.Force); err != nil {
				return err
			}
		}
		status := "failed"
		if finished {
			status = "ready"
		}
		// If a manual source was retained at the original revision, finish only its
		// status. If any transcript revision changed, leave all its fields alone.
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET transcript_status=?,updated_at=? WHERE project_id=? AND asset_id=? AND transcript_revision=?", status, stamp, current.Project, current.Task.AssetID, current.TranscriptRevision); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM galgame_asr_dispatches WHERE owner_user_id=? AND task_id=?", work.Owner, work.Task.ID)
		return err
	})
}
