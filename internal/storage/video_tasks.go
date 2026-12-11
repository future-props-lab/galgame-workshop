package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/video"
	"github.com/google/uuid"
)

const nativeVideoPrefix = "go-video-v1:"

type VideoCreate struct {
	video.Options
	Request     string `json:"requestId"`
	Fingerprint string `json:"previewFingerprint"`
}
type VideoTask struct {
	ID              string          `json:"id"`
	Project         string          `json:"projectId"`
	Request         string          `json:"requestId"`
	StoryRevision   int64           `json:"storyRevision"`
	Status          string          `json:"status"`
	Phase           string          `json:"phase"`
	Progress        int             `json:"progress"`
	Rendered        int64           `json:"renderedMs"`
	Total           int64           `json:"totalMs"`
	Preset          string          `json:"preset"`
	Ending          string          `json:"endingLabel"`
	Output          *string         `json:"outputAssetId"`
	Filename        *string         `json:"outputFilename"`
	Cancel          bool            `json:"cancelRequested"`
	Error           *string         `json:"error"`
	Revision        int64           `json:"revision"`
	Created         string          `json:"createdAt"`
	Updated         string          `json:"updatedAt"`
	Started         *string         `json:"startedAt"`
	Finished        *string         `json:"finishedAt"`
	Owner, Snapshot string          `json:"-"`
	Payload, Detail json.RawMessage `json:"-"`
}
type NativeVideoIntent struct {
	Schema        int                      `json:"schema_version"`
	Authorization apphost.JobAuthorization `json:"authorization"`
	Plan          video.RenderRequest      `json:"plan"`
	Originals     []video.File             `json:"originals"`
	Filename      string                   `json:"filename"`
}

const videoTaskColumns = "id,owner_user_id,project_id,snapshot_id,request_id,story_revision,request_payload,status,progress,result_detail,output_asset_id,cancel_requested,error,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT),CAST(started_at AS TEXT),CAST(finished_at AS TEXT)"

func scanVideoTask(row interface{ Scan(...any) error }) (VideoTask, error) {
	var task VideoTask
	var payload, detail string
	var output, errorText, started, finished sql.NullString
	err := row.Scan(&task.ID, &task.Owner, &task.Project, &task.Snapshot, &task.Request, &task.StoryRevision, &payload, &task.Status, &task.Progress, &detail, &output, &task.Cancel, &errorText, &task.Revision, &task.Created, &task.Updated, &started, &finished)
	if err == sql.ErrNoRows {
		return task, fault.New(404, "not_found", "视频导出任务不存在")
	}
	if err != nil {
		return task, err
	}
	if !json.Valid([]byte(payload)) || !json.Valid([]byte(detail)) {
		return task, fault.New(422, "invalid_export_history", "视频导出历史不可读，原记录未修改")
	}
	task.Payload, task.Detail = json.RawMessage(payload), json.RawMessage(detail)
	var request struct {
		Preset string `json:"preset"`
	}
	request.Preset = "1080p30"
	var result struct {
		Phase    string  `json:"phase"`
		Rendered int64   `json:"renderedMs"`
		Total    int64   `json:"totalMs"`
		Ending   string  `json:"endingLabel"`
		Filename *string `json:"outputFilename"`
	}
	if json.Unmarshal(task.Payload, &request) != nil || json.Unmarshal(task.Detail, &result) != nil || !slices.Contains([]string{"queued", "running", "completed", "failed", "cancelled"}, task.Status) || video.Presets[request.Preset] == [3]int{} || task.Progress < 0 || task.Progress > 100 || task.Revision < 0 {
		return task, fault.New(422, "invalid_export_history", "视频导出历史不可读，原记录未修改")
	}
	task.Preset, task.Phase, task.Rendered, task.Total, task.Ending, task.Filename = request.Preset, result.Phase, max(0, result.Rendered), max(0, result.Total), result.Ending, result.Filename
	if !slices.Contains([]string{"queued", "preparing", "analyzing", "rendering", "encoding", "verifying", "registering", "completed", "failed", "cancelled"}, task.Phase) {
		task.Phase = task.Status
		if task.Status == "running" {
			task.Phase = "rendering"
		}
	}
	if output.Valid {
		task.Output = &output.String
	}
	if errorText.Valid {
		task.Error = &errorText.String
	}
	task.Created, task.Updated = timestamp(task.Created), timestamp(task.Updated)
	if started.Valid {
		v := timestamp(started.String)
		task.Started = &v
	}
	if finished.Valid {
		v := timestamp(finished.String)
		task.Finished = &v
	}
	return task, nil
}
func readVideoTask(ctx context.Context, q query, owner, project, id string) (VideoTask, error) {
	return scanVideoTask(q.QueryRowContext(ctx, "SELECT "+videoTaskColumns+" FROM galgame_video_export_tasks WHERE owner_user_id=? AND project_id=? AND id=?", owner, project, id))
}
func (s *Store) VideoTask(ctx context.Context, owner, projectID, id string) (VideoTask, error) {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return VideoTask{}, err
	}
	return readVideoTask(ctx, s.db, owner, projectID, id)
}
func (s *Store) VideoTasks(ctx context.Context, owner, projectID string) ([]VideoTask, error) {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+videoTaskColumns+" FROM galgame_video_export_tasks WHERE owner_user_id=? AND project_id=? ORDER BY created_at DESC LIMIT 50", owner, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoTask{}
	for rows.Next() {
		task, err := scanVideoTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}
func videoPayload(body VideoCreate) (json.RawMessage, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil {
		return nil, fault.New(422, "validation_error", "视频导出请求无效")
	}
	if len(body.Fragments) == 0 {
		value["fragmentIds"] = json.RawMessage("[]")
	}
	if len(body.Selections) == 0 {
		value["branchSelections"] = json.RawMessage("[]")
	}
	return jsonio.PythonJSONCompact(value)
}
func priorVideo(ctx context.Context, q query, owner, projectID, request string, payload json.RawMessage) (VideoTask, bool, error) {
	task, err := scanVideoTask(q.QueryRowContext(ctx, "SELECT "+videoTaskColumns+" FROM galgame_video_export_tasks WHERE owner_user_id=? AND project_id=? AND request_id=?", owner, projectID, request))
	if err != nil {
		var public *fault.Error
		if errors.As(err, &public) && public.Code == "not_found" {
			return VideoTask{}, false, nil
		}
		return task, false, err
	}
	var stored, incoming map[string]json.RawMessage
	if json.Unmarshal(task.Payload, &stored) != nil || json.Unmarshal(payload, &incoming) != nil {
		return task, true, fault.New(422, "invalid_export_history", "导出请求回执不可读")
	}
	for key, value := range incoming {
		want, e := jsonio.PythonJSONCompact(value)
		if e != nil {
			return task, true, e
		}
		got, e := jsonio.PythonJSONCompact(stored[key])
		if e != nil || string(want) != string(got) {
			return task, true, fault.New(409, "idempotency_conflict", "同一 requestId 已用于不同导出请求")
		}
	}
	return task, true, nil
}

var exportSafeName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func videoSafeName(value string) string {
	value = strings.Trim(exportSafeName.ReplaceAllString(value, "-"), " .-")
	if value == "" {
		value = "galgame-export"
	}
	runes := []rune(value)
	if len(runes) > 96 {
		runes = runes[:96]
	}
	return string(runes)
}
func (s *Store) PriorVideo(ctx context.Context, owner, projectID string, body VideoCreate) (VideoTask, bool, error) {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return VideoTask{}, false, err
	}
	raw, err := videoPayload(body)
	if err != nil {
		return VideoTask{}, false, err
	}
	return priorVideo(ctx, s.db, owner, projectID, body.Request, raw)
}

func (s *Store) EnqueueVideo(ctx context.Context, owner, projectID string, body VideoCreate, capture VideoCapture, preview video.Preview, proof apphost.JobAuthorization, token string, authorize func(context.Context) error) (VideoTask, error) {
	var out VideoTask
	if err := body.Options.Validate(); err != nil {
		return out, err
	}
	if body.Request == "" || len(body.Request) > 64 || !validSnapshotSHA(body.Fingerprint) || proof.OwnerID != owner || proof.AccountID == "" || proof.SessionID == "" || token == "" || authorize == nil {
		return out, fault.New(422, "validation_error", "导出请求或任务授权无效")
	}
	payload, err := videoPayload(body)
	if err != nil {
		return out, err
	}
	if prior, exists, err := priorVideo(ctx, s.db, owner, projectID, body.Request, payload); err != nil || exists {
		return prior, err
	}
	if body.Fingerprint != preview.Fingerprint {
		return out, fault.New(409, "preview_conflict", "导出预览已失效，请重新预览路线")
	}
	if !preview.Ready {
		return out, fault.New(422, "video_export_not_ready", "视频导出预览未通过")
	}
	if err := s.CheckVideoCapture(ctx, owner, projectID, capture); err != nil {
		return out, err
	}
	p, err := s.Project(ctx, owner, projectID)
	if err != nil {
		return out, err
	}
	if err := authorize(ctx); err != nil {
		return out, err
	}
	id, snapshotID := uuid.NewString(), uuid.NewString()
	stamp := now()
	filename := videoSafeName(p.Title) + "-" + videoSafeName(preview.Route.Ending) + "-" + time.Now().UTC().Format("20060102-150405") + "-" + id[:8] + ".mp4"
	intent := NativeVideoIntent{Schema: 1, Authorization: proof, Plan: capture.RenderRequest(body.Options, preview, 0, 0), Originals: capture.Files, Filename: filename}
	intentRaw, err := json.Marshal(intent)
	if err != nil {
		return out, err
	}
	if len(intentRaw) > 16<<20 {
		return out, fault.New(413, "export_request_too_large", "Story 超过视频导出大小限制")
	}
	var request map[string]json.RawMessage
	json.Unmarshal(payload, &request)
	request["compilerVersion"], _ = json.Marshal(video.CompilerVersion)
	requestRaw, _ := json.Marshal(request)
	detail, _ := json.Marshal(map[string]any{"phase": "queued", "renderedMs": 0, "totalMs": preview.Route.Duration, "endingLabel": preview.Route.Ending, "fragmentDurationsMs": preview.Route.Durations})
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if prior, exists, err := priorVideo(ctx, tx, owner, projectID, body.Request, payload); err != nil || exists {
			out = prior
			return err
		}
		current, _, err := load(ctx, tx, owner, projectID)
		if err != nil {
			return err
		}
		if current.Revision != capture.Story.Revision {
			return fault.New(409, "preview_conflict", "导出预览已失效，请重新预览路线")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_story_snapshots(id,project_id,story_revision,reason,document,created_at) VALUES(?,?,?,'video-export',?,?)", snapshotID, projectID, current.Revision, string(capture.Story.Document), stamp); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_video_export_tasks(id,owner_user_id,project_id,snapshot_id,request_id,story_revision,request_payload,status,progress,result_detail,cancel_requested,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'queued',0,?,0,0,?,?)", id, owner, projectID, snapshotID, body.Request, current.Revision, string(requestRaw), string(detail), stamp, stamp); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_video_dispatches(task_id,owner_user_id,assertion,plan,checked_at) VALUES(?,?,?,?,?)", id, owner, nativeVideoPrefix+token, string(intentRaw), stamp); err != nil {
			return err
		}
		out, err = readVideoTask(ctx, tx, owner, projectID, id)
		return err
	})
	return out, err
}

func (s *Store) CancelVideo(ctx context.Context, owner, projectID, id string) (VideoTask, error) {
	var out VideoTask
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		task, err := readVideoTask(ctx, tx, owner, projectID, id)
		if err != nil {
			return err
		}
		if slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
			out = task
			return nil
		}
		if task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		status := task.Status
		var finished any
		var detail map[string]json.RawMessage
		json.Unmarshal(task.Detail, &detail)
		if detail == nil {
			detail = map[string]json.RawMessage{}
		}
		progress := task.Progress
		if status == "queued" {
			status = "cancelled"
			finished = now()
			progress = 0
			detail["phase"] = json.RawMessage(`"cancelled"`)
		}
		raw, _ := json.Marshal(detail)
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET status=?,cancel_requested=1,progress=?,result_detail=?,revision=revision+1,updated_at=?,finished_at=COALESCE(?,finished_at) WHERE owner_user_id=? AND project_id=? AND id=?", status, progress, string(raw), now(), finished, owner, projectID, id); err != nil {
			return err
		}
		// Only our own queued, unissued dispatch may be discarded. Legacy
		// remote outcomes remain exact ledgers even after cancellation.
		if task.Status == "queued" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM galgame_video_dispatches WHERE owner_user_id=? AND task_id=? AND substr(assertion,1,?)=?", owner, id, len(nativeVideoPrefix), nativeVideoPrefix); err != nil {
				return err
			}
		}
		out, err = readVideoTask(ctx, tx, owner, projectID, id)
		return err
	})
	return out, err
}
