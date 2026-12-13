package storage

import (
	"context"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"testing"
)

func TestStoryReceiptRequiresSavedRevisionAndDelivery(t *testing.T) {
	for _, test := range []string{"ignored", "pending"} {
		t.Run(test, func(t *testing.T) {
			s, db, _ := fixture(t)
			ctx := t.Context()
			p := mustCreate(t, s)
			change := batch(t, "edit", 0, "Revised")
			save := func() (Story, error) { return s.Operations(ctx, "owner", p.ID, change, context.Context.Err) }
			var problem *fault.Error
			switch test {
			case "ignored":
				if _, err := db.Exec("CREATE TRIGGER hold_story BEFORE UPDATE OF document ON galgame_story_documents BEGIN SELECT RAISE(IGNORE); END"); err != nil {
					t.Fatal(err)
				}
				if _, err := save(); !errors.As(err, &problem) || problem.Status != 409 {
					t.Fatal("ignored write acknowledged", err)
				}
				if _, err := db.Exec("DROP TRIGGER hold_story"); err != nil {
					t.Fatal(err)
				}
			case "pending":
				holdStoryDelivery(t, db)
				for range 2 {
					if _, err := save(); !errors.As(err, &problem) || problem.Status != 503 {
						t.Fatal("unconfirmed edit acknowledged", err)
					}
				}
				resumeStoryDelivery(t, db)
				if err := s.References.ResumePending(ctx); err != nil {
					t.Fatal(err)
				}
			}
			saved, err := save()
			if err != nil || saved.Revision != 1 {
				t.Fatal(saved.Revision, err)
			}
			live, err := s.Story(ctx, "owner", p.ID)
			if err != nil || live.Revision != saved.Revision || string(live.Document) != string(saved.Document) {
				t.Fatal("recovery mismatch", err)
			}
		})
	}
}

func TestCompletedStoryCannotAdvanceWithoutReopeningProject(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	if _, err := db.Exec("UPDATE galgame_workshop_projects SET status='completed', revision=9 WHERE id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER ignore_status BEFORE UPDATE OF status ON galgame_workshop_projects BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	change := batch(t, "reopen", 0, "Revised")
	save := func() (Story, error) { return s.Operations(ctx, "owner", p.ID, change, context.Context.Err) }
	var problem *fault.Error
	if _, err := save(); !errors.As(err, &problem) || problem.Status != 409 {
		t.Fatal("missing project change", err)
	}
	if story, err := s.Story(ctx, "owner", p.ID); err != nil || story.Revision != 0 {
		t.Fatal("partially saved story", err)
	}
	if _, err := db.Exec("DROP TRIGGER ignore_status"); err != nil {
		t.Fatal(err)
	}
	if story, err := save(); err != nil || story.Revision != 1 {
		t.Fatal("retry", err)
	}
	if after, err := s.Project(ctx, "owner", p.ID); err != nil || after.Status != "draft" || after.Revision != 10 {
		t.Fatal("missing project change", err)
	}
}
