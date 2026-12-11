package storage

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func (s *Store) RepairFile(ctx context.Context, owner, projectID, storyAssetID, replacementID string, expected int64) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, doc, err := load(ctx, s.db, owner, projectID)
	if err != nil {
		return Story{}, err
	}
	if current.Revision != expected {
		return Story{}, fault.Revision(expected, current.Revision, current)
	}
	replacement, err := s.files.StoryReplacement(ctx, owner, projectID, replacementID)
	if err != nil {
		return Story{}, err
	}
	candidate, err := doc.RepairFile(storyAssetID, replacement.ID, replacement.Kind)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, owner, projectID, expected, candidate, nil, "")
}
