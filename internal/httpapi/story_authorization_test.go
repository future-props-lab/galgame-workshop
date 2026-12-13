package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

func TestStoryWriteAndReplayRecheckAfterDatabaseWait(t *testing.T) {
	a := &creationAuthority{}
	f := startProjectHTTP(t, a, nil)
	const base = "/v1/galgame-workshop/projects"
	w := f.call("POST", base, `{"title":"Scoped"}`)
	var p storage.Project
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.ID == "" {
		t.Fatal("create", w.Code)
	}
	change := func() *httptest.ResponseRecorder {
		return f.call("POST", base+"/"+p.ID+"/story/operations", `{"expected_revision":0,"request_id":"once","operations":[{"entity":"variable","action":"insert","id":"flag","value":{"name":"Synthetic flag","type":"boolean","defaultValue":false}}]}`)
	}
	for _, revision := range []int64{0, 1} {
		// Block the first save and then the saved receipt read after the HTTP checks.
		conn, err := f.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		before := f.db.Stats().WaitCount
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- change() }()
		limit := time.Now().Add(5 * time.Second)
		for f.db.Stats().WaitCount == before {
			if time.Now().After(limit) {
				conn.Close()
				t.Fatal("expected SQLite wait", (<-done).Code)
			}
			time.Sleep(time.Millisecond)
		}
		a.rejectAt.Store(1)
		conn.Close()
		denied := <-done
		a.rejectAt.Store(0)
		current, err := f.store.Story(t.Context(), "owner", p.ID)
		if denied.Code != 401 || strings.Contains(denied.Body.String(), "Synthetic flag") || err != nil || current.Revision != revision {
			t.Errorf("expected denial at revision %d, got status=%d revision=%d err=%v", revision, denied.Code, current.Revision, err)
		}
		if ok := change(); ok.Code != 200 || !strings.Contains(ok.Body.String(), "Synthetic flag") {
			t.Fatal("authorized retry", ok.Code)
		}
	}
}
