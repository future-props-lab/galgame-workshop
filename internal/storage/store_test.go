package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func fixture(t *testing.T) (*Store, *sql.DB, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	adb, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); adb.Close() })
	files, err := assets.New(ctx, adb, root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	return s, db, adb
}
func mustCreate(t *testing.T, s *Store) Project {
	t.Helper()
	p, err := s.Create(context.Background(), "owner", "", "　Generated project　", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func addFile(t *testing.T, db *sql.DB, id, owner string) {
	t.Helper()
	_, err := db.Exec("INSERT INTO visual_assets(id,owner_user_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES(?,?,'fixture.wav','Fixture',?,2,'audio','audio/wav',3,0,'2026-01-01','2026-01-01')", id, owner, id)
	if err != nil {
		t.Fatal(err)
	}
}
func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func assetDoc(t *testing.T, id string) json.RawMessage {
	t.Helper()
	d := document.Default()
	d.Value["assets"] = []any{map[string]any{"id": "voice", "type": "audio", "role": "voiceLine", "label": "Synthetic voice", "fileId": id, "status": "ready"}}
	raw, err := json.Marshal(d.Value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func mustPut(t *testing.T, s *Store, id string, expected int64, raw json.RawMessage) Story {
	t.Helper()
	v, err := s.Put(context.Background(), "owner", id, expected, raw, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func TestCreateAndConcurrentStoryCASHaveSeparateProjectRevision(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	if p.Title != "Generated project" || p.Status != "draft" || p.Revision != 0 {
		t.Fatal(p)
	}
	current, err := s.Story(ctx, "owner", p.ID)
	if err != nil || current.Revision != 0 {
		t.Fatal(err)
	}
	if _, err := s.Story(ctx, "other", p.ID); err == nil {
		t.Fatal("foreign owner read")
	}
	if _, err := s.Put(ctx, "other", p.ID, 0, current.Document, context.Context.Err); err == nil {
		t.Fatal("foreign owner write")
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() { _, err := s.Put(ctx, "owner", p.ID, 0, current.Document, context.Context.Err); results <- err })
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else {
			var f *fault.Error
			if !errors.As(err, &f) || f.Status != 409 {
				t.Fatal(err)
			}
		}
	}
	if success != 1 {
		t.Fatal("CAS successes", success)
	}
	after, _ := s.Project(ctx, "owner", p.ID)
	if after.Revision != 0 || after.UpdatedAt != p.UpdatedAt {
		t.Fatal("draft story edit changed project facts")
	}
	if _, err := db.Exec("UPDATE galgame_workshop_projects SET status='completed',revision=9 WHERE id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	mustPut(t, s, p.ID, 1, current.Document)
	after, _ = s.Project(ctx, "owner", p.ID)
	if after.Status != "draft" || after.Revision != 10 {
		t.Fatal("completed project was not invalidated", after)
	}
	if count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 0 {
		t.Fatal("normal edits silently created snapshots")
	}
}
func TestCurrentAndHistoricalFilesStayProtectedAcrossRestore(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	addFile(t, adb, "file-one", "owner")
	addFile(t, adb, "file-two", "owner")
	old := mustPut(t, s, p.ID, 0, assetDoc(t, "file-one"))
	if _, err := db.Exec("INSERT INTO galgame_story_snapshots(id,project_id,story_revision,reason,document,created_at) VALUES('snapshot',?,1,'synthetic',?,'2026-01-01')", p.ID, string(old.Document)); err != nil {
		t.Fatal(err)
	}
	mustPut(t, s, p.ID, 1, assetDoc(t, "file-two"))
	if count(t, adb, "SELECT count(*) FROM asset_reference_pins") != 2 || count(t, db, "SELECT count(*) FROM galgame_project_asset_references WHERE asset_id='file-two'") != 1 || count(t, db, "SELECT count(*) FROM galgame_project_asset_references WHERE asset_id='file-one'") != 0 {
		t.Fatal("current/history indexes disagree")
	}
	for _, id := range []string{"file-one", "file-two"} {
		if _, err := adb.Exec("DELETE FROM visual_assets WHERE id=?", id); err == nil {
			t.Fatal("pinned original deleted", id)
		}
	}
	restored, err := s.RestoreSnapshot(ctx, "owner", p.ID, "snapshot", 2, context.Context.Err)
	if err != nil || restored.Revision != 3 || string(restored.Document) != string(old.Document) {
		t.Fatal("restore", err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_pins") != 1 {
		t.Fatal("restored history pin lost or unused current retained")
	}
	snapshots, err := s.Snapshots(ctx, "owner", p.ID)
	if err != nil || len(snapshots) != 1 {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snapshots[0])
	var fields map[string]any
	json.Unmarshal(raw, &fields)
	if fields["storyRevision"] != float64(1) || fields["createdAt"] == nil || fields["project_id"] != nil {
		t.Fatal("source snapshot DTO changed", string(raw))
	}
	if _, err := s.RestoreSnapshot(ctx, "other", p.ID, "snapshot", 3, context.Context.Err); err == nil {
		t.Fatal("foreign restore")
	}
}
func batch(t *testing.T, request string, expected int64, value string) document.Batch {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"request_id": request, "expected_revision": expected, "operations": []any{map[string]any{"entity": "variable", "action": "insert", "id": request, "value": map[string]any{"name": "Generated variable", "type": "number", "defaultValue": 0}}}, "settings": map[string]any{"synopsis": value}})
	b, err := document.ParseBatch(raw)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestOperationReplayAndKnownRollbackRetry(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	b := batch(t, "request", 0, "Generated content")
	first, err := s.Operations(ctx, "owner", p.ID, b, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Operations(ctx, "owner", p.ID, b, context.Context.Err)
	if err != nil || string(first.Document) != string(second.Document) || first.UpdatedAt != second.UpdatedAt {
		t.Fatal("lost acknowledgement replay", err)
	}
	if _, err := s.Operations(ctx, "owner", p.ID, batch(t, "request", 0, "changed"), context.Context.Err); err == nil {
		t.Fatal("request reused for different input")
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_write_failure BEFORE UPDATE ON galgame_story_documents BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	retry := batch(t, "retry", 1, "Retry content")
	if _, err := s.Operations(ctx, "owner", p.ID, retry, context.Context.Err); err == nil {
		t.Fatal("synthetic rollback not exercised")
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 {
		t.Fatal("known abort kept temporary pins")
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_write_failure"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Operations(ctx, "owner", p.ID, retry, context.Context.Err)
	if err != nil || out.Revision != 2 {
		t.Fatal("explicit retry after known abort", err)
	}
	if count(t, db, "SELECT count(*) FROM project_operation_receipts") != 2 {
		t.Fatal("duplicate operation receipt")
	}
}
func TestInvalidMediaPrivateFilesAndCorruptHistoryDoNotChangeStory(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	before, _ := s.Story(ctx, "owner", p.ID)
	addFile(t, adb, "foreign", "other")
	addFile(t, adb, "wrong-kind", "owner")
	if _, err := adb.Exec("UPDATE visual_assets SET mime_type='image/svg+xml',media_kind='image' WHERE id='wrong-kind'"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"foreign", "missing", "wrong-kind"} {
		if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, id), context.Context.Err); err == nil {
			t.Fatal("invalid asset accepted", id)
		}
	}
	if _, err := db.Exec("INSERT INTO galgame_story_snapshots(id,project_id,story_revision,reason,document,created_at) VALUES('bad',?,0,'synthetic','{}','2026-01-01')", p.ID); err != nil {
		t.Fatal(err)
	}
	// A missing schema is intentionally normalizable; malformed stored content is not.
	if _, err := db.Exec("UPDATE galgame_story_snapshots SET document='[]' WHERE id='bad'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, before.Document, context.Context.Err); err == nil {
		t.Fatal("corrupt history silently discarded")
	}
	after, _ := s.Story(ctx, "owner", p.ID)
	if after.Revision != 0 || string(after.Document) != string(before.Document) {
		t.Fatal("failed mutation changed story")
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 {
		t.Fatal("invalid media abandoned preparation")
	}
}
func TestCommittedSourceOutcomeResumesWithoutRepeatingBusinessWrite(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	addFile(t, adb, "file-one", "owner")
	if _, err := adb.Exec("CREATE TRIGGER synthetic_delivery_failure BEFORE UPDATE ON asset_reference_sets BEGIN SELECT CASE WHEN NEW.resource_revision>OLD.resource_revision THEN RAISE(ABORT,'synthetic') END; END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, "file-one"), context.Context.Err); err == nil {
		t.Fatal("delivery failure not reported")
	}
	saved, err := s.Story(ctx, "owner", p.ID)
	if err != nil || saved.Revision != 1 {
		t.Fatal("source committed fact lost", err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 1 {
		t.Fatal("unknown delivery released original")
	}
	if _, err := adb.Exec("DROP TRIGGER synthetic_delivery_failure"); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(ctx, db, s.files)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.References.RecoverExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reopened.References.ResumePending(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := reopened.Story(ctx, "owner", p.ID)
	if after.Revision != 1 || count(t, adb, "SELECT count(*) FROM asset_reference_pins") != 1 || count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("recovery repeated source write or lost pins")
	}
}

func TestStoryAuthorizationRollbackAndRetry(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	original, err := s.Story(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, original.Document, nil); err == nil {
		t.Fatal("accepted a missing authorization check")
	}
	change := batch(t, "scope", 0, "Private")
	checks := 0
	denied := errors.New("authorization changed")
	_, err = s.Operations(ctx, "owner", p.ID, change, func(context.Context) error {
		checks++
		if checks == 2 {
			return denied
		}
		return nil
	})
	if !errors.Is(err, denied) {
		t.Fatalf("final check did not abort: %v", err)
	}
	current, err := s.Story(ctx, "owner", p.ID)
	if err != nil || current.Revision != 0 || string(current.Document) != string(original.Document) {
		t.Fatal("denied write changed the story", err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_reference_intents WHERE state='prepared'") != 0 || count(t, db, "SELECT count(*) FROM galgame_story_reference_mutations WHERE state IN ('preparing','prepared','commit','abort')") != 0 {
		t.Fatal("denied write left pending references")
	}
	saved, err := s.Operations(ctx, "owner", p.ID, change, context.Context.Err)
	if err != nil || saved.Revision != 1 {
		t.Fatal("authorized retry failed", err)
	}
	current, err = s.Story(ctx, "owner", p.ID)
	if err != nil || current.Revision != 1 || string(current.Document) != string(saved.Document) {
		t.Fatal("retry returned an unapplied receipt", err)
	}
}
