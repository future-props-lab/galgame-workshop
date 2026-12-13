package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
)

func TestPreviewIncludesInFlightNames(t *testing.T) {
	s, _, _ := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	first, _ := signedInput(t, "Straße.json", "[]")
	second, _ := signedInput(t, "STRASSE.json", "{}")
	reserve := func(m assets.UploadMember) PendingUpload {
		t.Helper()
		u, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{m}, context.Context.Err)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	busy := reserve(first)
	plans, err := s.ImportPreview(ctx, "owner", p.ID, "other", []string{second.Filename})
	if err != nil {
		t.Fatal(err)
	}
	next := reserve(second)
	if !reflect.DeepEqual(plans, next.Plans) {
		t.Errorf("preview %+v differs from reservation %+v", plans, next.Plans)
	}
	if err := s.RejectUpload(ctx, "owner", busy.ID); err != nil {
		t.Fatal(err)
	}
	available, err := s.ImportPreview(ctx, "owner", p.ID, "other", []string{first.Filename})
	if err != nil || !reflect.DeepEqual(available, busy.Plans) {
		t.Fatalf("unused name still blocked: %+v %v", available, err)
	}
}

func TestUploadSettlementRequiresReceiptUpdate(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	m, open := signedInput(t, "A.json", "{}")
	u, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{m}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	files, err := s.UploadFiles(ctx, u, open, 200<<20, mediatools.Tools{}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER skip_settlement BEFORE UPDATE OF state ON galgame_upload_intakes WHEN NEW.state='settled' BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleUpload(ctx, u.Owner, u.ID, files); err == nil {
		t.Error("settled without a business receipt")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 0 {
		t.Error("metadata escaped the rolled-back settlement")
	}
	if _, err := db.Exec("DROP TRIGGER skip_settlement"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverUploadsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='settled' AND receipt IS NOT NULL") != 1 || count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 1 || count(t, adb, "SELECT count(*) FROM asset_galgame_upload_receipts") != 1 {
		t.Fatal("expected a single complete upload")
	}
}

func TestExclusiveRecoveryDistinguishesInterruptedLocalInputs(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	makeUpload := func(n int, mode string) PendingUpload {
		t.Helper()
		m, _ := signedInput(t, fmt.Sprintf("input%d.json", n), "[]")
		u, err := s.ReserveUpload(ctx, "owner", p.ID, "other", mode, []assets.UploadMember{m}, context.Context.Err)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	for i := range 21 {
		makeUpload(i, []string{"single", "batch"}[i%2])
	}
	legacy := makeUpload(21, "single")
	if _, err := db.Exec("UPDATE galgame_upload_intakes SET assertion='previous' WHERE id=?", legacy.ID); err != nil {
		t.Fatal(err)
	}
	export := makeUpload(22, "export")
	annotation := makeUpload(23, "annotation")
	if err := s.ResumeUploads(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='pending'") != 24 {
		t.Fatal("runtime inferred a failure while the receiver might still be working")
	}
	for range 2 {
		if err := s.RecoverUploadsExclusive(ctx); err != nil {
			t.Fatal(err)
		}
		if n := count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='rejected' AND assertion=''"); n != 21 {
			t.Fatalf("got %d interrupted browser uploads, want 21", n)
		}
		for _, u := range []PendingUpload{legacy, export, annotation} {
			if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='pending' AND id=?", u.ID) != 1 {
				t.Fatalf("%s reservation discarded", u.Mode)
			}
		}
	}
}

// Two concurrent catalog reads can both hold the same pending snapshot.
func TestAbortedUploadReconciliationIsIdempotent(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	m, _ := signedInput(t, "Closed.json", "[]")
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{m}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UploadFiles(ctx, pending, func(context.Context, int) (*os.File, error) { return nil, errors.New("input closed") }, 200<<20, mediatools.Tools{}, context.Context.Err)
	if err == nil || count(t, adb, "SELECT count(*) FROM asset_galgame_upload_stages WHERE state='aborted'") != 1 {
		t.Fatal("expected an aborted upload")
	}
	if _, err := db.Exec("CREATE TRIGGER skip_rejection BEFORE UPDATE OF state ON galgame_upload_intakes BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.reconcileUpload(ctx, pending, false); err == nil {
		t.Error("reported success with a pending reservation")
	}
	if _, err := db.Exec("DROP TRIGGER skip_rejection"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.reconcileUpload(ctx, pending, false); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, db, "SELECT count(*) FROM galgame_upload_intakes WHERE state='rejected' AND assertion=''") != 1 {
		t.Error("aborted transfer is still pending")
	}
}

func TestReplayUsesImmutableUploadReceipt(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := t.Context()
	other := uploadDocument(t, s, p, "Other.json")
	m, open := signedInput(t, "A.json", "{}")
	u, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{m}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	files, err := s.UploadFiles(ctx, u, open, 200<<20, mediatools.Tools{}, context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	wrong := append([]assets.GalgameFile(nil), files...)
	wrong[0].ID = other.ID
	if _, err := s.SettleUpload(ctx, u.Owner, u.ID, wrong); err == nil {
		t.Error("projected another file without checking the receiver receipt")
	}
	if _, err := s.SettleUpload(ctx, u.Owner, u.ID, files); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleUpload(ctx, u.Owner, u.ID, wrong); err == nil {
		t.Error("replaced a settled receipt with an unrelated file in the same project")
	}
	if _, err := db.Exec("CREATE TRIGGER frozen_receipt BEFORE UPDATE ON galgame_upload_intakes WHEN OLD.state='settled' BEGIN SELECT RAISE(ABORT,'immutable receipt'); END"); err != nil {
		t.Fatal(err)
	}
	again, err := s.SettleUpload(ctx, u.Owner, u.ID, files)
	if err != nil || len(again) != 1 || again[0].ID != files[0].ID {
		t.Fatal("reading a settled result attempted to write its receipt", err)
	}
}
