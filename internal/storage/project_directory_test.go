package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectFolderRequiresOwnedLiveScopeAndRejectsSymlinkLayout(t *testing.T) {
	s, _, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	folder, err := s.ProjectDirectory(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"assets", "derived", "exports"} {
		info, err := os.Lstat(filepath.Join(folder, name))
		if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			t.Fatal("missing private project layout", name, err)
		}
	}
	if _, err := s.ProjectDirectory(ctx, "other", p.ID); err == nil {
		t.Fatal("foreign project directory exposed")
	}
	outside := t.TempDir()
	if err := os.Rename(folder, folder+"-retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, folder); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectDirectory(ctx, "owner", p.ID); err == nil {
		t.Fatal("symlinked project layout followed")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal("project layout created outside owned root", err)
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder+"-retained", folder); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec("UPDATE asset_reference_sets SET deleted=1 WHERE service_id='galgame' AND resource_id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectDirectory(ctx, "owner", p.ID); err == nil {
		t.Fatal("deleted resource scope exposed")
	}
}
