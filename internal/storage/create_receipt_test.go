package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func allowCreation(context.Context) error { return nil }

func TestCreateProjectReceiptOwnerVersionAndExpiry(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	create := func(owner, title string) Project {
		t.Helper()
		p, err := s.Create(ctx, owner, "retry", title, allowCreation)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := create("owner", "Original")
	b := create("another", "Original")
	if b.ID == a.ID {
		t.Fatal("owners share a project")
	}
	renamed := "Changed"
	if _, err := s.Patch(ctx, "owner", a.ID, 0, &renamed, nil, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	replay := create("owner", " Original ")
	current, err := s.Project(ctx, "owner", a.ID)
	if err != nil || replay.ID != a.ID || replay.Title != a.Title || replay.Revision != 0 || current.Title != renamed || current.Revision != 1 {
		t.Fatal("creation receipt changed or overwrote live data", err)
	}
	if err := operations.ClearSessionOwner(ctx, db, "owner"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(ctx, "owner", "retry", "Original", allowCreation)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != "operation_result_expired" {
		t.Fatalf("expired replay %v", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 2 || create("another", "Original").ID != b.ID {
		t.Fatal("session expiration changed business state or another owner")
	}
}

func TestCreateProjectReceiptRollsBackWithStory(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	if _, err := db.Exec("CREATE TRIGGER ignore_receipt BEFORE UPDATE ON project_operation_receipts BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "owner", "retry", "Original", allowCreation); err == nil {
		t.Fatal("creation without a receipt")
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 || count(t, db, "SELECT count(*) FROM galgame_story_documents") != 0 {
		t.Fatal("project or story escaped receipt rollback")
	}
	if _, err := db.Exec("DROP TRIGGER ignore_receipt"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "owner", "retry", "Other", allowCreation); err == nil {
		t.Fatal("reserved request changed identity")
	}
	if _, err := s.Create(ctx, "owner", "retry", "Original", allowCreation); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_documents") != 1 {
		t.Fatal("retry did not store a single story")
	}
}

func TestIgnoredStoryInsertDoesNotPublishCreation(t *testing.T) {
	s, db, _ := fixture(t)
	if _, err := db.Exec("CREATE TRIGGER ignore_story BEFORE INSERT ON galgame_story_documents BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), "owner", "retry", "Original", allowCreation); err == nil {
		t.Fatal("project published without its story")
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 {
		t.Fatal("partial project survived")
	}
}
