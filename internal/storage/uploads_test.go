package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func signedInput(t *testing.T, name, body string) (assets.UploadMember, func(context.Context, int) (*os.File, error)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "original.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	return assets.UploadMember{Filename: name, MIME: "application/json", Bytes: int64(len(body)), SHA: hex.EncodeToString(sum[:])}, func(context.Context, int) (*os.File, error) { return os.Open(path) }
}
func TestConcurrentUploadsReserveDistinctNamesBeforeFileIO(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	member, _ := signedInput(t, "Straße.json", `{"generated":true}`)
	var group sync.WaitGroup
	plans := make(chan PendingUpload, 8)
	for range 8 {
		group.Go(func() {
			pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
			if err != nil {
				t.Error(err)
				return
			}
			plans <- pending
		})
	}
	group.Wait()
	close(plans)
	used := map[string]bool{}
	for pending := range plans {
		key := textutil.Fold(pending.Plans[0].Path)
		if used[key] {
			t.Fatal("concurrent upload reserved the same virtual path")
		}
		used[key] = true
		loaded, err := loadUpload(ctx, db, "owner", pending.ID)
		if err != nil || loaded.Fingerprint != pending.Fingerprint || loaded.Members[0].Filename != pending.Plans[0].Final {
			t.Fatal("private plan/manifest did not round-trip", err)
		}
	}
	if len(used) != 8 {
		t.Fatal("missing reservation")
	}
	if _, err := s.ReserveUpload(ctx, "other", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil }); err == nil {
		t.Fatal("foreign owner reserved project upload")
	}
}
func TestUploadReceiptSettlesMetadataAfterRestartWithoutResendingInputs(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	member, open := signedInput(t, "Generated.json", `{"generated":"🧭"}`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_metadata_failure BEFORE INSERT ON galgame_asset_metadata BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleUpload(ctx, "owner", pending.ID, receipt); err == nil {
		t.Fatal("metadata failure not exercised")
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE galgame_project_id=?", p.ID) != 1 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 0 || count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='pending'") != 1 {
		t.Fatal("metadata failure lost or partially projected receiver commit")
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_metadata_failure"); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(ctx, db, s.files)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.files.RecoverGalgameUploadsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecoverUploadsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	catalog, err := reopened.Catalog(ctx, "owner", p.ID, "")
	if err != nil || len(catalog) != 1 || catalog[0].SHA == nil || *catalog[0].SHA != member.SHA || catalog[0].Path != "assets/Generated.json" {
		t.Fatal("known receipt did not project metadata", err)
	}
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET transcript='Retained manual transcript',transcript_source='manual',transcript_revision=4 WHERE asset_id=?", receipt[0].ID); err != nil {
		t.Fatal(err)
	}
	again, err := reopened.SettleUpload(ctx, "owner", pending.ID, receipt)
	if err != nil || again[0].Transcript == nil || *again[0].Transcript != "Retained manual transcript" || again[0].TranscriptRevision != 4 {
		t.Fatal("settlement replay overwrote later edits", err)
	}
	if count(t, adb, "SELECT count(*) FROM visual_assets WHERE galgame_project_id=?", p.ID) != 1 {
		t.Fatal("recovery duplicated original")
	}
	if _, err := db.Exec("DELETE FROM galgame_asset_metadata WHERE asset_id=?", receipt[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.SettleUpload(ctx, "owner", pending.ID, receipt); err == nil {
		t.Fatal("settled upload recreated deleted metadata")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 0 {
		t.Fatal("deleted metadata resurrected")
	}
}
func TestUnconfirmedUploadIsOnlyLookedUpAndKnownCommitCannotBeRejected(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	member, open := signedInput(t, "Generated.json", `[]`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeUploads(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='pending'") != 1 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 0 {
		t.Fatal("unknown outcome invented a cancellation or result")
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RejectUpload(ctx, "owner", pending.ID); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='settled'") != 1 || count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='rejected'") != 0 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id=?", receipt[0].ID) != 1 {
		t.Fatal("known receiver commit falsely rejected")
	}
}
func TestAuthorizationFailureAndExclusiveRecoveryRejectOnlyUnissuedReservations(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	member, _ := signedInput(t, "Generated.json", `[]`)
	if _, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return fault.New(401, "unauthorized", "Generated revocation") }); err == nil {
		t.Fatal("revoked upload admitted")
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='rejected' AND assertion=''") != 1 {
		t.Fatal("known unissued reservation left pending")
	}
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE galgame_upload_intakes SET state='reserved',assertion='' WHERE id=?", pending.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverUploadsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='rejected'") != 2 {
		t.Fatal("exclusive recovery did not close an unissued reservation")
	}
}
