package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
)

type AssetUseError struct {
	Message    string
	References []document.Object
}

func (e *AssetUseError) Error() string { return e.Message }
func (e *AssetUseError) Unwrap() error { return fault.New(409, "asset_in_use", e.Message) }

func (s *Store) settleFileChanges(ctx context.Context, owner, projectID, assetID string) error {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return err
	}
	where := ""
	args := []any{owner, projectID}
	if assetID != "" {
		if !originalID.MatchString(assetID) {
			return fault.New(404, "not_found", "工程素材不存在")
		}
		where = " AND json_extract(\"change\",'$.resource_id')=?"
		args = append(args, assetID)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT request_id FROM galgame_story_reference_mutations WHERE owner_user_id=? AND state='commit' AND json_extract(\"change\",'$.resource_kind') IN ('file-name','file-removal') AND json_extract(\"change\",'$.galgame_file_mutation.project_id')=?"+where+" ORDER BY created_at", args...)
	if err != nil {
		return err
	}
	keys := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := s.References.Deliver(ctx, owner, key); err != nil {
			return fault.New(503, "asset_update_unconfirmed", "素材更新正在确认")
		}
	}
	return nil
}
func (s *Store) currentAsset(ctx context.Context, owner, projectID, id string, expected int64) (assets.Asset, CatalogAsset, error) {
	var a assets.Asset
	var view CatalogAsset
	if err := s.settleFileChanges(ctx, owner, projectID, id); err != nil {
		return a, view, err
	}
	pending, err := s.unsettledOriginals(ctx, owner, projectID)
	if err != nil {
		return a, view, err
	}
	if pending[id] {
		return a, view, fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
	}
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return a, view, err
	}
	if !originalID.MatchString(id) {
		return a, view, fault.New(404, "not_found", "工程素材不存在")
	}
	files, err := s.files.StoryCatalog(ctx, owner, projectID, "")
	if err != nil {
		return a, view, err
	}
	found := false
	for _, row := range files {
		if row.ID == id {
			a = row
			found = true
			break
		}
	}
	if !found {
		return a, view, fault.New(404, "not_found", "工程素材不存在")
	}
	metadata, err := s.catalogMetadata(ctx, projectID)
	if err != nil {
		return a, view, err
	}
	m, has := metadata[id]
	view = overlayCatalog(a, m, has)
	if expected >= 0 && a.Revision != expected {
		return a, view, fault.Revision(expected, a.Revision, view)
	}
	return a, view, nil
}
func (s *Store) checkAssetPath(ctx context.Context, q query, owner, projectID, id, path string) error {
	var collision int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM galgame_asset_metadata WHERE project_id=? AND asset_id<>? AND virtual_path=?", projectID, id, path).Scan(&collision); err != nil {
		return err
	}
	if collision > 0 {
		return fault.New(409, "virtual_path_conflict", "虚拟路径已被其他文件使用")
	}
	rows, err := q.QueryContext(ctx, "SELECT planned FROM galgame_upload_intakes WHERE owner_user_id=? AND project_id=? AND state IN ('reserved','pending')", owner, projectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		plans, err := decodePlans(raw)
		if err != nil {
			return err
		}
		for _, plan := range plans {
			if plan.Path == path {
				return fault.New(409, "virtual_path_conflict", "虚拟路径已被其他文件使用")
			}
		}
	}
	return rows.Err()
}
func (s *Store) fileError(ctx context.Context, owner, projectID, id string, expected int64, err error) error {
	var problem *fault.Error
	if !errors.As(err, &problem) {
		return err
	}
	if problem.Code == "resource_revision_conflict" {
		_, _, current := s.currentAsset(ctx, owner, projectID, id, expected)
		if current != nil {
			return current
		}
	}
	if problem.Code == "asset_in_use" {
		_, doc, loadErr := load(ctx, s.db, owner, projectID)
		if loadErr != nil {
			return loadErr
		}
		refs := doc.AssetReferences()[id]
		if refs == nil {
			refs = []document.Object{}
		}
		message := "工程素材仍被应用或历史引用"
		if len(refs) > 0 {
			message = "工程素材仍被故事引用"
		}
		return &AssetUseError{message, refs}
	}
	return err
}

func (s *Store) PatchAsset(ctx context.Context, owner, projectID, id string, body assetmeta.Edit) (CatalogAsset, error) {
	var out CatalogAsset
	if body.Expected < 0 || body.Expected == math.MaxInt64 {
		return out, fault.New(422, "validation_error", "素材版本无效")
	}
	if err := s.resumeProjectUploads(ctx, owner, projectID); err != nil {
		return out, err
	}
	if err := s.settleFileChanges(ctx, owner, projectID, id); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, current, err := s.currentAsset(ctx, owner, projectID, id, body.Expected)
	if err != nil {
		return out, err
	}
	existing := assetmeta.Existing{Filename: a.OriginalFilename, Name: a.DisplayName, Kind: a.Kind, Category: &current.Category, Path: &current.Path}
	name, category, path, err := body.Values(existing)
	if err != nil {
		return out, err
	}
	if err := s.checkAssetPath(ctx, s.db, owner, projectID, id, path); err != nil {
		return out, err
	}
	var newName *string
	if body.Name != nil {
		newName = &name
	}
	prepared, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "file-name", ResourceID: id, Expected: body.Expected, Assets: []string{}, FileMutation: &assets.GalgameFileMutation{ProjectID: projectID, DisplayName: newName}})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return out, s.fileError(ctx, owner, projectID, id, body.Expected, err)
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		if err := s.checkAssetPath(ctx, tx, owner, projectID, id, path); err != nil {
			return err
		}
		var originalProject string
		err := tx.QueryRowContext(ctx, "SELECT project_id FROM galgame_asset_metadata WHERE asset_id=?", id).Scan(&originalProject)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && originalProject != projectID {
			return fault.New(409, "asset_metadata_scope", "素材元数据不属于当前项目")
		}
		policy := "auto"
		if err == nil {
			policy = current.Policy
		}
		if body.Policy != nil {
			policy = *body.Policy
		}
		status := "ready"
		if a.Kind == "audio" {
			status = "pending"
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,?,?,?,?,0,'[]',?) ON CONFLICT(asset_id) DO UPDATE SET category=excluded.category,virtual_path=excluded.virtual_path,packaging_policy=excluded.packaging_policy,updated_at=excluded.updated_at", id, projectID, category, path, policy, status, now())
		if err != nil {
			return err
		}
		return s.References.Record(ctx, tx, prepared, body.Expected+1, false)
	})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return out, err
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return out, fault.New(503, "asset_update_unconfirmed", "素材更新正在确认")
	}
	_, out, err = s.currentAsset(ctx, owner, projectID, id, -1)
	return out, err
}

func (s *Store) DeleteAsset(ctx context.Context, owner, projectID, id string, expected int64) error {
	if expected < 0 || expected == math.MaxInt64 {
		return fault.New(422, "validation_error", "素材版本无效")
	}
	if err := s.resumeProjectUploads(ctx, owner, projectID); err != nil {
		return err
	}
	if err := s.settleFileChanges(ctx, owner, projectID, id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.currentAsset(ctx, owner, projectID, id, expected); err != nil {
		return err
	}
	prepared, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "file-removal", ResourceID: id, Expected: expected, Assets: []string{}, FileMutation: &assets.GalgameFileMutation{ProjectID: projectID}})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return s.fileError(ctx, owner, projectID, id, expected, err)
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		var originalProject string
		err := tx.QueryRowContext(ctx, "SELECT project_id FROM galgame_asset_metadata WHERE asset_id=?", id).Scan(&originalProject)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && originalProject != projectID {
			return fault.New(409, "asset_metadata_scope", "素材元数据不属于当前项目")
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM galgame_asset_metadata WHERE asset_id=? AND project_id=?", id, projectID); err != nil {
			return err
		}
		return s.References.Record(ctx, tx, prepared, expected+1, true)
	})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return err
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return fault.New(503, "asset_update_unconfirmed", "素材更新正在确认")
	}
	return nil
}
