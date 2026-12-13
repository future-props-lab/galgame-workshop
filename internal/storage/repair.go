package storage

import "context"

func (s *Store) RepairFile(ctx context.Context, owner, projectID, storyAssetID, replacementID string, expected int64, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit, err := s.storyForEdit(ctx, owner, projectID, expected, authorize)
	if err != nil {
		return Story{}, err
	}
	replacement, err := s.files.StoryReplacement(ctx, owner, projectID, replacementID)
	if err != nil {
		return Story{}, err
	}
	candidate, err := edit.doc.RepairFile(storyAssetID, replacement.ID, replacement.Kind)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, edit, candidate)
}
