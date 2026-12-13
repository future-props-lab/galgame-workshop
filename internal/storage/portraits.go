package storage

import (
	"context"
	"database/sql"

	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func (s *Store) portraitPreview(ctx context.Context, id string, story Story, doc document.Document) (document.PortraitPreview, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT asset_id,height FROM galgame_asset_metadata WHERE project_id=?", id)
	if err != nil {
		return document.PortraitPreview{}, err
	}
	defer rows.Close()
	heights := map[string]int64{}
	for rows.Next() {
		var key string
		var height sql.NullInt64
		if err := rows.Scan(&key, &height); err != nil {
			return document.PortraitPreview{}, err
		}
		if height.Valid {
			heights[key] = height.Int64
		}
	}
	if err := rows.Err(); err != nil {
		return document.PortraitPreview{}, err
	}
	return doc.PortraitPreview(story.Revision, heights), nil
}
func (s *Store) PortraitPreview(ctx context.Context, owner, id string) (document.PortraitPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	story, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return document.PortraitPreview{}, err
	}
	return s.portraitPreview(ctx, id, story, doc)
}
func (s *Store) UpgradePortraits(ctx context.Context, owner, id string, expected int64, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit, err := s.storyForEdit(ctx, owner, id, expected, authorize)
	if err != nil {
		return Story{}, err
	}
	preview, err := s.portraitPreview(ctx, id, edit.current, edit.doc)
	if err != nil {
		return Story{}, err
	}
	candidate, err := edit.doc.UpgradePortraits(preview)
	if err != nil {
		return Story{}, err
	}
	edit.snapshotReason = "portrait-size-upgrade"
	return s.save(ctx, edit, candidate)
}
