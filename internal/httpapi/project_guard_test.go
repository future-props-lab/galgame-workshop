package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

func TestProjectEditRevokedDuringWrite(t *testing.T) {
	for _, method := range []string{"PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			a := &creationAuthority{}
			f := startProjectHTTP(t, a, nil)
			const base = "/v1/galgame-workshop/projects"
			f.operationID = "guard-create"
			create := func() storage.Project {
				t.Helper()
				w := f.call("POST", base, `{"title":"Original"}`)
				var p storage.Project
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
					t.Fatal("create", w.Code)
				}
				return p
			}
			p := create()
			path := base + "/" + p.ID
			var body any = `{"expected_revision":0,"title":"Revised"}`
			if method == "DELETE" {
				path += "?expected_revision=0"
				body = nil
			}
			f.operationID = ""
			a.calls.Store(0)
			// Accept authentication and the first write check, then revoke.
			a.rejectAt.Store(3)
			w := f.call(method, path, body)
			if w.Code != 401 || strings.Contains(w.Body.String(), "Original") {
				t.Fatalf("revoked write status=%d checks=%d", w.Code, a.calls.Load())
			}
			current, err := f.store.Project(t.Context(), "owner", p.ID)
			if err != nil || current.Title != p.Title || current.Revision != 0 {
				t.Fatal("revoked write changed project", err)
			}
			a.rejectAt.Store(0)
			f.operationID = "guard-create"
			if replay := create(); replay.ID != p.ID {
				t.Fatal("lost creation receipt")
			}
			f.operationID = ""
			if w := f.call(method, path, body); w.Code != 200 {
				t.Fatal("authorized retry", w.Code)
			}
			if method == "DELETE" {
				f.operationID = "guard-create"
				w := f.call("POST", base, `{"title":"Original"}`)
				if w.Code != 410 || strings.Contains(w.Body.String(), "Original") {
					t.Fatal("deleted project replay", w.Code)
				}
			}
		})
	}
}
