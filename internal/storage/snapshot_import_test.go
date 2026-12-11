package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func portableSnapshot(t *testing.T) (*projectarchive.Archive, string, func(context.Context, string) (*os.File, func(), error)) {
	t.Helper()
	ctx := context.Background()
	directory := t.TempDir()
	body := []byte(`{"generated":"保留原件"}`)
	path := filepath.Join(directory, "original.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	doc, _ := document.Default().JSON()
	values := map[string]any{"schema_version": 1, "project": map[string]any{"title": "合成工程", "status": "completed"}, "story": json.RawMessage(doc), "assets": []any{map[string]any{"id": "old-original", "original_filename": "Generated.json", "display_name": "Generated", "media_kind": "document", "mime_type": "application/json", "byte_size": len(body), "category": "other", "virtual_path": "assets/Generated.json", "packaging_policy": "include", "transcript_status": "ready", "transcript_source": "manual", "transcript_revision": 9007199254740993, "transcript": "保留转录", "transcript_segments": []any{}}}, "asset_settings": map[string]any{"default_language": "ja", "concurrency": 4, "model_reference": map[string]any{"provider_kind": "openai", "model_slug": "missing-generated-model"}}}
	raw, _ := json.Marshal(values)
	file, err := os.OpenFile(filepath.Join(directory, "snapshot.zip"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	if _, err := projectarchive.Export(ctx, file, "galgame-workshop", json.RawMessage(`{"id":"synthetic-source"}`), raw, []projectarchive.Source{{ID: "old-original", Bytes: int64(len(body)), Open: func(context.Context) (*os.File, error) { return os.Open(path) }}}, projectarchive.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	info, _ := file.Stat()
	archive, err := projectarchive.Open(ctx, file, info.Size(), "galgame-workshop", projectarchive.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	packageBytes, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(packageBytes)
	open := func(ctx context.Context, id string) (*os.File, func(), error) {
		member, err := os.CreateTemp(directory, "member-")
		if err != nil {
			return nil, nil, err
		}
		cleanup := func() { os.Remove(member.Name()) }
		if err := archive.Copy(ctx, id, member); err != nil {
			member.Close()
			cleanup()
			return nil, nil, err
		}
		return member, cleanup, nil
	}
	return archive, hex.EncodeToString(sum[:]), open
}
func noSnapshotModel(context.Context, any) (*string, error) { return nil, nil }
func snapshotAuthorized(context.Context) error              { return nil }

func TestSnapshotImportPublishesWholeCopyWithMetadataAndSafeModelWarning(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	archive, digest, open := portableSnapshot(t)
	result, err := s.ImportSnapshot(ctx, "owner", digest, archive, open, noSnapshotModel, snapshotAuthorized)
	if err != nil {
		t.Fatal(err)
	}
	if result.Project.Title != "合成工程（副本）" || result.Project.Status != "completed" || result.Project.Revision != 0 || len(result.Warnings) != 1 || result.Warnings[0].Code != "model_binding_unavailable" {
		t.Fatal("portable values changed", result)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets WHERE galgame_project_id=?", result.Project.ID) != 1 || count(t, db, "SELECT count(*) FROM galgame_story_snapshots") != 0 || count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks") != 0 {
		t.Fatal("import completeness or portable history policy changed")
	}
	catalog, err := s.Catalog(ctx, "owner", result.Project.ID, "")
	if err != nil || len(catalog) != 1 || catalog[0].TranscriptRevision != 9007199254740993 || *catalog[0].Transcript != "保留转录" || catalog[0].ID == "old-original" || catalog[0].Policy != "include" {
		t.Fatal("metadata or identity lost", err)
	}
	settings, err := s.ASRSettings(ctx, "owner", result.Project.ID, nil)
	if err != nil || settings.Language != "ja" || settings.Concurrency != 4 || settings.Model != nil {
		t.Fatal("settings lost", err)
	}
	if _, err := s.Project(ctx, "other", result.Project.ID); err == nil {
		t.Fatal("foreign owner read imported project")
	}
	if err := s.ResumeSnapshots(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 {
		t.Fatal("settlement replay duplicated copy")
	}
}

func TestSnapshotSourceProjectionFailureRecoversKnownPublicationWithoutInputs(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	archive, digest, open := portableSnapshot(t)
	if _, err := db.Exec("CREATE TRIGGER synthetic_import_failure BEFORE INSERT ON galgame_asset_metadata BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportSnapshot(ctx, "owner", digest, archive, open, noSnapshotModel, snapshotAuthorized); err == nil {
		t.Fatal("source projection failure not exercised")
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 || count(t, db, "SELECT count(*) FROM galgame_story_documents") != 0 || count(t, db, "SELECT count(*) FROM galgame_asset_settings") != 0 || count(t, db, "SELECT count(*) FROM galgame_snapshot_import_batches WHERE state='commit'") != 1 || count(t, adb, "SELECT count(*) FROM asset_galgame_archive_batches WHERE state='published'") != 1 {
		t.Fatal("failed projection left half project or lost durable commit")
	}
	db.Exec("DROP TRIGGER synthetic_import_failure")
	reopened, err := New(ctx, db, s.files)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecoverSnapshotsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 || count(t, db, "SELECT count(*) FROM galgame_snapshot_import_batches WHERE state='published'") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets WHERE galgame_project_id IS NOT NULL") != 1 {
		t.Fatal("restart did not settle exact copy")
	}
	if err := reopened.RecoverSnapshotsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 {
		t.Fatal("recovery replay duplicated project")
	}
}

func TestInterruptedSnapshotReservationAbortsOnlyUncommittedBatch(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	_, digest, _ := portableSnapshot(t)
	batch, _, err := s.reserveSnapshot(ctx, "owner", digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, previous, err := s.reserveSnapshot(ctx, "owner", digest); err != nil || !previous {
		t.Fatal("duplicate intake reserved", err)
	}
	if err := s.RecoverSnapshotsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_snapshot_import_batches WHERE batch_id=? AND state='discarded'", batch.Key.BatchID) != 1 || count(t, adb, "SELECT count(*) FROM asset_galgame_archive_batches WHERE batch_id=? AND state='aborted'", batch.Key.BatchID) != 1 || count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 {
		t.Fatal("interrupted reservation created business state")
	}
}

func TestConcurrentIdenticalSnapshotsShareOnlyTheActiveAdmission(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := context.Background()
	_, digest, _ := portableSnapshot(t)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			b, _, err := s.reserveSnapshot(ctx, "owner", digest)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- b.Key.BatchID
		})
	}
	wg.Wait()
	close(ids)
	unique := map[string]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 || count(t, db, "SELECT count(*) FROM galgame_snapshot_import_batches") != 1 {
		t.Fatal("concurrent duplicate reservation")
	}
}

func TestSnapshotDecisionRejectsAlteredBindingsBeforeOriginalPublication(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	archive, digest, open := portableSnapshot(t)
	if _, err := adb.Exec("CREATE TRIGGER synthetic_archive_publication_failure BEFORE INSERT ON visual_assets BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportSnapshot(ctx, "owner", digest, archive, open, noSnapshotModel, snapshotAuthorized); err == nil {
		t.Fatal("publication failure not exercised")
	}
	var id, original string
	if err := db.QueryRow("SELECT batch_id,result FROM galgame_snapshot_import_batches WHERE state='commit'").Scan(&id, &original); err != nil {
		t.Fatal(err)
	}
	var value snapshotImportResult
	if err := json.Unmarshal([]byte(original), &value); err != nil {
		t.Fatal(err)
	}
	value.Assets[0].ID = "unrelated-original"
	changed, _ := json.Marshal(value)
	if _, err := db.Exec("UPDATE galgame_snapshot_import_batches SET result=? WHERE batch_id=?", string(changed), id); err != nil {
		t.Fatal(err)
	}
	adb.Exec("DROP TRIGGER synthetic_archive_publication_failure")
	if err := s.ResumeSnapshots(ctx); err == nil {
		t.Fatal("changed binding published")
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE galgame_project_id IS NOT NULL") != 0 || count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 {
		t.Fatal("malformed decision published partial state")
	}
	json.Unmarshal([]byte(original), &value)
	value.Assets[0].Revision = math.MaxInt64
	value.Assets[0].Width = new(int64)
	*value.Assets[0].Width = math.MaxInt64
	restored, _ := json.Marshal(value)
	if _, err := db.Exec("UPDATE galgame_snapshot_import_batches SET result=? WHERE batch_id=?", string(restored), id); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeSnapshots(ctx); err != nil {
		t.Fatal("valid large integer lost precision", err)
	}
	var revision, width int64
	if err := db.QueryRow("SELECT transcript_revision,width FROM galgame_asset_metadata").Scan(&revision, &width); err != nil || revision != math.MaxInt64 || width != math.MaxInt64 {
		t.Fatal("64-bit metadata changed", err)
	}
}
