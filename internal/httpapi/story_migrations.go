package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"net/http"
)

func (a Projects) installStoryMigrations(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/galgame-workshop/story-migrations/status", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.MigrationStatus(r.Context(), p.OwnerID)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("POST /v1/galgame-workshop/story-migrations/run", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Limit int `json:"limit"`
		}
		if err := input(w, r, "GalgameStoryMigrationRunIn", &body); err != nil {
			return err
		}
		out, err := a.Store.MigrateStories(r.Context(), p.OwnerID, body.Limit, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
