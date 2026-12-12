package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
)

type certificationAuthority struct {
	authority
	admin    bool
	revokeAt int
}

func (a *certificationAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	if a.revokeAt > 0 {
		a.revokeAt--
		a.Revoked = a.revokeAt == 0
	}
	session, err := a.authority.Introspect(ctx, token)
	session.Kind, session.Audience = "browser", a.ApplicationID()
	if a.admin {
		session.Account.Role = "admin"
	}
	return session, err
}

func (*certificationAuthority) Directory(_ context.Context, canonical string, _, _ []string) (client.Directory, error) {
	return client.Directory{Caller: client.DirectoryCaller{DirectoryAccount: client.DirectoryAccount{ID: canonical, Active: true}}}, nil
}

func TestProjectCertificationHTTP(t *testing.T) {
	ctx := context.Background()
	auth := &certificationAuthority{}
	app := startProjectHTTP(t, auth, map[string]string{"owner": "legacy-owner"})
	own, err := app.store.Create(ctx, "legacy-owner", "", "Story", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.store.Create(ctx, "other", "", "Private", context.Context.Err)
	if err != nil {
		t.Fatal(err)
	}

	const prefix = "/v1/account/project-certification/galgame/"
	const mark = `{"is_official":true,"expected_revision":0}`
	const clear = `{"is_official":false,"expected_revision":1}`
	path := prefix + own.ID
	patch := func(route, body string, status int) string {
		t.Helper()
		w := app.call("PATCH", route, body)
		if w.Code != status {
			t.Fatalf("PATCH %s got %d, want %d: %s", route, w.Code, status, w.Body.String())
		}
		if status == 200 && w.Header().Get("X-FPL-Operation-ID") != app.operationID {
			t.Fatal("operation ID not echoed")
		}
		return w.Body.String()
	}
	check := func(official bool, revision int64, events int) {
		t.Helper()
		var count int
		if err := app.db.QueryRow("SELECT count(*) FROM project_certification_events").Scan(&count); err != nil || count != events {
			t.Fatalf("unexpected events: %d %v", count, err)
		}
		var flag bool
		var projectRevision, storyRevision int64
		var status string
		if err := app.db.QueryRow(`SELECT p.is_official,p.revision,p.status,d.revision
            FROM galgame_workshop_projects p JOIN galgame_story_documents d ON d.project_id=p.id WHERE p.id=?`, own.ID).Scan(&flag, &projectRevision, &status, &storyRevision); err != nil || flag != official || projectRevision != revision || status != "draft" || storyRevision != 0 {
			t.Fatalf("unexpected persisted project: %v %d %s %d %v", flag, projectRevision, status, storyRevision, err)
		}
	}
	app.operationID = "mark"
	patch(path, mark, 403)
	auth.admin = true
	bad := patch(prefix+other.ID, mark, 404)
	if strings.Contains(bad, other.Title) {
		t.Fatal("foreign project leaked")
	}
	patch("/v1/account/project-certification/visual/"+own.ID, mark, 404)
	patch(path, `{"is_official":true,"expected_revision":0,"owner_user_id":"other"}`, 422)
	// After host and handler authentication, revoke either on transaction
	// entry or after the project UPDATE but before recording the event.
	for _, attempt := range []int{3, 4} {
		auth.revokeAt = attempt
		patch(path, mark, 401)
		auth.Revoked = false
		check(false, 0, 0)
	}

	first := patch(path, mark, 200)
	var result pc.Result
	if err := json.Unmarshal([]byte(first), &result); err != nil || result != (pc.Result{ID: own.ID, IsOfficial: true, Revision: 1}) {
		t.Fatalf("wrong result: %s", first)
	}
	if retry := patch(path, mark, 200); retry != first {
		t.Fatal("lost-response retry changed result")
	}
	patch(path, clear, 409)
	app.operationID = "clear"
	patch(path, mark, 409)
	check(true, 1, 1)
	var recorded int
	if err := app.db.QueryRow(`SELECT count(*) FROM project_certification_events
        WHERE owner_user_id='legacy-owner' AND actor_account_id='owner' AND kind='galgame' AND project_id=?
        AND before_official=0 AND after_official=1 AND expected_revision=0 AND result_revision=1 AND request_id='mark'`, own.ID).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("missing audit attribution: %d %v", recorded, err)
	}
	if _, err := app.db.Exec(`CREATE TRIGGER reject_event BEFORE INSERT ON project_certification_events
        BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	patch(path, clear, 500)
	check(true, 1, 1)
	if _, err := app.db.Exec("DROP TRIGGER reject_event"); err != nil {
		t.Fatal(err)
	}
	patch(path, clear, 200)
	app.operationID = "mark"
	patch(path, mark, 409)
	check(false, 2, 2)

	// Independent clients can submit against the same project revision.
	// Exactly one request may advance it, even without an explicit request ID.
	app.operationID = ""
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			responses <- app.call("PATCH", path, `{"is_official":true,"expected_revision":2}`)
		}()
	}
	statuses := map[int]int{}
	for range 2 {
		response := <-responses
		if response.Header().Get("X-FPL-Operation-ID") == "" {
			t.Error("missing server-generated operation ID")
		}
		statuses[response.Code]++
	}
	if statuses[200] != 1 || statuses[409] != 1 {
		t.Fatalf("concurrent certification: %v", statuses)
	}
	check(true, 3, 3)
}
