package storage

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func TestMetadataScanPreservesTranscriptAndRollsBackWholeProjection(t *testing.T) {
	s, db, _ := fixture(t)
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
	if _, err := s.SettleUpload(ctx, "owner", pending.ID, receipt); err != nil {
		t.Fatal(err)
	}
	id := receipt[0].ID
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET category='voice',virtual_path='voice/custom.json',packaging_policy='exclude',checksum_sha256='unscanned',width=99,height=99,duration_ms=99,transcript='Preserved manual text',transcript_language='zh',transcript_status='ready',transcript_source='manual',transcript_revision=4 WHERE asset_id=?", id); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, authorize)
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	row := rows[0]
	if row.SHA == nil || *row.SHA != member.SHA || row.Width != nil || row.Height != nil || row.Duration != nil || row.Category != "voice" || row.Path != "voice/custom.json" || row.Policy != "exclude" || row.Transcript == nil || *row.Transcript != "Preserved manual text" || row.TranscriptRevision != 4 || row.TranscriptSource == nil || *row.TranscriptSource != "manual" {
		t.Fatal("scan overwrote business metadata or failed to refresh inspection")
	}
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET checksum_sha256='unscanned' WHERE asset_id=?", id); err != nil {
		t.Fatal(err)
	}
	_, err = s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, func(context.Context) error { return fault.New(403, "forbidden", "Synthetic revoked") })
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 403 {
		t.Fatal("revoked scan wrote metadata", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id=? AND checksum_sha256='unscanned'", id) != 1 {
		t.Fatal("revoked scan changed metadata")
	}
	if _, err := s.ScanMetadata(ctx, "other", p.ID, mediatools.Tools{}, authorize); err == nil {
		t.Fatal("foreign scan accepted")
	}
	if _, err := db.Exec("CREATE TRIGGER synthetic_scan_failure BEFORE UPDATE ON galgame_asset_metadata BEGIN SELECT RAISE(ABORT,'synthetic'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, authorize); err == nil {
		t.Fatal("failed scan returned success")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE asset_id=? AND checksum_sha256='unscanned'", id) != 1 {
		t.Fatal("failed scan lost prior metadata")
	}
	if _, err := db.Exec("DROP TRIGGER synthetic_scan_failure"); err != nil {
		t.Fatal(err)
	}
	f, _, err := s.files.Content(ctx, "owner", id)
	if err != nil {
		t.Fatal(err)
	}
	name := f.Name()
	f.Close()
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	rows, err = s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, authorize)
	if err != nil || rows[0].SHA == nil || *rows[0].SHA != "unscanned" || rows[0].TranscriptRevision != 4 {
		t.Fatal("missing original erased old metadata", err)
	}
}

func TestMetadataScanInitializesOnlyExistingProjectOriginals(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	member, open := signedInput(t, "Original.json", `{"generated":true}`)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, authorize)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleUpload(ctx, "owner", pending.ID, receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM galgame_asset_metadata"); err != nil {
		t.Fatal(err)
	}
	addFile(t, adb, "unrelated-library", "owner")
	rows, err := s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, authorize)
	if err != nil || len(rows) != 1 || rows[0].ID != receipt[0].ID || rows[0].Path != "assets/Original.json" || rows[0].TranscriptStatus != "ready" || rows[0].SHA == nil || *rows[0].SHA != member.SHA {
		t.Fatal("metadata reconstruction scope mismatch", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_metadata") != 1 {
		t.Fatal("unrelated metadata created")
	}
}

func TestMetadataScanVerifiesWriteAndAccessBeforeCommit(t *testing.T) {
	s, db, _ := fixture(t)
	ctx := t.Context()
	p := mustCreate(t, s)
	item := uploadDocument(t, s, p, "Scan.json")
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET checksum_sha256='before' WHERE asset_id=?", item.ID); err != nil {
		t.Fatal(err)
	}
	denied := fault.New(401, "unauthorized", "synthetic")
	calls := 0
	result, err := s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, func(ctx context.Context) error {
		calls++
		if calls > 1 {
			return denied
		}
		return nil
	})
	if !errors.Is(err, denied) || result != nil || count(t, db, "SELECT count(*) FROM galgame_asset_metadata WHERE checksum_sha256='before'") != 1 {
		t.Errorf("late rejection returned %d rows, calls=%d, error=%v", len(result), calls, err)
	}
	if _, err := db.Exec("CREATE TRIGGER skip_scan BEFORE UPDATE ON galgame_asset_metadata BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if result, err := s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, context.Context.Err); err == nil || result != nil {
		t.Error("reported a successful scan without saving the inspection")
	}
	if _, err := db.Exec("DROP TRIGGER skip_scan"); err != nil {
		t.Fatal(err)
	}
	result, err = s.ScanMetadata(ctx, "owner", p.ID, mediatools.Tools{}, context.Context.Err)
	if err != nil || len(result) != 1 || result[0].SHA == nil || item.SHA == nil || *result[0].SHA != *item.SHA {
		t.Fatalf("retry: %v %+v", err, result)
	}
}
