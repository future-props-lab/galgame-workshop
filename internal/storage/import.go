package storage

import (
	"context"

	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func (s *Store) ImportLegacy(ctx context.Context, owner, id string, expected int64, raw []byte, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := document.LegacyImport(raw)
	if err != nil {
		return Story{}, err
	}
	edit, err := s.storyForEdit(ctx, owner, id, expected, authorize)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, edit, candidate)
}
