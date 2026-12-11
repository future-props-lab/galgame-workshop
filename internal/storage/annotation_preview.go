package storage

import (
	"context"
	"errors"
	"os"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/annotation"
)

func (s *Store) AnnotationPreview(ctx context.Context, owner, project string, body annotation.Input, source annotation.Source, sha string) (annotation.Preview, error) {
	if err := s.resumeProjectUploads(ctx, owner, project); err != nil {
		return annotation.Preview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, project, ""); err != nil {
		return annotation.Preview{}, err
	}
	story, _, err := load(ctx, s.db, owner, project)
	if err != nil {
		return annotation.Preview{}, err
	}
	metadata, err := s.catalogMetadata(ctx, project)
	if err != nil {
		return annotation.Preview{}, err
	}
	matches := false
	master, err := s.files.Describe(ctx, owner, body.Master)
	if err == nil && master.Kind == "audio" && master.GalgameProjectID.Valid && master.GalgameProjectID.String == project && !master.ProjectID.Valid && !master.VideoProjectID.Valid && !master.MotionProjectID.Valid {
		value, exists := metadata[master.ID]
		if exists && value.SHA != nil && *value.SHA == sha && value.Duration != nil && *value.Duration == source.Duration {
			file, _, err := s.files.Content(ctx, owner, master.ID)
			if err == nil {
				file.Close()
				matches = true
			} else {
				var public *fault.Error
				if !os.IsNotExist(err) && !(errors.As(err, &public) && (public.Status == 404 || public.Code == "asset_integrity")) {
					return annotation.Preview{}, err
				}
			}
		}
	} else if err != nil {
		var public *fault.Error
		if !errors.As(err, &public) || public.Status != 404 {
			return annotation.Preview{}, err
		}
	}
	return annotation.BuildPreview(story.Revision, body, source, sha, matches), nil
}
