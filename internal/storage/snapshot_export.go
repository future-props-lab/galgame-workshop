package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type SnapshotExport struct {
	Title      string
	Provenance json.RawMessage
	Values     map[string]any
	ModelID    *string
	Sources    []projectarchive.Source
}

func snapshotRecord(a assets.Asset, m CatalogAsset, has bool, index int) map[string]any {
	view := overlayCatalog(a, m, has)
	category := view.Category
	if !has && a.Kind == "audio" {
		category = "voice"
	}
	virtual := view.Path
	if !has || virtual == "" {
		virtual = fmt.Sprintf("assets/imported-%04d-%s", index, a.OriginalFilename)
	}
	return map[string]any{"id": a.ID, "original_filename": a.OriginalFilename, "display_name": a.DisplayName, "media_kind": a.Kind, "mime_type": a.MIMEType, "byte_size": a.ByteSize, "category": category, "virtual_path": virtual, "packaging_policy": view.Policy, "checksum_sha256": view.SHA, "width": view.Width, "height": view.Height, "duration_ms": view.Duration, "transcript": view.Transcript, "transcript_language": view.Language, "transcript_status": view.TranscriptStatus, "transcript_source": view.TranscriptSource, "transcript_revision": view.TranscriptRevision, "transcript_segments": view.Segments}
}
func (s *Store) CaptureSnapshot(ctx context.Context, owner, id string) (SnapshotExport, error) {
	var out SnapshotExport
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return out, err
	}
	p, err := project(ctx, s.db, owner, id)
	if err != nil {
		return out, err
	}
	_, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return out, err
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT document FROM galgame_story_documents WHERE project_id=?", id).Scan(&raw); err != nil {
		return out, err
	}
	originals, err := s.files.StoryFiles(ctx, owner, id, fileIDs(doc))
	if err != nil {
		return out, err
	}
	pending, err := s.unsettledOriginals(ctx, owner, id)
	if err != nil {
		return out, err
	}
	for _, a := range originals {
		if pending[a.ID] {
			return out, fault.New(503, "upload_unconfirmed", "项目素材上传仍待核对，未生成不完整快照")
		}
	}
	metadata, err := s.catalogMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT output_asset_id FROM galgame_video_export_tasks WHERE project_id=? AND output_asset_id IS NOT NULL", id)
	if err != nil {
		return out, err
	}
	outputs := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return out, err
		}
		outputs[key] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	used := map[string]bool{}
	for _, file := range fileIDs(doc) {
		used[file] = true
	}
	records := []any{}
	selected := []assets.Asset{}
	found := map[string]bool{}
	for _, a := range originals {
		if outputs[a.ID] && !used[a.ID] {
			continue
		}
		m, has := metadata[a.ID]
		records = append(records, snapshotRecord(a, m, has, len(records)+1))
		selected = append(selected, a)
		found[a.ID] = true
	}
	for id := range used {
		if !found[id] {
			return out, fault.New(409, "snapshot_source_missing", "项目素材文件不存在，无法生成完整快照")
		}
	}
	language, concurrency := "auto", 2
	var model sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT asr_model_id,default_language,concurrency FROM galgame_asset_settings WHERE project_id=?", id).Scan(&model, &language, &concurrency)
	if err != nil && err != sql.ErrNoRows {
		return out, err
	}
	if model.Valid {
		out.ModelID = &model.String
	}
	out.Title = p.Title
	out.Provenance, err = json.Marshal(p)
	if err != nil {
		return out, err
	}
	out.Values = map[string]any{"schema_version": 1, "project": map[string]any{"title": p.Title, "status": p.Status}, "story": json.RawMessage(raw), "assets": records, "asset_settings": map[string]any{"default_language": language, "concurrency": concurrency, "model_reference": nil}}
	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })
	out.Sources = make([]projectarchive.Source, 0, len(selected))
	for _, a := range selected {
		out.Sources = append(out.Sources, projectarchive.Source{ID: a.ID, Bytes: a.ByteSize, Open: func(ctx context.Context) (*os.File, error) { return s.snapshotOriginal(ctx, owner, id, a) }})
	}
	return out, nil
}
func (s *Store) snapshotOriginal(ctx context.Context, owner, project string, expected assets.Asset) (*os.File, error) {
	f, current, err := s.files.Content(ctx, owner, expected.ID)
	if err != nil {
		return nil, fault.New(409, "snapshot_source_missing", "项目素材文件不存在，无法生成完整快照")
	}
	// Both kinds of allowed source retain exact identity; a moved/renamed file is
	// rejected even if its bytes happen to match the original snapshot request.
	if current.Revision != expected.Revision || current.GalgameProjectID != expected.GalgameProjectID || current.ProjectID.Valid || current.VideoProjectID.Valid || current.MotionProjectID.Valid || current.ByteSize != expected.ByteSize || current.OriginalFilename != expected.OriginalFilename {
		f.Close()
		return nil, fault.New(409, "snapshot_source_changed", "项目素材在导出过程中已变化")
	}
	if current.GalgameProjectID.Valid && current.GalgameProjectID.String != project {
		f.Close()
		return nil, fault.New(404, "not_found", "项目素材范围不符")
	}
	return f, nil
}
