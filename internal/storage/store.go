// Package storage owns Galgame business transactions. Shared Assets receives its
// own app-owned database; this package never discovers another application's data.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"sync"
	"time"
)

type Store struct {
	db         *sql.DB
	files      *assets.Store
	References *retention.Source
	mu         sync.Mutex
}

func New(ctx context.Context, db *sql.DB, files *assets.Store) (*Store, error) {
	if db == nil || files == nil {
		return nil, fault.New(503, "storage_unavailable", "剧情与素材存储必须显式连接")
	}
	if err := sqlite.Check(ctx, db, "galgame", schema.Registries()["galgame"]); err != nil {
		return nil, err
	}
	refs, err := retention.New(db, files, "galgame_story_reference_mutations", "galgame")
	if err != nil {
		return nil, err
	}
	return &Store{db: db, files: files, References: refs}, nil
}
func now() string {
	return time.Now().UTC().Truncate(time.Microsecond).Format("2006-01-02 15:04:05.000000")
}
func timestamp(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999 -0700 MST"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Format("2006-01-02T15:04:05.000000Z")
		}
	}
	return value
}

type query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}
type Project struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Revision   int64  `json:"revision"`
	IsOfficial bool   `json:"is_official"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	Preview    any    `json:"preview"`
}
type Story struct {
	ProjectID string          `json:"project_id"`
	Document  json.RawMessage `json:"document"`
	Revision  int64           `json:"revision"`
	UpdatedAt string          `json:"updated_at"`
}
type Snapshot struct {
	ID            string `json:"id"`
	ProjectID     string `json:"-"`
	StoryRevision int64  `json:"storyRevision"`
	Reason        string `json:"reason"`
	CreatedAt     string `json:"createdAt"`
}

const projectColumns = "id,title,status,revision,is_official,CAST(created_at AS TEXT),CAST(updated_at AS TEXT)"

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Title, &p.Status, &p.Revision, &p.IsOfficial, &p.CreatedAt, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return p, fault.New(404, "not_found", "项目不存在")
	}
	p.CreatedAt, p.UpdatedAt = timestamp(p.CreatedAt), timestamp(p.UpdatedAt)
	return p, err
}
func project(ctx context.Context, q query, owner, id string) (Project, error) {
	return scanProject(q.QueryRowContext(ctx, "SELECT "+projectColumns+" FROM galgame_workshop_projects WHERE owner_user_id=? AND id=?", owner, id))
}
func load(ctx context.Context, q query, owner, id string) (Story, document.Document, error) {
	p, err := project(ctx, q, owner, id)
	if err != nil {
		return Story{}, document.Document{}, err
	}
	return loadProjectStory(ctx, q, p)
}

// Callers resolve the owner-scoped project on this connection before reading
// its story. The save transaction also needs the project's current status.
func loadProjectStory(ctx context.Context, q query, p Project) (Story, document.Document, error) {
	var story Story
	var raw string
	err := q.QueryRowContext(ctx, "SELECT project_id,document,revision,CAST(updated_at AS TEXT) FROM galgame_story_documents WHERE project_id=?", p.ID).Scan(&story.ProjectID, &raw, &story.Revision, &story.UpdatedAt)
	if err == sql.ErrNoRows {
		return story, document.Document{}, fault.New(404, "not_found", "故事文档不存在")
	}
	if err != nil {
		return story, document.Document{}, err
	}
	doc, err := document.Normalize(json.RawMessage(raw))
	if err != nil {
		return story, doc, fault.New(422, "invalid_story_document", "已保存的故事文档格式无效，原文未修改")
	}
	story.Document, err = doc.JSON()
	story.UpdatedAt = timestamp(story.UpdatedAt)
	return story, doc, err
}
func (s *Store) Project(ctx context.Context, owner, id string) (Project, error) {
	return project(ctx, s.db, owner, id)
}
func (s *Store) Story(ctx context.Context, owner, id string) (Story, error) {
	out, _, err := load(ctx, s.db, owner, id)
	return out, err
}
func (s *Store) Snapshots(ctx context.Context, owner, id string) ([]Snapshot, error) {
	if _, _, err := load(ctx, s.db, owner, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,project_id,story_revision,reason,CAST(created_at AS TEXT) FROM galgame_story_snapshots WHERE project_id=? ORDER BY created_at DESC,id DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Snapshot{}
	for rows.Next() {
		var v Snapshot
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.StoryRevision, &v.Reason, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.CreatedAt = timestamp(v.CreatedAt)
		out = append(out, v)
	}
	return out, rows.Err()
}
