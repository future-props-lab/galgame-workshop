package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/video"
	"github.com/google/uuid"
)

func (s *Store) ReserveVideoOutput(ctx context.Context, work VideoWork, authorize func(context.Context) error) (PendingUpload, error) {
	if work.Media == nil {
		return PendingUpload{}, fault.New(503, "export_output_pending", "视频成片尚待确认")
	}
	if work.Upload != nil {
		pending, err := loadUpload(ctx, s.db, work.Task.Owner, *work.Upload)
		if err != nil {
			return PendingUpload{}, err
		}
		if pending.Project != work.Task.Project || pending.Mode != "export" || len(pending.Members) != 1 || pending.Members[0].Bytes != work.Media.Bytes || pending.Members[0].SHA != work.Media.SHA || pending.Members[0].MIME != work.Media.MIME {
			return PendingUpload{}, fault.New(409, "export_intake_changed", "成片登记状态已变化")
		}
		if pending.State != "rejected" {
			return pending, nil
		}
	}
	member := assets.UploadMember{Filename: work.Media.Filename, MIME: work.Media.MIME, Bytes: work.Media.Bytes, SHA: work.Media.SHA}
	return s.reserveUpload(ctx, work.Task.Owner, work.Task.Project, "video", "export", []assets.UploadMember{member}, authorize, func(tx *sql.Tx, pending PendingUpload) error {
		current, err := readVideoWork(ctx, tx, work.Task.Owner, work.Task.ID)
		if err != nil {
			return err
		}
		if current.Task.Status != "running" || current.Media == nil || current.Media.SHA != work.Media.SHA || current.Media.Bytes != work.Media.Bytes || current.Upload != nil && work.Upload == nil || current.Upload != nil && work.Upload != nil && *current.Upload != *work.Upload {
			return fault.New(409, "export_intake_changed", "成片登记状态已变化")
		}
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_dispatches SET upload_id=? WHERE owner_user_id=? AND task_id=?", pending.ID, work.Task.Owner, work.Task.ID)
		return err
	})
}
func (s *Store) VideoUploadReceipt(ctx context.Context, work VideoWork, pending PendingUpload) ([]assets.GalgameFile, error) {
	if pending.Owner != work.Task.Owner || pending.Project != work.Task.Project || pending.Mode != "export" {
		return nil, fault.New(409, "export_intake_changed", "成片登记范围已变化")
	}
	return s.files.FindGalgameUpload(ctx, pending.Owner, pending.Project, pending.ID, pending.Fingerprint)
}
func (s *Store) CompleteVideo(ctx context.Context, owner, id, assetID string, media video.SealedMedia) error {
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		work, err := readVideoWork(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		task := work.Task
		if task.Status == "completed" {
			if task.Output == nil || *task.Output != assetID {
				return fault.New(409, "export_output_changed", "视频成片结果已变化")
			}
			return nil
		}
		if task.Status != "running" || work.Media == nil || work.Upload == nil || work.Media.SHA != media.SHA || work.Media.Bytes != media.Bytes || work.Media.Filename != media.Filename {
			return fault.New(409, "export_output_changed", "视频成片结果已变化")
		}
		if task.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "任务版本超出存储范围")
		}
		pending, err := loadUpload(ctx, tx, owner, *work.Upload)
		if err != nil {
			return err
		}
		if pending.State != "settled" || pending.Project != task.Project || pending.Mode != "export" {
			return fault.New(503, "export_output_pending", "视频成片登记尚待确认")
		}
		var sha, projectID string
		if err := tx.QueryRowContext(ctx, "SELECT project_id,checksum_sha256 FROM galgame_asset_metadata WHERE asset_id=?", assetID).Scan(&projectID, &sha); err != nil {
			return err
		}
		if projectID != task.Project || sha != media.SHA {
			return fault.New(409, "export_asset_receipt_changed", "成片素材回执无效")
		}
		// Bind the asset to the exact immutable upload acknowledgement as well
		// as the app metadata; another same-content file is not its receipt.
		var receipt string
		if err := tx.QueryRowContext(ctx, "SELECT receipt FROM galgame_upload_intakes WHERE owner_user_id=? AND id=?", owner, *work.Upload).Scan(&receipt); err != nil {
			return err
		}
		var acknowledgement struct {
			Items []assets.GalgameFile `json:"items"`
		}
		if json.Unmarshal([]byte(receipt), &acknowledgement) != nil || checkReceipt(pending, acknowledgement.Items) != nil || len(acknowledgement.Items) != 1 || acknowledgement.Items[0].ID != assetID {
			return fault.New(409, "export_asset_receipt_changed", "成片素材回执无效")
		}
		stamp := now()
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET width=?,height=?,duration_ms=?,packaging_policy='include',updated_at=? WHERE project_id=? AND asset_id=?", media.Width, media.Height, media.Duration, stamp, task.Project, assetID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO galgame_project_asset_references(id,project_id,asset_id,created_at) VALUES(?,?,?,?)", uuid.NewString(), task.Project, assetID, stamp); err != nil {
			return err
		}
		var detail map[string]json.RawMessage
		json.Unmarshal(task.Detail, &detail)
		detail["phase"] = json.RawMessage(`"completed"`)
		detail["outputFilename"], _ = json.Marshal(media.Filename)
		detail["renderedMs"], _ = json.Marshal(task.Total)
		raw, _ := json.Marshal(detail)
		_, err = tx.ExecContext(ctx, "UPDATE galgame_video_export_tasks SET status='completed',output_asset_id=?,result_detail=?,progress=100,error=NULL,revision=revision+1,updated_at=?,finished_at=? WHERE owner_user_id=? AND id=?", assetID, string(raw), stamp, stamp, owner, id)
		return err
	})
}
