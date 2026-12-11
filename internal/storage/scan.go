package storage

import (
	"context"
	"database/sql"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func (s *Store) ScanMetadata(ctx context.Context, owner, id string, tools mediatools.Tools, authorize func(context.Context) error) ([]CatalogAsset, error) {
	if authorize == nil {
		return nil, fault.New(403, "forbidden", "素材扫描需要当前授权")
	}
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return nil, err
	}
	rows, err := s.files.InspectGalgameOriginals(ctx, owner, id, tools)
	if err != nil {
		return nil, err
	}
	if err := authorize(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return nil, err
	}
	pending, err := s.unsettledOriginals(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if pending[row.ID] {
			return nil, fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
		}
		current, err := s.files.Describe(ctx, owner, row.ID)
		if err != nil {
			return nil, fault.New(409, "asset_scan_changed", "扫描期间原件已变化，请重新扫描")
		}
		if !current.GalgameProjectID.Valid || current.GalgameProjectID.String != id || current.ProjectID.Valid || current.VideoProjectID.Valid || current.MotionProjectID.Valid || current.Revision != row.Revision {
			return nil, fault.New(409, "asset_scan_changed", "扫描期间原件已变化，请重新扫描")
		}
	}
	out := []CatalogAsset{}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, id); err != nil {
			return err
		}
		for _, row := range rows {
			var existing string
			err := tx.QueryRowContext(ctx, "SELECT project_id FROM galgame_asset_metadata WHERE asset_id=?", row.ID).Scan(&existing)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil && existing != id {
				return fault.New(409, "asset_metadata_scope", "素材元数据不属于当前项目")
			}
			if row.Inspection == nil {
				continue
			}
			view := catalogAsset(assets.Asset{OriginalFilename: row.OriginalFilename, DisplayName: row.DisplayName, Kind: row.Kind})
			status := "ready"
			if row.Kind == "audio" {
				status = "pending"
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,?,?,'auto',?,?,?,?,?,0,'[]',?) ON CONFLICT(asset_id) DO UPDATE SET checksum_sha256=excluded.checksum_sha256,width=excluded.width,height=excluded.height,duration_ms=excluded.duration_ms,updated_at=excluded.updated_at", row.ID, id, view.Category, view.Path, row.Inspection.SHA, row.Inspection.Width, row.Inspection.Height, row.Inspection.Duration, status, now())
			if err != nil {
				return err
			}
		}
		metadata, err := readCatalogMetadata(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, row := range rows {
			original := assets.Asset{ID: row.ID, OriginalFilename: row.OriginalFilename, DisplayName: row.DisplayName, Kind: row.Kind, MIMEType: row.MIMEType, ByteSize: row.ByteSize, Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
			m, ok := metadata[row.ID]
			out = append(out, overlayCatalog(original, m, ok))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
