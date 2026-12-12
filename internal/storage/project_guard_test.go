package storage

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func TestProjectIgnoredUpdateConflicts(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	if _, err := db.Exec("CREATE TRIGGER ignore_title BEFORE UPDATE OF title ON galgame_workshop_projects BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	title := "changed"
	ctx := t.Context()
	out, err := s.Patch(ctx, "owner", p.ID, 0, &title, nil, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "revision_conflict" || out.ID != "" {
		t.Fatalf("ignored update returned revision=%d err=%v", out.Revision, err)
	}
	current, err := s.Project(ctx, "owner", p.ID)
	if err != nil || current.Title != p.Title || current.Revision != 0 {
		t.Fatal("project changed", err)
	}
}

func TestProjectWriteRequiresAuthorization(t *testing.T) {
	s, _, _ := fixture(t)
	p := mustCreate(t, s)
	title := "changed"
	ctx := t.Context()
	_, patchErr := s.Patch(ctx, "owner", p.ID, 0, &title, nil, nil)
	deleteErr := s.DeleteProject(ctx, "owner", p.ID, 0, nil)
	for _, err := range []error{patchErr, deleteErr} {
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Code != "project_authorization_unavailable" {
			t.Fatal("missing write guard", err)
		}
	}
}

func TestProjectDeletionRollsBackReceiptsAndOriginals(t *testing.T) {
	for _, scenario := range []string{"before references", "after references", "before commit", "ignored receipt", "ignored delete"} {
		t.Run(scenario, func(t *testing.T) {
			s, db, adb := fixture(t)
			ctx := t.Context()
			create := func() Project {
				t.Helper()
				p, err := s.Create(ctx, "owner", "retry", "Original", context.Context.Err)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			p := create()
			a := uploadDocument(t, s, p, "Original.json")
			var trigger string
			want := "unauthorized"
			reject := 0
			switch scenario {
			case "before references":
				reject = 3
			case "after references":
				reject = 4
			case "before commit":
				reject = 5
			case "ignored receipt":
				trigger = "UPDATE ON project_operation_receipts"
				want = "operation_cleanup_unconfirmed"
			case "ignored delete":
				trigger = "DELETE ON galgame_workshop_projects"
				want = "revision_conflict"
			}
			if trigger != "" {
				if _, err := db.Exec("CREATE TRIGGER ignored BEFORE " + trigger + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			err := s.DeleteProject(ctx, "owner", p.ID, 0, func(context.Context) error {
				calls++
				if reject == calls {
					return fault.New(401, "unauthorized", "revoked")
				}
				return nil
			})
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Code != want {
				t.Fatalf("checks=%d: expected %s, got %v", calls, want, err)
			}
			if trigger != "" {
				if _, err := db.Exec("DROP TRIGGER ignored"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.Project(ctx, "owner", p.ID); err != nil {
				t.Fatal(err)
			}
			if count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE project_id=?", p.ID) != 1 ||
				count(t, adb, "SELECT count(*) FROM visual_assets WHERE id=?", a.ID) != 1 ||
				count(t, adb, "SELECT count(*) FROM asset_file_deletions") != 0 ||
				create().ID != p.ID {
				t.Fatal("partial deletion or lost creation receipt")
			}
			if err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err); err != nil {
				t.Fatal("authorized retry", err)
			}
		})
	}
}

func TestProjectRevisionCannotOverflow(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	if _, err := db.Exec("UPDATE galgame_workshop_projects SET revision=? WHERE id=?", math.MaxInt64, p.ID); err != nil {
		t.Fatal(err)
	}
	title := "changed"
	ctx := t.Context()
	_, err := s.Patch(ctx, "owner", p.ID, math.MaxInt64, &title, nil, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "invalid_resource_revision" {
		t.Fatal("revision overflow", err)
	}
	current, err := s.Project(ctx, "owner", p.ID)
	if err != nil || current.Revision != math.MaxInt64 || current.Title != p.Title {
		t.Fatal("invalid project revision", err)
	}
}
