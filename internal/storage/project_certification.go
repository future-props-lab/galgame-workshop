package storage

import (
	"context"
	"database/sql"
	"time"

	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

// CertifyProject changes only project metadata. The audit event and its
// idempotency key commit in the same transaction as the project revision.
func (s *Store) CertifyProject(ctx context.Context, command pc.Command) (pc.Result, error) {
	if err := command.Validate(); err != nil {
		return pc.Result{}, err
	}
	if command.Kind != "galgame" {
		return pc.Result{}, fault.New(404, "not_found", "项目不存在")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var result pc.Result
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := command.Refresh(ctx); err != nil {
			return err
		}
		current, err := project(ctx, tx, command.OwnerID, command.ProjectID)
		if err != nil {
			return err
		}
		previous, found, err := pc.Existing(ctx, tx, command)
		if err != nil {
			return err
		}
		if found {
			if previous.Revision != current.Revision || previous.IsOfficial != current.IsOfficial {
				return fault.Revision(command.ExpectedRevision, current.Revision, current)
			}
			result = previous
			return nil
		}
		if current.Revision != command.ExpectedRevision {
			return fault.Revision(command.ExpectedRevision, current.Revision, current)
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		updated, err := tx.ExecContext(ctx, `
            UPDATE galgame_workshop_projects
            SET is_official=?, revision=revision+1, updated_at=?
            WHERE owner_user_id=? AND id=? AND revision=?`,
			command.IsOfficial, at.Format("2006-01-02 15:04:05.000000"), command.OwnerID, current.ID, current.Revision)
		if err != nil {
			return err
		}
		count, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return fault.New(409, "revision_conflict", "项目已变化，请刷新后重试")
		}
		if err := command.Refresh(ctx); err != nil {
			return err
		}
		result = pc.Result{ID: current.ID, IsOfficial: command.IsOfficial, Revision: current.Revision + 1}
		return pc.Record(ctx, tx, command, current.IsOfficial, result, at)
	})
	if err != nil {
		return pc.Result{}, err
	}
	return result, nil
}
