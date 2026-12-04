package storage

import "context"

func (s *Store) ProjectDirectory(ctx context.Context, owner, id string) (string, error) {
	if _, err := s.Project(ctx, owner, id); err != nil {
		return "", err
	}
	return s.files.GalgameProjectDirectory(ctx, owner, id)
}
