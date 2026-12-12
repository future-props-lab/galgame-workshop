package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
)

type MigrationStatus struct {
	Pending int `json:"pending"`
	Invalid int `json:"invalid"`
	Current int `json:"current"`
	Total   int `json:"total"`
}
type MigrationResult struct {
	Migrated  int `json:"migrated"`
	Conflicts int `json:"conflicts"`
	Invalid   int `json:"invalid"`
	Remaining int `json:"remaining"`
	Current   int `json:"current"`
	Total     int `json:"total"`
}
type storyMigration struct {
	Project  string
	Revision int64
	Document document.Document
	Prepared retention.Prepared
	Written  bool
}

func (s *Store) migrationInventory(ctx context.Context, owner string, limit int) (MigrationStatus, []storyMigration, error) {
	var status MigrationStatus
	pending := []storyMigration{}
	rows, err := s.db.QueryContext(ctx, "SELECT d.project_id,d.revision,d.document FROM galgame_story_documents d JOIN galgame_workshop_projects p ON p.id=d.project_id WHERE p.owner_user_id=? ORDER BY d.project_id", owner)
	if err != nil {
		return status, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return status, nil, err
		}
		var id, raw string
		var revision int64
		if err := rows.Scan(&id, &revision, &raw); err != nil {
			return status, nil, err
		}
		state, doc := document.InspectMigration(json.RawMessage(raw))
		status.Total++
		switch state {
		case "current":
			status.Current++
		case "invalid":
			status.Invalid++
		default:
			status.Pending++
			if len(pending) < limit {
				pending = append(pending, storyMigration{Project: id, Revision: revision, Document: doc})
			}
		}
	}
	return status, pending, rows.Err()
}
func (s *Store) MigrationStatus(ctx context.Context, owner string) (MigrationStatus, error) {
	status, _, err := s.migrationInventory(ctx, owner, 0)
	return status, err
}
func verifyMigrationProjection(ctx context.Context, q query, project string, doc document.Document) error {
	rows, err := q.QueryContext(ctx, "SELECT asset_id FROM galgame_project_asset_references WHERE project_id=? ORDER BY asset_id", project)
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !slices.Equal(ids, fileIDs(doc)) {
		return fault.New(503, "retention_unconfirmed", "故事素材引用尚未核验，无法升级历史格式")
	}
	return nil
}

// MigrateStories upgrades stored shape only. It leaves project status/version,
// official flags, maintenance snapshots, task history and asset identities intact.
func (s *Store) MigrateStories(ctx context.Context, owner string, limit int, authorize func(context.Context) error) (MigrationResult, error) {
	var result MigrationResult
	if limit < 1 || limit > 100 || authorize == nil {
		return result, fault.New(422, "validation_error", "格式升级批次数量必须为 1 至 100")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, pending, err := s.migrationInventory(ctx, owner, limit)
	if err != nil {
		return result, err
	}
	for _, candidate := range pending {
		if candidate.Revision < 0 || candidate.Revision == math.MaxInt64 {
			return result, fault.New(422, "invalid_resource_revision", "故事版本超出存储范围")
		}
		if err := verifyMigrationProjection(ctx, s.db, candidate.Project, candidate.Document); err != nil {
			return result, err
		}
	}
	prepared := 0
	for i := range pending {
		candidate := &pending[i]
		if err := s.settleProjectStory(ctx, owner, candidate.Project); err != nil {
			for _, prior := range pending[:prepared] {
				s.References.AbortOnError(err, prior.Prepared)
			}
			return result, err
		}
		retained, err := s.retained(ctx, candidate.Project, candidate.Document)
		if err != nil {
			for _, prior := range pending[:prepared] {
				s.References.AbortOnError(err, prior.Prepared)
			}
			return result, err
		}
		current := fileIDs(candidate.Document)
		candidate.Prepared, err = s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "story", ResourceID: candidate.Project, Expected: candidate.Revision, Assets: retained, MetadataAssets: &current})
		if err != nil {
			s.References.AbortOnError(err, candidate.Prepared)
			for _, prior := range pending[:prepared] {
				s.References.AbortOnError(err, prior.Prepared)
			}
			return result, prepareError(err, candidate.Revision)
		}
		prepared++
	}
	if err := authorize(ctx); err != nil {
		for _, candidate := range pending {
			s.References.AbortOnError(err, candidate.Prepared)
		}
		return result, err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		for i := range pending {
			candidate := &pending[i]
			if err := verifyMigrationProjection(ctx, tx, candidate.Project, candidate.Document); err != nil {
				return err
			}
			raw, err := candidate.Document.JSON()
			if err != nil {
				return err
			}
			written, err := tx.ExecContext(ctx, "UPDATE galgame_story_documents SET document=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=? AND project_id IN (SELECT id FROM galgame_workshop_projects WHERE owner_user_id=?)", string(raw), now(), candidate.Project, candidate.Revision, owner)
			if err != nil {
				return err
			}
			n, err := written.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				result.Conflicts++
				continue
			}
			if err := s.References.Record(ctx, tx, candidate.Prepared, candidate.Revision+1, false); err != nil {
				return err
			}
			candidate.Written = true
			result.Migrated++
		}
		return nil
	})
	if err != nil {
		for _, candidate := range pending {
			s.References.AbortOnError(err, candidate.Prepared)
		}
		return MigrationResult{}, err
	}
	for _, candidate := range pending {
		if candidate.Written {
			if err := s.deliver(ctx, candidate.Prepared); err != nil {
				return result, err
			}
		} else {
			s.References.AbortOnError(errors.New("story format CAS skipped"), candidate.Prepared)
		}
	}
	status, _, err := s.migrationInventory(ctx, owner, 0)
	if err != nil {
		return result, err
	}
	result.Invalid, result.Remaining, result.Current, result.Total = status.Invalid, status.Pending, status.Current, status.Total
	return result, nil
}
