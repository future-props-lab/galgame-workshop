package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
	"slices"
	"unicode/utf8"
)

func (s *Store) deliver(ctx context.Context, p retention.Prepared) error {
	if err := s.References.Deliver(ctx, p.Owner, p.RequestID); err != nil {
		return fault.New(503, "retention_unconfirmed", "故事已保存，素材引用回执仍待核对")
	}
	return nil
}
func prepareError(err error, expected int64) error {
	var public *fault.Error
	if !errors.As(err, &public) {
		return err
	}
	switch public.Code {
	case "story_visual_asset_scope":
		return fault.New(422, "invalid_story_document", "不能引用视觉工坊的私有素材")
	case "story_galgame_asset_scope":
		return fault.New(422, "invalid_story_document", "不能引用其他 Galgame 工程的私有素材")
	}
	if public.Status == 404 {
		return fault.New(422, "invalid_story_document", "故事素材引用的文件不存在")
	}
	if public.Status == 409 && expected >= 0 {
		return fault.New(503, "retention_unconfirmed", "素材引用状态未核验")
	}
	return err
}

// The legacy receipt table restricts resource_kind to "galgame". Keep the
// creation request separate from story edits even if both use the same key.
func creationResource(id string) string { return "create:" + id }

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
		id, reference = uuid.NewString(), uuid.NewString()
	} else {
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte("galgame-create\x00"+owner+"\x00"+request)).String()
		reference = id
		digest := sha256.Sum256([]byte(title))
		scope = operations.Scope{Owner: owner, Kind: "galgame", Resource: creationResource(id), Request: request, Fingerprint: hex.EncodeToString(digest[:])}
		raw, found, err := operations.Lookup(ctx, s.db, scope)
		if err != nil {
			return out, err
		}
		if found {
			if json.Unmarshal(raw, &out) != nil || out.ID != id || out.Title != title || out.Revision != 0 || out.Status != "draft" {
				return Project{}, errors.New("原项目创建回执不可读，未覆盖")
			}
			return out, s.settleProjectStory(ctx, owner, id)
		}
		if err := operations.Reserve(ctx, s.db, scope); err != nil {
			return out, err
		}
	}
	ids := []string{}
	p, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: reference, Kind: "story", ResourceID: id, Expected: -1, Assets: ids, MetadataAssets: &ids})
	if err != nil {
		s.References.AbortOnError(err, p)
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

func replay(ctx context.Context, q operations.Query, scope *operations.Scope) (Story, bool, error) {
	if scope == nil {
		return Story{}, false, nil
	}
	raw, found, err := operations.Lookup(ctx, q, *scope)
	if err != nil || !found {
		return Story{}, found, err
	}
	var out Story
	if json.Unmarshal(raw, &out) != nil || out.ProjectID != scope.Resource || len(out.Document) == 0 || string(out.Document) == "null" {
		return Story{}, true, errors.New("原剧情操作回执不可读，未覆盖")
	}
	return out, true, nil
}
func (s *Store) Put(ctx context.Context, owner, id string, expected int64, raw json.RawMessage) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, _, err := load(ctx, s.db, owner, id)
	if err != nil {
		return Story{}, err
	}
	if current.Revision != expected {
		return Story{}, fault.Revision(expected, current.Revision, current)
	}
	candidate, err := document.Normalize(raw)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, owner, id, expected, candidate, nil, "")
}
func (s *Store) Operations(ctx context.Context, owner, id string, batch document.Batch) (Story, error) {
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
	if out, found, err := replay(ctx, s.db, &scope); found || err != nil {
		return out, err
	}
	current, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return Story{}, err
	}
	expected := int64(batch.Expected)
	if current.Revision != expected {
		return Story{}, fault.Revision(expected, current.Revision, current)
	}
	candidate, err := doc.Apply(batch)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, owner, id, expected, candidate, &scope, "")
}
func (s *Store) Edit(ctx context.Context, owner, id string, edits document.Edits) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return Story{}, err
	}
	if current.Revision != edits.Expected {
		return Story{}, fault.Revision(edits.Expected, current.Revision, current)
	}
	candidate, err := doc.Edit(edits)
	if err != nil {
		return Story{}, err
	}
	return s.save(ctx, owner, id, edits.Expected, candidate, nil, "")
}
func (s *Store) RestoreSnapshot(ctx context.Context, owner, id, snapshot string, expected int64) (Story, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, _, err := load(ctx, s.db, owner, id)
	if err != nil {
		return Story{}, err
	}
	if current.Revision != expected {
		return Story{}, fault.Revision(expected, current.Revision, current)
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
	return s.save(ctx, owner, id, expected, candidate, nil, "")
}

// save is called only under the app's write gate. A snapshot reason is supplied
// by a named maintenance/export operation, never by an untrusted document field.
func (s *Store) save(ctx context.Context, owner, id string, expected int64, candidate document.Document, scope *operations.Scope, snapshotReason string) (Story, error) {
	current, old, err := load(ctx, s.db, owner, id)
	if err != nil {
		return Story{}, err
	}
	if current.Revision != expected {
		return Story{}, fault.Revision(expected, current.Revision, current)
	}
	ids := fileIDs(candidate)
	retained, err := s.retained(ctx, id, candidate)
	if err != nil {
		return Story{}, err
	}
	if snapshotReason != "" {
		retained = append(retained, fileIDs(old)...)
		slices.Sort(retained)
		retained = slices.Compact(retained)
	}
	if scope != nil {
		if err := operations.Reserve(ctx, s.db, *scope); err != nil {
			return Story{}, err
		}
	}
	request := uuid.NewString()
	if scope != nil {
		request = uuid.NewSHA1(uuid.NameSpaceURL, []byte("galgame-operations\x00"+owner+"\x00"+id+"\x00"+scope.Request)).String()
	}
	p, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: request, Kind: "story", ResourceID: id, Expected: expected, Assets: retained, MetadataAssets: &ids})
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, prepareError(err, expected)
	}
	receipt, err := s.files.PreparedReference(ctx, owner, "galgame", p.Change)
	if err == nil && (receipt == nil || receipt.IntentID != p.IntentID || receipt.Metadata == nil) {
		err = fault.New(503, "retention_unconfirmed", "剧情素材描述回执尚未确认")
	}
	if err == nil {
		err = validateMedia(candidate, *receipt.Metadata)
	}
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, err
	}
	raw, err := candidate.JSON()
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, err
	}
	var out Story
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if saved, found, err := replay(ctx, tx, scope); found || err != nil {
			out = saved
			return err
		}
		fresh, _, err := load(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if fresh.Revision != expected {
			return fault.Revision(expected, fresh.Revision, fresh)
		}
		stamp := now()
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_story_documents SET document=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=?", string(raw), stamp, id, expected); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_workshop_projects SET status='draft',revision=revision+1,updated_at=? WHERE owner_user_id=? AND id=? AND status='completed'", stamp, owner, id); err != nil {
			return err
		}
		if snapshotReason != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_story_snapshots(id,project_id,story_revision,reason,document,created_at) VALUES(?,?,?,?,?,?)", uuid.NewString(), id, expected, snapshotReason, string(current.Document), stamp); err != nil {
				return err
			}
		}
		if err := syncFiles(ctx, tx, id, ids); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, expected+1, false); err != nil {
			return err
		}
		out = Story{ProjectID: id, Document: raw, Revision: expected + 1, UpdatedAt: timestamp(stamp)}
		if scope != nil {
			return operations.Record(ctx, tx, *scope, out)
		}
		return nil
	})
	if err != nil {
		s.References.AbortOnError(err, p)
		return Story{}, err
	}
	return out, s.deliver(ctx, p)
}
