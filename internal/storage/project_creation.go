package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
)

// The legacy receipt table restricts resource_kind to "galgame". Keep the
// creation request separate from story edits even if both use the same key.
func creationResource(id string) string { return "create:" + id }

// The creation key has a legacy prefix. Validate the stored project identity
// before settling its first story and rechecking access to the saved result.
func (s *Store) replayCreation(ctx context.Context, scope operations.Scope, id, title string, fresh func(context.Context) error) (Project, bool, error) {
	read := operations.AuthorizedReplay(ctx, scope, fresh, func(ctx context.Context, q operations.Query, scope operations.Scope) (Project, bool, error) {
		raw, found, err := operations.Lookup(ctx, q, scope)
		if err != nil || !found {
			return Project{}, found, err
		}
		var out Project
		if json.Unmarshal(raw, &out) != nil || out.ID != id || out.Title != title || out.Revision != 0 || out.Status != "draft" {
			return Project{}, true, errors.New("原项目创建回执不可读，未覆盖")
		}
		if err := s.References.DeliverInitial(ctx, scope.Owner, "story", id); err != nil {
			return Project{}, true, storyDeliveryPending()
		}
		return out, true, nil
	})
	return read(s.db)
}

// Create returns the original creation receipt for explicit retries.
// Callers read Project separately for the current revision and title.
func (s *Store) Create(ctx context.Context, owner, request, title string, fresh func(context.Context) error) (Project, error) {
	if fresh == nil {
		return Project{}, fault.New(503, "project_authorization_unavailable", "项目创建授权不可用")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Project
	if owner == "" {
		return out, fault.New(403, "forbidden", "需要资源所有者")
	}
	if utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > 120 {
		return out, fault.New(422, "validation_error", "标题长度必须为 1 至 120 个字符")
	}
	title = textutil.Trim(title)
	if title == "" {
		return out, fault.New(422, "validation_error", "标题不能为空")
	}
	if err := fresh(ctx); err != nil {
		return out, err
	}
	var scope operations.Scope
	var id, reference string
	if request == "" {
		id = uuid.NewString()
	} else {
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte("galgame-create\x00"+owner+"\x00"+request)).String()
		reference = id
		digest := sha256.Sum256([]byte(title))
		scope = operations.Scope{Owner: owner, Kind: "galgame", Resource: creationResource(id), Request: request, Fingerprint: hex.EncodeToString(digest[:])}
		if saved, found, err := s.replayCreation(ctx, scope, id, title, fresh); found || err != nil {
			return saved, err
		}
		if err := operations.Reserve(ctx, s.db, scope); err != nil {
			return out, err
		}
	}
	ids := []string{}
	p, err := s.prepareStory(ctx, owner, assets.ReferenceChange{RequestID: reference, Kind: "story", ResourceID: id, Expected: -1, Assets: ids, MetadataAssets: &ids})
	if err != nil {
		return out, err
	}
	doc := document.Default()
	raw, err := doc.JSON()
	if err != nil {
		s.References.AbortOnError(err, p)
		return out, err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		stamp := now()
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO galgame_workshop_projects(id,owner_user_id,title,status,revision,is_official,created_at,updated_at) VALUES(?,?,?,'draft',0,0,?,?)", id, owner, title, stamp, stamp)); err != nil {
			return err
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO galgame_story_documents(project_id,document,revision,updated_at) VALUES(?,?,0,?)", id, string(raw), stamp)); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, 0, false); err != nil {
			return err
		}
		out = Project{ID: id, Title: title, Status: "draft", CreatedAt: timestamp(stamp), UpdatedAt: timestamp(stamp)}
		if request != "" {
			if err := operations.Record(ctx, tx, scope, out); err != nil {
				return err
			}
		}
		return fresh(ctx)
	})
	if err != nil {
		s.References.AbortOnError(err, p)
		return Project{}, err
	}
	return out, s.deliver(ctx, p)
}
