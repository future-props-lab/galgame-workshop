package httpapi

import (
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
)

func (a Projects) installProjectDirectory(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/{project}/open-folder", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		return projecthttp.OpenFolder(w, r, p, a.Store.ProjectDirectory, a.Reveal)
	}))
}
