package storage

import (
	"context"
	"database/sql"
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

func catalogAsset(a assets.Asset) CatalogAsset {
	category := "other"
	if a.Kind == "video" {
		category = "video"
	} else if a.Kind == "font" {
		category = "font"
	}
	return CatalogAsset{ID: a.ID, DisplayName: a.DisplayName, Kind: a.Kind, MIME: a.MIMEType, Bytes: a.ByteSize, Revision: a.Revision, CreatedAt: timestamp(a.CreatedAt), UpdatedAt: timestamp(a.UpdatedAt), Category: category, Path: packaging.DefaultPath(packaging.File{Filename: a.OriginalFilename, DisplayName: a.DisplayName, Kind: a.Kind}), Policy: "auto", TranscriptStatus: "pending", Segments: json.RawMessage("[]")}
}
func (s *Store) catalogMetadata(ctx context.Context, id string) (map[string]CatalogAsset, error) {
	return readCatalogMetadata(ctx, s.db, id)
}
func readCatalogMetadata(ctx context.Context, q query, id string) (map[string]CatalogAsset, error) {
	rows, err := q.QueryContext(ctx, "SELECT asset_id,category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms,transcript,transcript_language,transcript_status,transcript_source,transcript_revision,transcript_segments FROM galgame_asset_metadata WHERE project_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CatalogAsset{}
	str := func(v sql.NullString) *string {
		if !v.Valid {
			return nil
		}
		return &v.String
	}
	integer := func(v sql.NullInt64) *int64 {
		if !v.Valid {
			return nil
		}
		return &v.Int64
	}
	for rows.Next() {
		var a CatalogAsset
		var key, segments string
		var sha, transcript, language, source sql.NullString
		var width, height, duration sql.NullInt64
		if err := rows.Scan(&key, &a.Category, &a.Path, &a.Policy, &sha, &width, &height, &duration, &transcript, &language, &a.TranscriptStatus, &source, &a.TranscriptRevision, &segments); err != nil {
			return nil, err
		}
		a.SHA, a.Transcript, a.Language, a.TranscriptSource = str(sha), str(transcript), str(language), str(source)
		a.Width, a.Height, a.Duration = integer(width), integer(height), integer(duration)
		if segments == "null" {
			segments = "[]"
		}
		if !json.Valid([]byte(segments)) {
			return nil, fault.New(422, "invalid_asset_metadata", "素材转录元数据不可读，原文未修改")
		}
		a.Segments = json.RawMessage(segments)
		out[key] = a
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
	rows, err := s.db.QueryContext(ctx, "SELECT virtual_path FROM galgame_asset_metadata WHERE project_id=?", id)
	if err != nil {
		return nil, err
	}
	paths := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			rows.Close()
			return nil, err
		}
		paths = append(paths, path)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return assetmeta.Plan(names, category, paths)
}
