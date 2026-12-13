package storage

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func allowCreation(context.Context) error { return nil }

func holdStoryDelivery(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`CREATE TRIGGER hold_delivery BEFORE UPDATE OF state ON galgame_story_reference_mutations
            WHEN OLD.state='commit' AND NEW.state='delivered' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
}
func resumeStoryDelivery(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec("DROP TRIGGER hold_delivery"); err != nil {
		t.Fatal(err)
	}
}

func TestCreationRetrySettlesOnlyInitialStory(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	create := func() (Project, error) {
		return s.Create(ctx, "owner", "retry", "Original", allowCreation)
	}
	pending := func(revision int64) int {
		return count(t, db, "SELECT count(*) FROM galgame_story_reference_mutations WHERE state='commit' AND resource_revision=?", revision)
	}
	holdStoryDelivery(t, db)
	for range 2 {
		var problem *fault.Error
		if _, err := create(); !errors.As(err, &problem) || problem.Status != 503 || pending(0) != 1 {
			t.Fatal("unconfirmed initial story", err)
		}
	}
	resumeStoryDelivery(t, db)
	p, err := create()
	if err != nil || p.ID == "" || pending(0) != 0 || count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 {
		t.Fatal("creation replay did not settle the original story", err)
	}
	story, err := s.Story(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	holdStoryDelivery(t, db)
	if _, err := s.Put(ctx, "owner", p.ID, 0, story.Document, context.Context.Err); err == nil || pending(1) != 1 {
		t.Fatal("missing pending edit", err)
	}
	for i := range 2 {
		if i == 1 {
			resumeStoryDelivery(t, db)
		}
		if replay, err := create(); err != nil || replay.ID != p.ID || replay.Revision != 0 || pending(1) != 1 {
			t.Errorf("creation replay depended on a later edit: %v, pending %d", err, pending(1))
		}
	}
	if err := s.References.ResumePending(ctx); err != nil || pending(1) != 0 {
		t.Fatal("explicit recovery", err)
	}
}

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
