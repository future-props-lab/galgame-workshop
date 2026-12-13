package httpapi

import (
	"net/http"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
)

func (a Projects) installAssetEdits(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /v1/galgame-workshop/projects/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		expected, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil || expected < 0 {
			return fault.New(422, "validation_error", "需要有效的项目修订版本")
		}
		err = a.Store.DeleteProject(r.Context(), p.OwnerID, r.PathValue("project"), expected, p.Refresh)
		return projecthttp.WriteDeletion(w, r, p, err)
	}))
	const base = "/v1/galgame-workshop/projects/{project}/assets/{asset}"
	mux.HandleFunc("PATCH "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body assetmeta.Edit
		if err := input(w, r, "GalgameProjectAssetPatchIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.PatchAsset(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("asset"), body, p.Refresh)
		raw, err := projectResponse("GalgameProjectAssetOut", out, err)
		return projecthttp.WriteEdit(w, r, p, raw, err)
	}))
	mux.HandleFunc("DELETE "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		expected, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil || expected < 0 {
			return fault.New(422, "validation_error", "需要有效的素材修订版本")
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		err = a.Store.DeleteAsset(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("asset"), expected, p.Refresh)
		return projecthttp.WriteDeletion(w, r, p, err)
	}))
}
