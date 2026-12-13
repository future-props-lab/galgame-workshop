package httpapi

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/core-client"
)

type creationAuthority struct {
	authority
	calls         atomic.Int32
	rejectAt      atomic.Int32
	unavailableAt atomic.Int32
}

func (a *creationAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	n := a.calls.Add(1)
	if at := a.unavailableAt.Load(); at > 0 && n >= at {
		return client.Session{}, &client.Error{Status: 503, Code: "unavailable"}
	}
	if reject := a.rejectAt.Load(); reject > 0 && n >= reject {
		return client.Session{}, &client.Error{Status: 401, Code: "unauthorized"}
	}
	return a.authority.Introspect(ctx, token)
}

func TestProjectCreationRechecksAuthority(t *testing.T) {
	for _, key := range []string{"retry", ""} {
		for _, wait := range []bool{true, false} {
			name := "before commit"
			if wait {
				name = "waiting for database"
			}
			t.Run(name+"/"+key, func(t *testing.T) {
				a := &creationAuthority{}
				f := startProjectHTTP(t, a, nil)
				f.operationID = key
				a.calls.Store(0)
				create := func() int {
					return f.call("POST", "/v1/galgame-workshop/projects", map[string]string{"title": "Scoped"}).Code
				}
				var status int
				if wait {
					conn, err := f.db.Conn(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					defer conn.Close()
					before := f.db.Stats().WaitCount
					done := make(chan int, 1)
					go func() { done <- create() }()
					limit := time.Now().Add(5 * time.Second)
					for f.db.Stats().WaitCount == before {
						if time.Now().After(limit) {
							conn.Close()
							t.Fatalf("create did not wait for SQLite: %d", <-done)
						}
						time.Sleep(time.Millisecond)
					}
					a.rejectAt.Store(1)
					conn.Close()
					status = <-done
				} else {
					// Host authentication, write authorization, then final precommit check.
					a.rejectAt.Store(3)
					status = create()
				}
				list, err := f.store.List(t.Context(), "owner")
				if err != nil || len(list) != 0 || status != 401 {
					t.Fatalf("revoked create: status=%d visible projects=%d err=%v", status, len(list), err)
				}
				a.rejectAt.Store(0)
				if status := create(); status != 200 {
					t.Fatal("authorized retry", status)
				}
				if key != "" {
					a.rejectAt.Store(2)
					a.calls.Store(0)
					w := f.call("POST", "/v1/galgame-workshop/projects", map[string]string{"title": "Scoped"})
					if w.Code != 401 || strings.Contains(w.Body.String(), "Scoped") {
						t.Fatal("revoked receipt read", w.Code)
					}
				}
			})
		}
	}
}

func TestCreationAcknowledgesCommitButRechecksSavedResult(t *testing.T) {
	for _, key := range []string{"", "retry"} {
		t.Run("request="+key, func(t *testing.T) {
			a := &creationAuthority{}
			f := startProjectHTTP(t, a, nil)
			f.operationID = key
			const path = "/v1/galgame-workshop/projects"
			const body = `{"title":"Scoped"}`
			// Host, write admission and final transaction check are available.
			// A later Core outage must not turn a committed create into a failed POST.
			a.calls.Store(0)
			a.unavailableAt.Store(4)
			w := f.call("POST", path, body)
			list, err := f.store.List(t.Context(), "owner")
			if err != nil || len(list) != 1 || w.Code != 200 || !strings.Contains(w.Body.String(), list[0].ID) || w.Header().Get("X-FPL-Operation-ID") != key {
				t.Fatalf("create status=%d saved=%d err=%v", w.Code, len(list), err)
			}
			if key != "" {
				// The third check on a replay follows the stored result lookup.
				a.calls.Store(0)
				a.unavailableAt.Store(3)
				replay := f.call("POST", path, body)
				if replay.Code != 503 || strings.Contains(replay.Body.String(), "Scoped") || strings.Contains(replay.Body.String(), list[0].ID) {
					t.Fatalf("unconfirmed receipt read status=%d", replay.Code)
				}
			}
		})
	}
}
