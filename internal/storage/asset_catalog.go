package storage

import (
	"context"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"github.com/future-props-lab/galgame-workshop/internal/packaging"
)

type CatalogAsset struct {
	ID                 string          `json:"id"`
	DisplayName        string          `json:"display_name"`
	Kind               string          `json:"media_kind"`
	MIME               string          `json:"mime_type"`
	Bytes              int64           `json:"byte_size"`
	Revision           int64           `json:"revision"`
	CreatedAt          string          `json:"created_at"`
	UpdatedAt          string          `json:"updated_at"`
	Category           string          `json:"category"`
	Path               string          `json:"virtualPath"`
	Policy             string          `json:"packagingPolicy"`
	SHA                *string         `json:"checksumSha256"`
	Width              *int64          `json:"width"`
	Height             *int64          `json:"height"`
	Duration           *int64          `json:"durationMs"`
	Transcript         *string         `json:"transcript"`
	Language           *string         `json:"transcriptLanguage"`
	TranscriptStatus   string          `json:"transcriptStatus"`
	TranscriptSource   *string         `json:"transcriptSource"`
	TranscriptRevision int64           `json:"transcriptRevision"`
	Segments           json.RawMessage `json:"transcriptSegments"`
}

func defaultPlacement(a assets.Asset) (string, string) {
	category := "other"
	if a.Kind == "video" {
		category = "video"
	} else if a.Kind == "font" {
		category = "font"
	}
	return category, packaging.DefaultPath(packaging.File{Filename: a.OriginalFilename, DisplayName: a.DisplayName, Kind: a.Kind})
}

func overlayCatalog(a assets.Asset, m CatalogAsset, exists bool) CatalogAsset {
	if !exists {
		m = CatalogAsset{Policy: "auto", TranscriptStatus: "pending", Segments: json.RawMessage("[]")}
		m.Category, m.Path = defaultPlacement(a)
	}
	m.ID, m.DisplayName, m.Kind, m.MIME = a.ID, a.DisplayName, a.Kind, a.MIMEType
	m.Bytes, m.Revision = a.ByteSize, a.Revision
	m.CreatedAt, m.UpdatedAt = timestamp(a.CreatedAt), timestamp(a.UpdatedAt)
	return m
}

func (s *Store) catalogMetadata(ctx context.Context, id string) (map[string]CatalogAsset, error) {
	return readCatalogMetadata(ctx, s.db, id)
}

const catalogSelection = "SELECT asset_id,category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms," +
	"transcript,transcript_language,transcript_status,transcript_source,transcript_revision,transcript_segments " +
	"FROM galgame_asset_metadata WHERE project_id=?"

func scanCatalogMetadata(row interface{ Scan(...any) error }) (CatalogAsset, error) {
	var item CatalogAsset
	var segments string
	err := row.Scan(&item.ID, &item.Category, &item.Path, &item.Policy, &item.SHA, &item.Width, &item.Height, &item.Duration,
		&item.Transcript, &item.Language, &item.TranscriptStatus, &item.TranscriptSource, &item.TranscriptRevision, &segments)
	if err != nil {
		return CatalogAsset{}, err
	}
	if segments == "null" {
		segments = "[]"
	}
	item.Segments = json.RawMessage(segments)
	if !json.Valid(item.Segments) {
		return CatalogAsset{}, fault.New(422, "invalid_asset_metadata", "素材转录元数据不可读，原文未修改")
	}
	return item, nil
}

func readCatalogMetadata(ctx context.Context, q query, id string) (map[string]CatalogAsset, error) {
	rows, err := q.QueryContext(ctx, catalogSelection, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CatalogAsset{}
	for rows.Next() {
		item, err := scanCatalogMetadata(rows)
		if err != nil {
			return nil, err
		}
		out[item.ID] = item
	}
	return out, rows.Err()
}

func (s *Store) Catalog(ctx context.Context, owner, id, search string) ([]CatalogAsset, error) {
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return nil, err
	}
	if _, err := project(ctx, s.db, owner, id); err != nil {
		return nil, err
	}
	files, err := s.files.StoryCatalog(ctx, owner, id, search)
	if err != nil {
		return nil, err
	}
	metadata, err := s.catalogMetadata(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []CatalogAsset{}
	for _, a := range files {
		m, ok := metadata[a.ID]
		out = append(out, overlayCatalog(a, m, ok))
	}
	return out, nil
}
func (s *Store) ImportPreview(ctx context.Context, owner, id, category string, names []string) ([]assetmeta.ImportPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := project(ctx, s.db, owner, id); err != nil {
		return nil, err
	}

	paths, err := uploadPaths(ctx, s.db, owner, id)
	if err != nil {
		return nil, err
	}
	return assetmeta.Plan(names, category, paths)
}

// Use the same occupied paths when previewing a batch and when reserving
// names. A preview never holds a name across the two requests.
func uploadPaths(ctx context.Context, q query, owner, projectID string) ([]string, error) {
	paths, err := reservedPaths(ctx, q, owner, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT virtual_path FROM galgame_asset_metadata WHERE project_id=?", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

func reservedPaths(ctx context.Context, q query, owner, projectID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT planned FROM galgame_upload_intakes WHERE owner_user_id=? AND project_id=? AND state IN ('reserved','pending')", owner, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		plans, err := decodePlans(raw)
		if err != nil {
			return nil, fault.New(503, "upload_unconfirmed", "已有素材命名预留不可读")
		}
		for _, plan := range plans {
			paths = append(paths, plan.Path)
		}
	}
	return paths, rows.Err()
}
