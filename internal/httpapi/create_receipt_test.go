package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

func TestCreateProjectRequestHeaderAndDeletion(t *testing.T) {
	f := startProjectHTTP(t, &authority{}, nil)
	const path = "/v1/galgame-workshop/projects"
	create := func(key, title string, status int) storage.Project {
		t.Helper()
		f.operationID = key
		w := f.call("POST", path, map[string]string{"title": title})
		if w.Code != status {
			t.Fatalf("create: got %d want %d: %s", w.Code, status, w.Body)
		}
		if status != 200 {
			return storage.Project{}
		}
		var p storage.Project
		if json.Unmarshal(w.Body.Bytes(), &p) != nil || p.ID == "" {
			t.Fatalf("bad project: %s", w.Body)
		}
		return p
	}
	a := create("once", "Game", 200)
	if b := create("once", "Game", 200); b.ID != a.ID {
		t.Fatal("duplicate create made another project")
	}
	create("once", "Other", 409)
	create(strings.Repeat("x", 65), "Game", 422)
	create("  ", "Game", 422)
	if create("", "Game", 200).ID == create("", "Game", 200).ID {
		t.Fatal("missing header collapsed independent requests")
	}
	f.operationID = ""
	if w := f.call("DELETE", path+"/"+a.ID+"?expected_revision=0", nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	create("once", "Game", 410)
	create("once", "Other", 409)
	if got, err := f.store.List(t.Context(), "owner"); err != nil || len(got) != 2 {
		t.Fatalf("list after deletion and replay: count %d err %v", len(got), err)
	}
}
