package schema

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func TestCertificationUpgradePreservesLegacyReceipts(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := privatefile.JSON(filepath.Join(root, "go-owner.json"), map[string]any{
		"schema_version": 1, "application_id": "dsh-galgame-workshop", "runtime": "go", "instance": "synthetic-certification-upgrade",
	}); err != nil {
		t.Fatal(err)
	}

	for service, migrations := range Registries() {
		dir := filepath.Join(root, service)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		db, err := sqlite.Create(ctx, filepath.Join(dir, "service.db"))
		if err != nil {
			t.Fatal(err)
		}
		if service == "galgame" {
			// Use the deployed history through native dispatch, before certification.
			for index, migration := range migrations {
				if migration.ID == "0011_galgame_project_certification_events" {
					migrations = migrations[:index]
					break
				}
			}
		}
		if err := sqlite.Apply(ctx, db, service, migrations); err != nil {
			t.Fatal(err)
		}
		if service == "galgame" {
			if _, err := db.Exec(`INSERT INTO galgame_certification_receipts
                (owner_user_id,id,fingerprint,result,authority,audit_event_id,audit_proof,created_at) VALUES
                ('owner','pending','previous','{}','pending-authority',NULL,NULL,'2026-01-01'),
                ('owner','delivered','previous','{}',NULL,'event','previous-proof','2026-01-01')`); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if db, err := Open(ctx, root, "galgame"); err == nil {
		db.Close()
		t.Fatal("normal startup accepted an unupgraded project database")
	}
	if err := Upgrade(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, root, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var preserved, events int
	err = db.QueryRow(`SELECT count(*), (SELECT count(*) FROM project_certification_events)
        FROM galgame_certification_receipts WHERE owner_user_id='owner' AND (
        (id='pending' AND authority='pending-authority' AND audit_event_id IS NULL AND audit_proof IS NULL) OR
        (id='delivered' AND authority IS NULL AND audit_event_id='event' AND audit_proof='previous-proof'))`).Scan(&preserved, &events)
	if err != nil || preserved != 2 || events != 0 {
		t.Fatalf("legacy receipts %d, business events %d: %v", preserved, events, err)
	}
}
