package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func (s *Store) replayStory(ctx context.Context, q operations.Query, scope operations.Scope, expected int64, authorize func(context.Context) error) (Story, bool, error) {
	read := operations.AuthorizedReplay(ctx, scope, authorize, func(ctx context.Context, q operations.Query, scope operations.Scope) (Story, bool, error) {
		raw, found, err := operations.Lookup(ctx, q, scope)
		if err != nil || !found {
			return Story{}, found, err
		}
		var out Story
		if json.Unmarshal(raw, &out) != nil || out.ProjectID != scope.Resource || out.Revision != expected+1 || len(out.Document) == 0 || string(out.Document) == "null" {
			return Story{}, true, errors.New("原剧情操作回执不可读，未覆盖")
		}
		if err := s.References.CheckDelivery(ctx, q, scope.Owner, scope.Resource, out.Revision, "story"); err != nil {
			return Story{}, true, storyDeliveryPending()
		}
		return out, true, nil
	})
	return read(q)
}

func (s *Store) Put(ctx context.Context, owner, id string, expected int64, raw json.RawMessage, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit, err := s.storyForEdit(ctx, owner, id, expected, authorize)
	if err != nil {
		return Story{}, err
	}
	candidate, err := document.Normalize(raw)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, edit, candidate)
}

func (s *Store) Operations(ctx context.Context, owner, id string, batch document.Batch, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fp, err := batch.Fingerprint()
	if err != nil {
		return Story{}, err
	}
	scope := operations.Scope{Owner: owner, Kind: "galgame", Resource: id, Request: batch.RequestID, Fingerprint: fp}
	if _, err := project(ctx, s.db, owner, id); err != nil {
		return Story{}, err
	}
	if out, found, err := s.replayStory(ctx, s.db, scope, int64(batch.Expected), authorize); found || err != nil {
		return out, err
	}
	edit, err := s.storyForEdit(ctx, owner, id, int64(batch.Expected), authorize)
	if err != nil {
		return Story{}, err
	}
	candidate, err := edit.doc.Apply(batch)
	if err != nil {
		return Story{}, err
	}
	edit.scope = &scope
	return s.save(ctx, edit, candidate)
}

func (s *Store) Edit(ctx context.Context, owner, id string, edits document.Edits, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit, err := s.storyForEdit(ctx, owner, id, edits.Expected, authorize)
	if err != nil {
		return Story{}, err
	}
	candidate, err := edit.doc.Edit(edits)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, edit, candidate)
}

func (s *Store) RestoreSnapshot(ctx context.Context, owner, id, snapshot string, expected int64, authorize func(context.Context) error) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit, err := s.storyForEdit(ctx, owner, id, expected, authorize)
	if err != nil {
		return Story{}, err
	}
	var raw string
	err = s.db.QueryRowContext(ctx, "SELECT document FROM galgame_story_snapshots WHERE project_id=? AND id=?", id, snapshot).Scan(&raw)
	if err == sql.ErrNoRows {
		return Story{}, fault.New(404, "not_found", "历史快照不存在")
	}
	if err != nil {
		return Story{}, err
	}
	candidate, err := document.Normalize(json.RawMessage(raw))
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, edit, candidate)
}

// All entry points hold the store gate across the initial read and save.
// Keep the checked input together. The transaction still compares the live
// revision and only named maintenance operations may request a snapshot.
type storyEdit struct {
	owner          string
	current        Story
	doc            document.Document
	authorize      func(context.Context) error
	scope          *operations.Scope
	snapshotReason string
}

func (s *Store) storyForEdit(ctx context.Context, owner, id string, expected int64, authorize func(context.Context) error) (storyEdit, error) {
	if authorize == nil {
		return storyEdit{}, fault.New(503, "project_authorization_unavailable", "剧情修改授权不可用")
	}
	current, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return storyEdit{}, err
	}
	if current.Revision != expected {
		return storyEdit{}, fault.Revision(expected, current.Revision, current)
	}
	return storyEdit{owner: owner, current: current, doc: doc, authorize: authorize}, nil
}
