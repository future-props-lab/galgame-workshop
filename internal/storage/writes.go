package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
)

func (s *Store) prepareStory(ctx context.Context, owner string, change assets.ReferenceChange) (retention.Prepared, error) {
	if change.RequestID == "" {
		return s.References.PrepareNew(ctx, owner, change)
	}
	p, err := s.References.PrepareAttempt(ctx, owner, change)
	s.References.AbortOnError(err, p)
	return p, err
}

func storyDeliveryPending() error {
	return fault.New(503, "retention_unconfirmed", "故事已保存，素材引用回执仍待核对")
}

func (s *Store) deliver(ctx context.Context, p retention.Prepared) error {
	if err := s.References.Deliver(ctx, p.Owner, p.RequestID); err != nil {
		return storyDeliveryPending()
	}
	return nil
}

func prepareError(err error, expected int64) error {
	var public *fault.Error
	if !errors.As(err, &public) {
		return err
	}
	switch public.Code {
	case "story_visual_asset_scope":
		return fault.New(422, "invalid_story_document", "不能引用视觉工坊的私有素材")
	case "story_galgame_asset_scope":
		return fault.New(422, "invalid_story_document", "不能引用其他 Galgame 工程的私有素材")
	}
	if public.Status == 404 {
		return fault.New(422, "invalid_story_document", "故事素材引用的文件不存在")
	}
	if public.Status == 409 && expected >= 0 {
		return fault.New(503, "retention_unconfirmed", "素材引用状态未核验")
	}
	return err
}

func (s *Store) prepareEdit(ctx context.Context, edit storyEdit, candidate document.Document, ids []string) (retention.Prepared, error) {
	owner, id, expected := edit.owner, edit.current.ProjectID, edit.current.Revision
	scope := edit.scope

	retained, err := s.retained(ctx, id, ids)
	if err != nil {
		return retention.Prepared{}, err
	}
	if edit.snapshotReason != "" {
		retained = append(retained, fileIDs(edit.doc)...)
		slices.Sort(retained)
		retained = slices.Compact(retained)
	}
	// Recheck after waiting for the store and before reserving any work.
	if err := edit.authorize(ctx); err != nil {
		return retention.Prepared{}, err
	}
	var request string
	if scope != nil {
		if err := operations.Reserve(ctx, s.db, *scope); err != nil {
			return retention.Prepared{}, err
		}
		request = uuid.NewSHA1(uuid.NameSpaceURL, []byte("galgame-operations\x00"+owner+"\x00"+id+"\x00"+scope.Request)).String()
	}
	p, err := s.prepareStory(ctx, owner, assets.ReferenceChange{RequestID: request, Kind: "story", ResourceID: id, Expected: expected, Assets: retained, MetadataAssets: &ids})
	if err != nil {
		return retention.Prepared{}, prepareError(err, expected)
	}
	receipt, err := s.files.PreparedReference(ctx, owner, "galgame", p.Change)
	if err == nil && (receipt == nil || receipt.IntentID != p.IntentID || receipt.Metadata == nil) {
		err = fault.New(503, "retention_unconfirmed", "剧情素材描述回执尚未确认")
	}
	if err == nil {
		err = validateMedia(candidate, *receipt.Metadata)
	}
	if err != nil {
		s.References.AbortOnError(err, p)
		return retention.Prepared{}, err
	}
	return p, nil
}

func (s *Store) save(ctx context.Context, edit storyEdit, candidate document.Document) (Story, error) {
	owner, id, expected := edit.owner, edit.current.ProjectID, edit.current.Revision
	scope := edit.scope
	ids := fileIDs(candidate)
	p, err := s.prepareEdit(ctx, edit, candidate, ids)
	if err != nil {
		return Story{}, err
	}
	raw, err := candidate.JSON()
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, err
	}
	var out Story
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if scope != nil {
			if saved, found, err := s.replayStory(ctx, tx, *scope, expected, edit.authorize); found || err != nil {
				out = saved
				return err
			}
		}
		parent, err := project(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		fresh, _, err := loadProjectStory(ctx, tx, parent)
		if err != nil {
			return err
		}
		if fresh.Revision != expected {
			return fault.Revision(expected, fresh.Revision, fresh)
		}
		stamp := now()
		if err := operations.RequireProjectUpdate(tx.ExecContext(ctx, "UPDATE galgame_story_documents SET document=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=?", string(raw), stamp, id, expected)); err != nil {
			return err
		}
		if parent.Status == "completed" {
			if err := operations.RequireProjectUpdate(tx.ExecContext(ctx, "UPDATE galgame_workshop_projects SET status='draft',revision=revision+1,updated_at=? WHERE owner_user_id=? AND id=? AND status='completed' AND revision=?", stamp, owner, id, parent.Revision)); err != nil {
				return err
			}
		}
		if edit.snapshotReason != "" {
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO galgame_story_snapshots(id,project_id,story_revision,reason,document,created_at) VALUES(?,?,?,?,?,?)", uuid.NewString(), id, expected, edit.snapshotReason, string(edit.current.Document), stamp)); err != nil {
				return err
			}
		}
		if err := syncFiles(ctx, tx, id, ids); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, expected+1, false); err != nil {
			return err
		}
		out = Story{ProjectID: id, Document: raw, Revision: expected + 1, UpdatedAt: timestamp(stamp)}
		if scope != nil {
			if err := operations.Record(ctx, tx, *scope, out); err != nil {
				return err
			}
		}
		return edit.authorize(ctx)
	})
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, err
	}
	return out, s.deliver(ctx, p)
}
