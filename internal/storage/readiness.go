package storage

import (
	"context"
	"database/sql"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/packaging"
	"os"
)

func (s *Store) packageFiles(ctx context.Context, owner, id string, doc document.Document) ([]packaging.File, []assets.Description, error) {
	originals, err := s.files.StoryFiles(ctx, owner, id, fileIDs(doc))
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT asset_id,packaging_policy,virtual_path,duration_ms FROM galgame_asset_metadata WHERE project_id=?", id)
	if err != nil {
		return nil, nil, err
	}
	metadata := map[string]*packaging.Metadata{}
	for rows.Next() {
		var key, policy, path string
		var duration sql.NullInt64
		if err := rows.Scan(&key, &policy, &path, &duration); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if policy != "auto" && policy != "include" && policy != "exclude" {
			rows.Close()
			return nil, nil, fault.New(422, "invalid_asset_metadata", "素材打包设置无效，原记录未修改")
		}
		m := &packaging.Metadata{Policy: policy, Path: path}
		if duration.Valid {
			m.Duration = &duration.Int64
		}
		metadata[key] = m
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, err
	}
	files := []packaging.File{}
	descriptions := []assets.Description{}
	for _, a := range originals {
		exists := false
		f, _, err := s.files.Content(ctx, owner, a.ID)
		if err == nil {
			exists = true
			if err := f.Close(); err != nil {
				return nil, nil, err
			}
		} else {
			var public *fault.Error
			if !os.IsNotExist(err) && !(errors.As(err, &public) && (public.Code == "asset_integrity" || public.Code == "not_found")) {
				return nil, nil, err
			}
		}
		files = append(files, packaging.File{ID: a.ID, Filename: a.OriginalFilename, DisplayName: a.DisplayName, Kind: a.Kind, Bytes: a.ByteSize, Exists: exists, Metadata: metadata[a.ID]})
		descriptions = append(descriptions, a.Description())
	}
	return files, descriptions, nil
}
func (s *Store) reportLocked(ctx context.Context, owner, id string) (document.RouteReport, error) {
	story, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return document.RouteReport{}, err
	}
	report := doc.RouteReport(id, story.Revision)
	files, descriptions, err := s.packageFiles(ctx, owner, id, doc)
	if err != nil {
		return report, err
	}
	if err := validateMedia(doc, descriptions); err != nil {
		var public *fault.Error
		message := "故事素材引用无效"
		if errors.As(err, &public) {
			message = public.Detail
		}
		report.Errors = append(report.Errors, document.ReportIssue{Code: "invalid_asset_reference", Message: message, Path: "/assets"})
		report.Ready = false
		return report, nil
	}
	return packaging.Complete(report, doc, files, packaging.Build(doc, files)), nil
}
func (s *Store) Report(ctx context.Context, owner, id string) (document.RouteReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reportLocked(ctx, owner, id)
}
func (s *Store) Manifest(ctx context.Context, owner, id string) (packaging.Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return packaging.Manifest{}, err
	}
	files, _, err := s.packageFiles(ctx, owner, id, doc)
	if err != nil {
		return packaging.Manifest{}, err
	}
	return packaging.Build(doc, files), nil
}
