package storage

import (
	"context"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"io"
	"sync"
	"testing"
)

func uploadDocument(t *testing.T, s *Store, p Project, name string) CatalogAsset {
	t.Helper()
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	member, open := signedInput(t, name, `{"generated":true}`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.SettleUpload(ctx, "owner", pending.ID, receipt)
	if err != nil {
		t.Fatal(err)
	}
	return out[0]
}
func TestProjectAssetEditsUseOriginalCASAndPreserveIndependentBusinessFacts(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	a := uploadDocument(t, s, p, "Generated.json")
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET transcript='Preserved',transcript_source='manual',transcript_status='ready',transcript_revision=4 WHERE asset_id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 8 {
		group.Go(func() {
			name := "Renamed"
			out, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Expected: 0, Name: &name}, context.Context.Err)
			if err == nil {
				if out.DisplayName != name || out.Revision != 1 || out.Path != "assets/Renamed.json" || out.TranscriptRevision != 4 || out.Transcript == nil || *out.Transcript != "Preserved" || out.SHA == nil || *out.SHA != *a.SHA {
					t.Error("asset edit lost independent metadata")
				}
				mu.Lock()
				wins++
				mu.Unlock()
				return
			}
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Status != 409 {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if wins != 1 {
		t.Fatal("original CAS had wrong number of winners", wins)
	}
	story, _ := s.Story(ctx, "owner", p.ID)
	project, _ := s.Project(ctx, "owner", p.ID)
	if story.Revision != 0 || project.Revision != 0 {
		t.Fatal("asset edit advanced story or project version")
	}
	f, _, err := s.files.Content(ctx, "owner", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(body) != `{"generated":true}` {
		t.Fatal("rename changed original bytes", err)
	}
	category, policy := "voice", "exclude"
	out, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Expected: 1, Category: &category, Policy: &policy}, context.Context.Err)
	if err != nil || out.DisplayName != "Renamed" || out.Revision != 2 || out.Path != "voice/Renamed.json" || out.Policy != "exclude" {
		t.Fatal("metadata-only edit failed", out, err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("edit kept original reserved")
	}
	if err := s.DeleteAsset(ctx, "owner", p.ID, a.ID, 2, context.Context.Err); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 0 || count(t, adb, "SELECT count(*) FROM visual_assets") != 0 || count(t, adb, "SELECT count(*) FROM asset_file_deletions") != 1 {
		t.Fatal("file deletion not atomically journaled")
	}
	catalog, err := s.Catalog(ctx, "owner", p.ID, "")
	if err != nil || len(catalog) != 0 {
		t.Fatal("old upload receipt resurrected deleted original", err)
	}
}

func TestProjectAssetPathReservationsAndHistoryProtection(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	a := uploadDocument(t, s, p, "Generated.json")
	b := uploadDocument(t, s, p, "Other.json")
	collision := "assets/Other.json"
	if _, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Path: &collision}, context.Context.Err); err == nil {
		t.Fatal("existing virtual path collision accepted")
	}
	member, _ := signedInput(t, "Reserved.json", `{}`)
	if _, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	reserved := "assets/Reserved.json"
	if _, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Path: &reserved}, context.Context.Err); err == nil {
		t.Fatal("pending upload path reservation bypassed")
	}
	name := "Renamed"
	if _, err := s.PatchAsset(ctx, "other", p.ID, a.ID, assetmeta.Edit{Name: &name}, context.Context.Err); err == nil {
		t.Fatal("foreign edit accepted")
	}
	other := mustCreate(t, s)
	if err := s.DeleteAsset(ctx, "owner", other.ID, b.ID, 0, context.Context.Err); err == nil {
		t.Fatal("other project original deleted")
	}
	addFile(t, adb, "retained", "owner")
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id=? WHERE id='retained'", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, "retained"), context.Context.Err); err != nil {
		t.Fatal(err)
	}
	err := s.DeleteAsset(ctx, "owner", p.ID, "retained", 0, context.Context.Err)
	var inUse *AssetUseError
	if !errors.As(err, &inUse) || len(inUse.References) == 0 {
		t.Fatal("declared original lost reference diagnostics", err)
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE id='retained'") != 1 || count(t, db, "SELECT count(*) FROM galgame_story_documents WHERE revision=1") != 1 {
		t.Fatal("rejected deletion changed source facts")
	}
}

func TestCommittedAssetEditSettlesAfterReceiverFailureWithoutRepeatingSource(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	a := uploadDocument(t, s, p, "Generated.json")
	if _, err := adb.Exec("CREATE TRIGGER synthetic_file_delivery_failure BEFORE UPDATE ON visual_assets BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	name := "Committed once"
	_, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Name: &name}, context.Context.Err)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 503 {
		t.Fatal("delivery failure was not reported as unconfirmed", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE virtual_path='assets/Committed once.json'") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets WHERE revision=0") != 1 {
		t.Fatal("known source decision was rolled back or guessed")
	}
	if _, err := s.Catalog(ctx, "owner", p.ID, ""); err == nil {
		t.Fatal("unconfirmed file projection exposed as settled catalog")
	}
	if _, err := adb.Exec("DROP TRIGGER synthetic_file_delivery_failure"); err != nil {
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
	catalog, err := reopened.Catalog(ctx, "owner", p.ID, "")
	if err != nil || len(catalog) != 1 || catalog[0].DisplayName != name || catalog[0].Revision != 1 {
		t.Fatal("known file decision did not settle", err)
	}
	if count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 || count(t, db, "SELECT count(*) FROM galgame_story_reference_mutations WHERE state='commit'") != 0 {
		t.Fatal("settled file decision left pending state")
	}
}

func TestRolledBackAssetMetadataReleasesReservationAndAllowsExplicitRetry(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	a := uploadDocument(t, s, p, "Generated.json")
	if _, err := db.Exec("CREATE TRIGGER synthetic_file_metadata_failure BEFORE UPDATE ON galgame_asset_metadata BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	name := "New name"
	if _, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Name: &name}, context.Context.Err); err == nil {
		t.Fatal("failed source write returned success")
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE display_name='Generated' AND revision=0") != 1 || count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE virtual_path='assets/Generated.json'") != 1 {
		t.Fatal("source rollback changed original or left reservation")
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_file_metadata_failure"); err != nil {
		t.Fatal(err)
	}
	out, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Name: &name}, context.Context.Err)
	if err != nil || out.Revision != 1 || out.DisplayName != name {
		t.Fatal("explicit retry after known rollback failed", err)
	}
}

func TestReceivedOriginalCannotBeEditedBeforeReservedMetadataSettles(t *testing.T) {
	s, _, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	member, open := signedInput(t, "Generated.json", `{"generated":true}`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the receiver publishing between a request's first reconciliation
	// and its acquisition of the business gate. No metadata has settled yet.
	s.mu.Lock()
	_, _, err = s.currentAsset(ctx, "owner", p.ID, receipt[0].ID, 0)
	s.mu.Unlock()
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 503 {
		t.Fatal("unsettled original was editable", err)
	}
	if _, err := s.SettleUpload(ctx, "owner", pending.ID, receipt); err != nil {
		t.Fatal(err)
	}
	name := "Later name"
	out, err := s.PatchAsset(ctx, "owner", p.ID, receipt[0].ID, assetmeta.Edit{Name: &name}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.SettleUpload(ctx, "owner", pending.ID, receipt)
	if err != nil || replay[0].Path != out.Path || replay[0].DisplayName != name || replay[0].Revision != 1 {
		t.Fatal("late upload receipt overwrote later metadata", err)
	}
}

func TestSkippedMetadataChangeCannotPublishOriginalEdit(t *testing.T) {
	for _, action := range []string{"UPDATE", "DELETE"} {
		t.Run(action, func(t *testing.T) {
			s, db, adb := fixture(t)
			p := mustCreate(t, s)
			ctx := t.Context()
			a := uploadDocument(t, s, p, "Original.json")
			if _, err := db.Exec("CREATE TRIGGER skip_edit BEFORE " + action + " ON galgame_asset_metadata BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			edit := func() error {
				if action == "DELETE" {
					return s.DeleteAsset(ctx, "owner", p.ID, a.ID, a.Revision, context.Context.Err)
				}
				name := "Edited"
				_, err := s.PatchAsset(ctx, "owner", p.ID, a.ID, assetmeta.Edit{Name: &name, Expected: a.Revision}, context.Context.Err)
				return err
			}
			if err := edit(); err == nil {
				t.Fatal("ignored metadata write published an edit")
			}
			if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id=?", a.ID) != 1 ||
				count(t, adb, "SELECT count(*) FROM visual_assets WHERE id=? AND revision=?", a.ID, a.Revision) != 1 ||
				count(t, adb, "SELECT count(*) FROM asset_prepared_pins") != 0 {
				t.Fatal("rollback changed the original or retained a prepared reference")
			}
			if _, err := db.Exec("DROP TRIGGER skip_edit"); err != nil {
				t.Fatal(err)
			}
			if err := edit(); err != nil {
				t.Fatal("explicit retry failed", err)
			}
		})
	}
}
