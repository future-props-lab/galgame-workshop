package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type authority struct{ Revoked bool }

type multipartInput struct {
	Body []byte
	MIME string
}

func multipartUpload(t *testing.T, batch bool, names, bodies []string, category string) multipartInput {
	t.Helper()
	var raw bytes.Buffer
	writer := multipart.NewWriter(&raw)
	if category != "" {
		if err := writer.WriteField("category", category); err != nil {
			t.Fatal(err)
		}
	}
	field := "upload"
	if batch {
		field = "uploads"
	}
	for i, name := range names {
		part, err := writer.CreateFormFile(field, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(bodies[i])); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return multipartInput{raw.Bytes(), writer.FormDataContentType()}
}

func (*authority) ApplicationID() string { return "dsh-galgame-workshop" }
func (*authority) Exchange(context.Context, string) (client.Credentials, error) {
	return client.Credentials{Token: "synthetic-session"}, nil
}
func (*authority) Revoke(context.Context, string) error { return nil }
func (a *authority) Introspect(context.Context, string) (client.Session, error) {
	if a.Revoked {
		return client.Session{}, &client.Error{Status: 401}
	}
	hash := sha256.Sum256([]byte("synthetic-session"))
	return client.Session{ID: hex.EncodeToString(hash[:]), Account: protocol.Account{ID: "owner", Role: "user", Active: true}, Expires: time.Now().Add(time.Hour).Unix()}, nil
}

type projectHTTP struct {
	root, staging, openedFolder string
	csrf, operationID           string
	db, adb                     *sql.DB
	store                       *storage.Store
	call                        func(string, string, any) *httptest.ResponseRecorder
}

func startProjectHTTP(t *testing.T, auth apphost.Authority, aliases map[string]string) *projectHTTP {
	t.Helper()
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "galgame")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	adb, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adb.Close() })
	files, err := assets.New(ctx, adb, filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.New(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	staging := filepath.Join(root, "staging")
	if err := os.Mkdir(staging, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := &projectHTTP{root: root, staging: staging, db: db, adb: adb, store: store}
	(Projects{Store: store, Staging: staging, Reveal: func(_ context.Context, path string) error { fixture.openedFolder = path; return nil }}).Install(mux)
	host, err := apphost.New(apphost.Config{OwnerAliases: aliases, Origin: "http://127.0.0.1:9363", CoreOrigin: "http://127.0.0.1:19310", Core: auth, SessionSecret: []byte(strings.Repeat("s", 32))})
	if err != nil {
		t.Fatal(err)
	}
	handler := host.Handler(mux)
	cookies := []*http.Cookie{}
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		var raw []byte
		contentType := "application/json"
		if text, ok := body.(string); ok {
			raw = []byte(text)
		} else if form, ok := body.(multipartInput); ok {
			raw = form.Body
			contentType = form.MIME
		} else if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:9363"+path, strings.NewReader(string(raw)))
		r.Header.Set("Origin", "http://127.0.0.1:9363")
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("X-CSRF-Token", fixture.csrf)
		if fixture.operationID != "" {
			r.Header.Set("X-FPL-Operation-ID", fixture.operationID)
		}
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const base = "/v1/galgame-workshop/projects"
	if w := call("GET", base, nil); w.Code != 401 {
		t.Fatal("anonymous read", w.Code)
	}
	login := call("POST", "/v1/app/login", `{}`)
	state := login.Result().Cookies()[0]
	cookies = append(cookies, state)
	session := call("POST", "/v1/app/session", map[string]any{"ticket": "synthetic-ticket", "state": state.Value})
	if session.Code != 200 {
		t.Fatal("login", session.Code, session.Body.String())
	}
	for _, cookie := range session.Result().Cookies() {
		if cookie.MaxAge >= 0 {
			cookies = append(cookies, cookie)
		}
		if strings.HasSuffix(cookie.Name, "_csrf") {
			fixture.csrf = cookie.Value
		}
	}
	fixture.call = call
	return fixture
}

func TestGalgameHTTPUsesCurrentCoreAuthorityAndOwnedStoryTransactions(t *testing.T) {
	ctx := context.Background()
	auth := &authority{}
	fixture := startProjectHTTP(t, auth, nil)
	call, root, staging, db, adb := fixture.call, fixture.root, fixture.staging, fixture.db, fixture.adb
	const base = "/v1/galgame-workshop/projects"
	savedCSRF := fixture.csrf
	fixture.csrf = ""
	if w := call("POST", base, `{"title":"Denied"}`); w.Code != 403 {
		t.Fatal("CSRF mutation", w.Code)
	}
	fixture.csrf = savedCSRF
	created := call("POST", base, `{"title":"　Generated project　","ignored_source_field":true}`)
	if created.Code != 200 {
		t.Fatal("create", created.Code, created.Body.String())
	}
	var p storage.Project
	if err := json.Unmarshal(created.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	path := base + "/" + p.ID
	opened := call("POST", path+"/open-folder", `{}`)
	if opened.Code != 200 || opened.Body.String() != "{\"opened\":true}\n" || fixture.openedFolder == "" || strings.Contains(opened.Body.String(), root) {
		t.Fatal("owned folder reveal", opened.Code, opened.Body.String())
	}
	beforeFolder := fixture.openedFolder
	if missing := call("POST", base+"/00000000-0000-4000-8000-000000000000/open-folder", `{}`); missing.Code != 404 || fixture.openedFolder != beforeFolder {
		t.Fatal("missing project invoked native opener", missing.Code)
	}
	archiveResponse := call("GET", path+"/snapshot", nil)
	if archiveResponse.Code != 200 || archiveResponse.Header().Get("Content-Type") != "application/zip" || archiveResponse.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("snapshot download", archiveResponse.Code, archiveResponse.Body.String())
	}
	portable, err := projectarchive.Open(ctx, bytes.NewReader(archiveResponse.Body.Bytes()), int64(archiveResponse.Body.Len()), "galgame-workshop", projectarchive.DefaultLimits())
	if err != nil || len(portable.Manifest.Assets) != 0 || !strings.Contains(string(portable.Project), `"title":"Generated project"`) {
		t.Fatal("empty project archive", err)
	}
	if entries, err := os.ReadDir(staging); err != nil || len(entries) != 0 {
		t.Fatal("snapshot temporary files retained", err)
	}
	if _, err := adb.Exec("INSERT INTO visual_assets(id,owner_user_id,galgame_project_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('catalog-original','owner',?,'fixture.wav','Scoped original','fixture',2,'audio','audio/wav',3,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES('catalog-original',?,'other','assets/Straße.wav','auto','ready',0,'[{"speaker":"Generated","start_ms":0,"end_ms":500,"text":"Synthetic","future_field":true}]','2026-01-01 00:00:00')`, p.ID); err != nil {
		t.Fatal(err)
	}
	catalog := call("GET", path+"/assets?query=ScOpEd", nil)
	if catalog.Code != 200 || !strings.Contains(catalog.Body.String(), `"startMs":0`) || strings.Contains(catalog.Body.String(), "future_field") || strings.Contains(catalog.Body.String(), "storage_key") {
		t.Fatal("catalog projection", catalog.Code, catalog.Body.String())
	}
	previewNames := call("POST", path+"/assets/import-preview", `{"category":"other","filenames":["Straße.wav","strasse.wav"]}`)
	if previewNames.Code != 200 || !strings.Contains(previewNames.Body.String(), "Straße-2.wav") || !strings.Contains(previewNames.Body.String(), "strasse-3.wav") {
		t.Fatal("name preview", previewNames.Code, previewNames.Body.String())
	}
	if w := call("GET", path+"/assets?query="+strings.Repeat("a", 256), nil); w.Code != 422 {
		t.Fatal("catalog query bounds", w.Code)
	}
	batchUpload := call("POST", path+"/assets/batch", multipartUpload(t, true, []string{"folder/Generated.json", "Generated.json"}, []string{`{"generated":1}`, `{"generated":2}`}, "other"))
	if batchUpload.Code != 200 {
		t.Fatal("native batch upload", batchUpload.Code, batchUpload.Body.String())
	}
	var uploaded struct {
		Items []storage.CatalogAsset `json:"items"`
		Plans []map[string]any       `json:"importItems"`
	}
	if err := json.Unmarshal(batchUpload.Body.Bytes(), &uploaded); err != nil || len(uploaded.Items) != 2 || uploaded.Items[0].Path != "assets/Generated.json" || uploaded.Items[1].Path != "assets/Generated-2.json" || uploaded.Plans[0]["originalName"] != "folder/Generated.json" {
		t.Fatal("batch names or metadata", err)
	}
	single := call("POST", path+"/assets", multipartUpload(t, false, []string{"Single.json"}, []string{`{"single":true}`}, ""))
	if single.Code != 200 || !strings.Contains(single.Body.String(), `"virtualPath":"assets/Single.json"`) {
		t.Fatal("single project upload", single.Code, single.Body.String())
	}
	failed := call("POST", path+"/assets/batch", multipartUpload(t, true, []string{"Unpublished.json", "Invalid.json"}, []string{`{"generated":true}`, `{"broken":}`}, "other"))
	if failed.Code != 422 {
		t.Fatal("invalid batch response", failed.Code, failed.Body.String())
	}
	var invalid int
	if err := adb.QueryRow("SELECT count(*) FROM visual_assets WHERE display_name IN ('Unpublished','Invalid')").Scan(&invalid); err != nil || invalid != 0 {
		t.Fatal("failed HTTP batch published part of its files", err)
	}
	if entries, err := os.ReadDir(staging); err != nil || len(entries) != 0 {
		t.Fatal("HTTP upload inputs were not removed", err)
	}
	doc := document.Default()
	doc.Value["characters"] = []any{map[string]any{"id": "actor", "name": "Generated actor", "expressions": []any{}}}
	doc.Value["chapters"].([]any)[0].(map[string]any)["fragments"].([]any)[0].(map[string]any)["blocks"] = []any{map[string]any{"id": "spoken", "type": "dialogue", "characterId": "actor", "text": "Original"}, map[string]any{"id": "stage", "type": "showCharacter", "characterId": "actor"}}
	put := call("PUT", path+"/story", map[string]any{"expected_revision": 0, "document": doc.Value})
	if put.Code != 200 {
		t.Fatal("save", put.Code, put.Body.String())
	}
	operations := `{"expected_revision":1,"request_id":"once","operations":[{"entity":"variable","action":"insert","id":"flag","value":{"name":"Generated flag","type":"boolean","defaultValue":false}}]}`
	first := call("POST", path+"/story/operations", operations)
	if first.Code != 200 {
		t.Fatal("operations", first.Code, first.Body.String())
	}
	second := call("POST", path+"/story/operations", operations)
	if second.Code != 200 || second.Body.String() != first.Body.String() {
		t.Fatal("lost acknowledgement replay", second.Code)
	}
	if w := call("PUT", path+"/story", map[string]any{"expected_revision": 0, "document": doc.Value}); w.Code != 409 || !strings.Contains(w.Body.String(), "current_revision") {
		t.Fatal("conflict response", w.Code, w.Body.String())
	}
	dialogue := call("PATCH", path+"/story/dialogue", `{"expected_revision":2,"fragmentId":"main","blockId":"spoken","text":"Generated edit"}`)
	if dialogue.Code != 200 || !strings.Contains(dialogue.Body.String(), `"block"`) || strings.Contains(dialogue.Body.String(), `"document"`) {
		t.Fatal("dialogue response", dialogue.Code, dialogue.Body.String())
	}
	stage := call("PATCH", path+"/story/stage-expression", `{"expected_revision":3,"fragmentId":"main","blockId":"stage","characterId":"actor","expressionId":null}`)
	if stage.Code != 200 {
		t.Fatal("stage edit", stage.Code, stage.Body.String())
	}
	edits := call("PATCH", path+"/story/edits", `{"expected_revision":4,"edits":[{"type":"dialogue","fragmentId":"main","blockId":"spoken","text":"Batch text"}]}`)
	if edits.Code != 200 {
		t.Fatal("batch edit", edits.Code, edits.Body.String())
	}
	for _, route := range []string{base, path, path + "/story", path + "/story/snapshots", path + "/story/report", path + "/assets/package-manifest"} {
		if w := call("GET", route, nil); w.Code != 200 {
			t.Fatal("read", route, w.Code, w.Body.String())
		}
	}
	if w := call("POST", path+"/story/snapshots/missing/restore", `{"expectedStoryRevision":5}`); w.Code != 404 {
		t.Fatal("snapshot scope", w.Code, w.Body.String())
	}
	complete := call("PATCH", path, `{"expected_revision":0,"status":"completed"}`)
	if complete.Code != 200 || !strings.Contains(complete.Body.String(), `"completed"`) {
		t.Fatal("complete", complete.Code, complete.Body.String())
	}
	auth.Revoked = true
	if w := call("GET", path+"/story", nil); w.Code != 401 {
		t.Fatal("revoked Core account read", w.Code)
	}
	if w := call("PATCH", path, `{"expected_revision":1,"title":"Denied"}`); w.Code != 401 {
		t.Fatal("revoked Core account write", w.Code)
	}
}
