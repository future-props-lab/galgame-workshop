package storage

import (
	"context"
	"database/sql"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

// Missing metadata is valid for an original that has not yet been scanned.
// A row belonging to a different project can never be claimed or changed.
func projectMetadataExists(ctx context.Context, tx *sql.Tx, project, id string) (bool, error) {
	var existing string
	err := tx.QueryRowContext(ctx, "SELECT project_id FROM galgame_asset_metadata WHERE asset_id=?", id).Scan(&existing)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if existing != project {
		return false, fault.New(409, "asset_metadata_scope", "素材元数据不属于当前项目")
	}
	return true, nil
}

func initialTranscriptStatus(kind string) string {
	if kind == "audio" {
		return "pending"
	}
	return "ready"
}

func requireMetadataWrite(result sql.Result, err error) error {
	return sqlite.RequireOne(result, err, fault.New(503, "asset_update_unconfirmed", "素材元数据更新未能确认"))
}

type reservedLocation struct{ category, path string }

// An upload applies its reserved name. A later scan refreshes only the
// inspection fields and leaves manual changes, packaging and transcripts alone.
func saveInspection(ctx context.Context, tx *sql.Tx, project string, row assets.GalgameFile, stamp string, reserved *reservedLocation) error {
	const insert = "INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy," +
		"checksum_sha256,width,height,duration_ms,transcript_status,transcript_revision,transcript_segments,updated_at) " +
		"VALUES(?,?,?,?,'auto',?,?,?,?,?,0,'[]',?) ON CONFLICT(asset_id) DO UPDATE SET " +
		"checksum_sha256=excluded.checksum_sha256,width=excluded.width,height=excluded.height," +
		"duration_ms=excluded.duration_ms,updated_at=excluded.updated_at"
	var category, path string
	statement := insert
	if reserved != nil {
		category, path = reserved.category, reserved.path
		statement += ",category=excluded.category,virtual_path=excluded.virtual_path"
	} else {
		category, path = defaultPlacement(assets.Asset{OriginalFilename: row.OriginalFilename, DisplayName: row.DisplayName, Kind: row.Kind})
	}
	probe := row.Inspection
	return requireMetadataWrite(tx.ExecContext(ctx, statement, row.ID, project, category, path, probe.SHA, probe.Width, probe.Height, probe.Duration, initialTranscriptStatus(row.Kind), stamp))
}
