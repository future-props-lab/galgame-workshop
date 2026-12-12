package storage

import (
	"context"
	"errors"
	"testing"
)

func TestSnapshotImportRechecksAuthorityInsideDecisionTransaction(t *testing.T) {
	ctx := t.Context()
	s, db, adb := fixture(t)
	archive, digest, staging := portableSnapshot(t)
	// The fixture has one project connection and no competing workers. Simulate
	// revocation while waiting for the writer, observable only after acquisition.
	revoked := errors.New("permission revoked")
	fresh := func(context.Context) error {
		if db.Stats().InUse != 0 {
			return revoked
		}
		return nil
	}
	if _, err := s.ImportSnapshot(ctx, "owner", digest, archive, staging, noSnapshotModel, fresh); !errors.Is(err, revoked) {
		t.Fatalf("import decision: %v", err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_snapshot_import_batches WHERE state='discarded'") != 1 || count(t, adb, "SELECT count(*) FROM asset_galgame_archive_batches WHERE state='aborted'") != 1 {
		t.Fatal("revoked import left a pending batch")
	}
	if err := s.RecoverSnapshotsExclusive(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 0 || count(t, adb, "SELECT count(*) FROM visual_assets") != 0 {
		t.Fatal("revoked import published a project or originals")
	}
	if _, err := s.ImportSnapshot(ctx, "owner", digest, archive, staging, noSnapshotModel, snapshotAuthorized); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM galgame_workshop_projects") != 1 || count(t, adb, "SELECT count(*) FROM visual_assets") != 1 {
		t.Fatal("authorized retry did not publish one complete copy")
	}
}
