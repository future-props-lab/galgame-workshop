package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

type NotReady struct{ Report document.RouteReport }

func (s *Store) List(ctx context.Context, owner string) ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, "SELECT "+projectColumns+" FROM galgame_workshop_projects WHERE owner_user_id=? ORDER BY updated_at DESC,created_at DESC", owner)
	if err != nil {
		return nil, err
	}
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		var raw string
		var revision int64
		err := s.db.QueryRowContext(ctx, "SELECT document,revision FROM galgame_story_documents WHERE project_id=?", out[i].ID).Scan(&raw, &revision)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		p, err := document.ProjectPreview(json.RawMessage(raw), revision)
		if err != nil {
			return nil, err
		}
		out[i].Preview = p
	}
	return out, nil
}

func (e *NotReady) Error() string { return "故事线路尚未通过工程检查" }
func (e *NotReady) Unwrap() error { return fault.New(422, "story_not_ready", e.Error()) }

func (s *Store) Patch(ctx context.Context, owner, id string, expected int64, title, status *string, fresh func(context.Context) error) (Project, error) {
	if fresh == nil {
		return Project{}, fault.New(503, "project_authorization_unavailable", "项目修改授权不可用")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if expected < 0 || title == nil && status == nil {
		return Project{}, fault.New(422, "validation_error", "至少需要提供一个修改字段及有效版本")
	}
	if title != nil {
		if utf8.RuneCountInString(*title) < 1 || utf8.RuneCountInString(*title) > 120 || textutil.Trim(*title) == "" {
			return Project{}, fault.New(422, "validation_error", "标题不能为空或超过 120 个字符")
		}
		v := textutil.Trim(*title)
		title = &v
	}
	if status != nil && *status != "draft" && *status != "completed" {
		return Project{}, fault.New(422, "validation_error", "项目状态无效")
	}
	var checked *document.RouteReport
	if status != nil && *status == "completed" {
		if err := fresh(ctx); err != nil {
			return Project{}, err
		}
		report, err := s.reportLocked(ctx, owner, id)
		if err != nil {
			return Project{}, err
		}
		if !report.Ready {
			// The report itself contains project data. Successful checks
			// continue to the transaction's own authorization below.
			if err := fresh(ctx); err != nil {
				return Project{}, err
			}
			return Project{}, &NotReady{report}
		}
		checked = &report
	}
	var out Project
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := fresh(ctx); err != nil {
			return err
		}
		current, err := project(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if current.Revision != expected {
			return fault.Revision(expected, current.Revision, current)
		}
		if current.Revision == math.MaxInt64 {
			return fault.New(422, "invalid_resource_revision", "项目版本超出存储范围")
		}
		if checked != nil {
			story, _, err := load(ctx, tx, owner, id)
			if err != nil {
				return err
			}
			if story.Revision != checked.StoryRevision {
				return fault.New(409, "story_revision_changed", "故事版本已变化，请重新检查后保存")
			}
		}
		if title != nil {
			current.Title = *title
		}
		if status != nil {
			current.Status = *status
		}
		stamp := now()
		if err := operations.RequireProjectUpdate(tx.ExecContext(ctx, "UPDATE galgame_workshop_projects SET title=?,status=?,revision=revision+1,updated_at=? WHERE owner_user_id=? AND id=? AND revision=?", current.Title, current.Status, stamp, owner, id, expected)); err != nil {
			return err
		}
		if err := fresh(ctx); err != nil {
			return err
		}
		current.Revision++
		current.UpdatedAt = timestamp(stamp)
		out = current
		return nil
	})
	if err != nil {
		return Project{}, err
	}
	return out, nil
}
