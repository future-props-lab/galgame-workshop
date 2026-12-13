package httpapi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/core-client"
)

type folderAuthority struct {
	authority
	calls         int
	duringRefresh func()
}

func (a *folderAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	a.calls++
	if a.calls == 2 && a.duringRefresh != nil {
		a.duringRefresh()
	}
	return a.authority.Introspect(ctx, token)
}

func TestProjectDirectoryChangedDuringRefresh(t *testing.T) {
	auth := &folderAuthority{}
	app := startProjectHTTP(t, auth, nil)
	project, err := app.store.Create(t.Context(), "owner", "", "Story", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/galgame-workshop/projects/" + project.ID + "/open-folder"
	if w := app.call("POST", path, nil); w.Code != 200 || app.openedFolder == "" {
		t.Fatal("prepare project folder", w.Code)
	}
	folder := app.openedFolder
	app.openedFolder = ""
	check := func(status int, change func()) {
		t.Helper()
		auth.calls, auth.duringRefresh = 0, change
		w := app.call("POST", path, nil)
		if w.Code != status || app.openedFolder != "" || strings.Contains(w.Body.String(), app.root) ||
			(status == 409 && !strings.Contains(w.Body.String(), "project_folder_missing")) {
			t.Fatalf("status %d, want %d, native opener called %t", w.Code, status, app.openedFolder != "")
		}
	}
	check(401, func() { auth.Revoked = true })
	auth.Revoked = false
	check(409, func() {
		if err := os.Rename(folder, folder+"-original"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
	})
	// The leaf can still have the same identity if a parent becomes a link.
	check(409, func() {
		parent := filepath.Dir(folder)
		if err := os.Rename(parent, parent+"-original"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(parent+"-original", parent); err != nil {
			t.Fatal(err)
		}
	})
}
