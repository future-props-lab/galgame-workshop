package httpapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

func TestSnapshotRestartCleanupKeepsUnrecognizedAndForeignSpools(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	for _, item := range []struct {
		name, purpose string
		remove        bool
	}{
		{"galgame-snapshot-export-owned", "galgame-snapshot-export", true},
		{"galgame-snapshot-export-foreign", "other-provider", false},
		{"galgame-snapshot-export-unmarked", "", false},
		{"galgame-upload-owned", "galgame-upload-input", true},
		{"unrecognized-owned", "galgame-snapshot-export", false},
	} {
		dir := filepath.Join(root, item.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if item.purpose != "" {
			if err := privatefile.JSON(filepath.Join(dir, "owner.json"), map[string]any{"schema_version": 1, "purpose": item.purpose}); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "snapshot.zip"), []byte("generated incomplete"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RecoverInputSpoolsExclusive(root); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 3 {
		t.Fatal("unexpected cleanup", err, len(entries))
	}
	for _, entry := range entries {
		if entry.Name() == "galgame-snapshot-export-owned" || entry.Name() == "galgame-upload-owned" {
			t.Fatal("known abandoned spool survived")
		}
	}
}
