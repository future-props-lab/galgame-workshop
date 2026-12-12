package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

func TestAssistantProjectReadsUseOwnerAndRejectWrites(t *testing.T) {
	mux := http.NewServeMux()

	auth := &authority{}
	fixture := startProjectHTTP(t, auth, nil)
	own, err := fixture.store.Create(t.Context(), "owner", "", "Needle", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := fixture.store.Create(t.Context(), "another", "", "Foreign", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	ownID, foreignID := own.ID, foreign.ID
	root := fixture.root
	(Projects{Store: fixture.store, Staging: fixture.staging}).Install(mux)

	peers := apphost.NewPeerRoutes(root)
	if err := InstallAssistantOperations(mux, peers); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:9363"
	host, err := apphost.New(apphost.Config{Origin: origin, CoreOrigin: "http://127.0.0.1:19310", Core: auth, SessionSecret: []byte(strings.Repeat("s", 32)), PeerRoutes: peers})
	if err != nil {
		t.Fatal(err)
	}
	handler := host.Handler(mux)
	var cookies []*http.Cookie
	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
			if strings.HasSuffix(cookie.Name, "_csrf") {
				req.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w
	}
	const path = "/v1/amadeus/operations"
	call("GET", path, "", 401)
	cookies = call("POST", "/v1/app/login", "{}", 200).Result().Cookies()
	cookies = call("POST", "/v1/app/session", `{"ticket":"synthetic-ticket","state":"`+cookies[0].Value+`"}`, 200).Result().Cookies()
	var catalog struct {
		Items []apphost.OperationDescriptor `json:"items"`
	}
	if err = json.Unmarshal(call("GET", path, "", 200).Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Items) != 2 {
		t.Fatalf("unexpected operation count: %d", len(catalog.Items))
	}
	for _, item := range catalog.Items {
		if item.Method != "GET" || item.Resource != "galgame" {
			t.Fatalf("unexpected capability %s", item.ID)
		}
	}
	check := func(operation, args string, want int, fragment string) {
		t.Helper()
		w := call("POST", path+"/read", `{"operation":"`+operation+`","arguments":`+args+`}`, want)
		if !strings.Contains(w.Body.String(), fragment) || strings.Contains(w.Body.String(), "Foreign") {
			t.Fatalf("unexpected %s result: %s", operation, w.Body.String())
		}
	}
	check("galgame.list_projects", "{}", 200, "Needle")
	check("galgame.list_projects", `{"query":{"query":"no-match"}}`, 422, "invalid_arguments")
	check("galgame.get_project", `{"path_params":{"project_id":"`+ownID+`"}}`, 200, "Needle")
	check("galgame.get_project", `{"path_params":{"project_id":"`+foreignID+`"}}`, 404, "not_found")
	check("galgame.list_projects", `{"query":{"owner_id":"another"}}`, 422, "invalid_arguments")
	check("galgame.list_projects", `{"body":{"title":"side effect"}}`, 422, "invalid_arguments")
	check("galgame.create_project", "{}", 422, "unsupported_tool")
	auth.Revoked = true
	call("GET", path, "", 401)
}
