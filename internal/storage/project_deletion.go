package storage

import (
	"context"
	"database/sql"
	"math"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

var projectTasks = []string{"galgame_annotation_import_tasks", "galgame_asset_transcription_tasks", "galgame_video_editor_handoffs", "galgame_video_export_tasks"}

func requireProjectIdle(ctx context.Context, q query, id string) error {
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM galgame_upload_intakes u JOIN galgame_workshop_projects p ON p.id=u.project_id WHERE p.id=? AND u.owner_user_id<>p.owner_user_id", id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fault.New(409, "project_upload_scope_conflict", "项目上传账本存在冲突归属")
	}
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM galgame_upload_intakes WHERE project_id=? AND state IN ('reserved','pending')", id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fault.New(409, "project_upload_pending", "项目素材尚未确认")
	}
	for _, table := range projectTasks {
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" t JOIN galgame_workshop_projects p ON p.id=t.project_id WHERE p.id=? AND t.owner_user_id<>p.owner_user_id", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fault.New(409, "project_task_scope_conflict", "项目任务存在冲突归属")
		}
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE project_id=? AND status IN ('queued','running')", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fault.New(409, "project_tasks_pending", "项目仍有运行中的任务")
		}
	}
	// Dispatch rows are exact-result ledgers. Until their owning task protocol has
	// released them, deletion must not cascade away an unknown remote outcome.
	for _, pair := range [][2]string{{"galgame_video_dispatches", "galgame_video_export_tasks"}, {"galgame_handoff_dispatches", "galgame_video_editor_handoffs"}, {"galgame_asr_dispatches", "galgame_asset_transcription_tasks"}} {
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+pair[0]+" d JOIN "+pair[1]+" t ON t.id=d.task_id WHERE t.project_id=?", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fault.New(409, "project_export_receipt_pending", "项目任务回执尚未清理")
		}
	}
	return nil
}

func (s *Store) settleProjectStory(ctx context.Context, owner, id string) error {
	rows, err := s.db.QueryContext(ctx, "SELECT request_id FROM galgame_story_reference_mutations WHERE owner_user_id=? AND state='commit' AND json_extract(\"change\",'$.resource_kind')='story' AND json_extract(\"change\",'$.resource_id')=? ORDER BY created_at", owner, id)
	if err != nil {
		return err
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := s.References.Deliver(ctx, owner, key); err != nil {
			return fault.New(503, "project_deletion_unconfirmed", "项目素材结果正在确认")
		}
	}
	return nil
}

func (s *Store) DeleteProject(ctx context.Context, owner, id string, expected int64, fresh func(context.Context) error) error {
	if fresh == nil {
		return fault.New(503, "project_authorization_unavailable", "项目删除授权不可用")
	}
	if expected < 0 {
		return fault.New(422, "validation_error", "需要有效的项目修订版本")
	}
	if err := fresh(ctx); err != nil {
		return err
	}
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fresh(ctx); err != nil {
		return err
	}
	current, err := project(ctx, s.db, owner, id)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return fault.Revision(expected, current.Revision, current)
	}
	if err := s.settleProjectStory(ctx, owner, id); err != nil {
		return err
	}
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return err
	}
	if err := requireProjectIdle(ctx, s.db, id); err != nil {
		return err
	}
	story, _, err := load(ctx, s.db, owner, id)
	if err != nil {
		return err
	}
	if story.Revision == math.MaxInt64 {
		return fault.New(422, "invalid_resource_revision", "故事版本超出存储范围")
	}
	if err := fresh(ctx); err != nil {
		return err
	}
	removing := true
	prepared, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "story", ResourceID: id, Expected: story.Revision, Assets: []string{}, ProjectRemoval: &removing})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := fresh(ctx); err != nil {
			return err
		}
		current, err := project(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if current.Revision != expected {
			return fault.Revision(expected, current.Revision, current)
		}
		if err := requireProjectIdle(ctx, tx, id); err != nil {
			return err
		}
		latest, _, err := load(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if latest.Revision != story.Revision {
			return fault.New(409, "story_revision_changed", "故事已更新，请重新核对项目删除")
		}
		for _, table := range projectTasks {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE project_id=?", id); err != nil {
				return err
			}
		}
		if err := operations.EraseResource(ctx, tx, owner, "galgame", id, ""); err != nil {
			return err
		}
		if err := operations.EraseResource(ctx, tx, owner, "galgame", creationResource(id), ""); err != nil {
			return err
		}
		if err := dispatch.EraseSessionTx(ctx, tx, owner, "dsh-galgame-workshop", ASRSession(id)); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM galgame_workshop_projects WHERE owner_user_id=? AND id=? AND revision=?", owner, id, expected)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fault.New(409, "revision_conflict", "项目已变化")
		}
		if err := s.References.Record(ctx, tx, prepared, story.Revision+1, true); err != nil {
			return err
		}
		return fresh(ctx)
	})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return err
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return fault.New(503, "project_deletion_unconfirmed", "项目删除结果正在确认")
	}
	return nil
}
