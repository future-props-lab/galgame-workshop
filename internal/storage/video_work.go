package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

type VideoSelection struct{ Owner, ID string }
type VideoWork struct {
	Task   VideoTask
	Intent NativeVideoIntent
	Token  string
	Upload *string
	Media  *video.SealedMedia
}

func readVideoWork(ctx context.Context, q query, owner, id string) (VideoWork, error) {
	var out VideoWork
	var projectID, raw, assertion string
	var upload, media sql.NullString
	if err := q.QueryRowContext(ctx, "SELECT t.project_id,d.plan,d.assertion,d.upload_id,d.media FROM galgame_video_export_tasks t JOIN galgame_video_dispatches d ON d.task_id=t.id WHERE t.owner_user_id=? AND d.owner_user_id=? AND t.id=?", owner, owner, id).Scan(&projectID, &raw, &assertion, &upload, &media); err != nil {
		if err == sql.ErrNoRows {
			return out, fault.New(404, "not_found", "视频导出派发记录不存在")
		}
		return out, err
	}
	if !strings.HasPrefix(assertion, nativeVideoPrefix) || len(assertion) <= len(nativeVideoPrefix) {
		return out, fault.New(503, "export_scope_unverified", "遗留导出范围尚待核对，未重新提交")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out.Intent) != nil || decoder.Decode(new(any)) != io.EOF || out.Intent.Schema != 1 || out.Intent.Authorization.OwnerID != owner || out.Intent.Authorization.AccountID == "" || out.Intent.Authorization.SessionID == "" || out.Intent.Filename == "" || len(out.Intent.Originals) > 10000 {
		return out, fault.New(503, "invalid_export_intent", "视频导出冻结记录不可读")
	}
	task, err := readVideoTask(ctx, q, owner, projectID, id)
	if err != nil {
		return out, err
	}
	out.Task = task
	out.Token = strings.TrimPrefix(assertion, nativeVideoPrefix)
	var snapshot string
	var revision int64
	if err := q.QueryRowContext(ctx, "SELECT document,story_revision FROM galgame_story_snapshots WHERE project_id=? AND id=?", projectID, task.Snapshot).Scan(&snapshot, &revision); err != nil {
		return out, err
	}
	if revision != task.StoryRevision {
		return out, fault.New(503, "invalid_export_intent", "视频导出快照版本不符")
	}
	doc, err := document.Normalize(json.RawMessage(snapshot))
	if err != nil {
		return out, err
	}
	expected, err := jsonio.PythonJSONCompact(doc.Value)
	if err != nil {
		return out, err
	}
	actual, err := jsonio.PythonJSONCompact(out.Intent.Plan.Document)
	if err != nil || !bytes.Equal(expected, actual) {
		return out, fault.New(503, "invalid_export_intent", "视频导出快照正文不符")
	}
	ids := map[string]bool{}
	for _, f := range out.Intent.Originals {
		if f.ID == "" || ids[f.ID] || f.Bytes < 1 || f.Revision < 0 {
			return out, fault.New(503, "invalid_export_intent", "视频原件范围不符")
		}
		ids[f.ID] = true
	}
	for _, id := range fileIDs(doc) {
		if !ids[id] {
			return out, fault.New(503, "invalid_export_intent", "视频快照缺少冻结原件")
		}
	}
	if len(ids) != len(fileIDs(doc)) || out.Intent.Plan.Total < 0 {
		return out, fault.New(503, "invalid_export_intent", "视频原件或时长范围不符")
	}
	if upload.Valid {
		out.Upload = &upload.String
	}
	if media.Valid {
		var value video.SealedMedia
		if json.Unmarshal([]byte(media.String), &value) != nil || value.MIME != "video/mp4" || value.Bytes < 1 || !validSnapshotSHA(value.SHA) || value.Filename != out.Intent.Filename {
			return out, fault.New(503, "invalid_export_intent", "视频成片回执不可读")
		}
		out.Media = &value
	}
	return out, nil
}
func (w VideoWork) Binding() (string, error) {
	raw, err := jsonio.PythonJSONCompact(struct {
		ID, Owner, Project string
		Plan               video.RenderRequest
		Originals          []video.File
		Filename           string
	}{w.Task.ID, w.Task.Owner, w.Task.Project, w.Intent.Plan, w.Intent.Originals, w.Intent.Filename})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (s *Store) VideoSelections(ctx context.Context) ([]VideoSelection, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT d.owner_user_id,d.task_id FROM galgame_video_dispatches d JOIN galgame_video_export_tasks t ON t.id=d.task_id AND t.owner_user_id=d.owner_user_id WHERE substr(d.assertion,1,?)=? ORDER BY d.checked_at,d.task_id LIMIT 2", len(nativeVideoPrefix), nativeVideoPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoSelection{}
	for rows.Next() {
		var value VideoSelection
		if err := rows.Scan(&value.Owner, &value.ID); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}
func (s *Store) ClaimVideo(ctx context.Context, owner, id string) (VideoWork, error) {
	var out VideoWork
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if _, err := project(ctx, tx, owner, work.Task.Project); err != nil {
			return err
		}
		if work.Task.Status == "queued" {
			if work.Task.Revision == math.MaxInt64 {
				return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
			}
			var detail map[string]json.RawMessage
			json.Unmarshal(work.Task.Detail, &detail)
			detail["phase"] = json.RawMessage(`"preparing"`)
			raw, _ := json.Marshal(detail)
			if _, err := tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET status='running',progress=1,result_detail=?,revision=revision+1,started_at=?,updated_at=? WHERE id=? AND owner_user_id=? AND status='queued'", string(raw), now(), now(), id, owner); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_video_dispatches SET checked_at=? WHERE owner_user_id=? AND task_id=?", now(), owner, id); err != nil {
			return err
		}
		out, err = readVideoWork(ctx, tx, owner, id)
		return err
	})
	return out, err
}
func (s *Store) RefreshVideoWork(ctx context.Context, owner, id string) (VideoWork, error) {
	return readVideoWork(ctx, s.db, owner, id)
}
func (s *Store) ReauthorizeVideo(ctx context.Context, owner, projectID, id string, proof apphost.JobAuthorization, token string) error {
	if token == "" || proof.OwnerID != owner {
		return fault.New(401, "unauthorized", "导出任务需要当前 Core 会话")
	}
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		task, err := readVideoTask(ctx, tx, owner, projectID, id)
		if err != nil {
			return err
		}
		if slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
			return nil
		}
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if work.Intent.Authorization.AccountID != proof.AccountID || work.Intent.Authorization.Role != proof.Role {
			return fault.New(403, "export_authority_changed", "导出任务原账号或权限已变化")
		}
		work.Intent.Authorization = proof
		raw, err := json.Marshal(work.Intent)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_dispatches SET assertion=?,plan=?,checked_at=? WHERE owner_user_id=? AND task_id=?", nativeVideoPrefix+token, string(raw), now(), owner, id)
		return err
	})
}
func (s *Store) VideoInputs(ctx context.Context, work VideoWork) ([]video.Input, error) {
	ids := []string{}
	for _, file := range work.Intent.Originals {
		ids = append(ids, file.ID)
	}
	files, err := s.files.StoryFiles(ctx, work.Task.Owner, work.Task.Project, ids)
	if err != nil {
		return nil, err
	}
	index := map[string]assets.Asset{}
	for _, file := range files {
		index[file.ID] = file
	}
	out := []video.Input{}
	for _, expected := range work.Intent.Originals {
		file, exists := index[expected.ID]
		if !exists || file.Revision != expected.Revision || file.ByteSize != expected.Bytes {
			return nil, fault.New(409, "render_source_changed", "冻结视频原件已变化")
		}
		out = append(out, video.Input{ID: file.ID, Bytes: file.ByteSize, Open: func(ctx context.Context) (*os.File, error) {
			return s.snapshotOriginal(ctx, work.Task.Owner, work.Task.Project, file)
		}})
	}
	return out, nil
}
func (s *Store) VideoProgress(ctx context.Context, owner, id, phase string, progress int, rendered int64) error {
	if progress < 0 || progress > 100 || rendered < 0 {
		return fault.New(422, "invalid_export_progress", "视频进度无效")
	}
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		task := work.Task
		if task.Status != "running" || task.Cancel {
			return fault.New(409, "export_cancel_requested", "视频任务已请求取消")
		}
		if task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		rendered = min(rendered, task.Total)
		if task.Phase == phase && task.Progress == progress && task.Rendered == rendered {
			return nil
		}
		var detail map[string]json.RawMessage
		json.Unmarshal(task.Detail, &detail)
		detail["phase"], _ = json.Marshal(phase)
		detail["renderedMs"], _ = json.Marshal(rendered)
		raw, _ := json.Marshal(detail)
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET progress=?,result_detail=?,updated_at=?,revision=revision+1,error=NULL WHERE owner_user_id=? AND id=?", progress, string(raw), now(), owner, id)
		return err
	})
}
func (s *Store) NoteVideo(ctx context.Context, owner, id, message string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET error=?,updated_at=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND status IN ('queued','running') AND revision<? AND (error IS NULL OR error<>?)", message, now(), owner, id, int64(math.MaxInt64), message)
	return err
}
func (s *Store) BeginVideoRegistration(ctx context.Context, owner, id string, media video.SealedMedia) (bool, error) {
	started := false
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if work.Task.Status != "running" || work.Task.Cancel {
			return nil
		}
		if work.Task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		if media.Filename != work.Intent.Filename || media.MIME != "video/mp4" || media.Bytes < 1 || !validSnapshotSHA(media.SHA) {
			return fault.New(422, "invalid_export_output", "成片结果无效")
		}
		if work.Media != nil {
			a, _ := json.Marshal(work.Media)
			b, _ := json.Marshal(media)
			if !bytes.Equal(a, b) {
				return fault.New(409, "export_output_changed", "视频成片结果已变化")
			}
			started = true
			return nil
		}
		raw, err := json.Marshal(media)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_video_dispatches SET media=? WHERE owner_user_id=? AND task_id=?", string(raw), owner, id); err != nil {
			return err
		}
		var detail map[string]json.RawMessage
		json.Unmarshal(work.Task.Detail, &detail)
		detail["phase"] = json.RawMessage(`"registering"`)
		result, _ := json.Marshal(detail)
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET result_detail=?,progress=95,revision=revision+1,updated_at=?,error=NULL WHERE owner_user_id=? AND id=?", string(result), now(), owner, id)
		started = err == nil
		return err
	})
	return started, err
}
func (s *Store) FinishVideo(ctx context.Context, owner, id, status string, message *string) error {
	if !slices.Contains([]string{"failed", "cancelled"}, status) {
		return fault.New(422, "invalid_export_result", "视频终态无效")
	}
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		task := work.Task
		if slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
			return nil
		}
		if task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		var detail map[string]json.RawMessage
		json.Unmarshal(task.Detail, &detail)
		detail["phase"], _ = json.Marshal(status)
		raw, _ := json.Marshal(detail)
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET status=?,result_detail=?,error=?,revision=revision+1,updated_at=?,finished_at=? WHERE owner_user_id=? AND id=?", status, string(raw), message, now(), now(), owner, id)
		return err
	})
}
func (s *Store) ForgetVideo(ctx context.Context, owner, id string) error {
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if !slices.Contains([]string{"completed", "failed", "cancelled"}, work.Task.Status) {
			return fault.New(409, "export_pending", "视频任务尚未结束")
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM galgame_video_dispatches WHERE owner_user_id=? AND task_id=? AND substr(assertion,1,?)=?", owner, id, len(nativeVideoPrefix), nativeVideoPrefix)
		return err
	})
}
