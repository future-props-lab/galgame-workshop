package httpapi

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"net/http"
	"strconv"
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
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		if err := a.Store.DeleteProject(r.Context(), p.OwnerID, r.PathValue("project"), expected); err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]bool{"deleted": true})
		return nil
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
		out, err := a.Store.PatchAsset(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("asset"), body)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		raw, err = contracts.Project("GalgameProjectAssetOut", raw)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, json.RawMessage(raw))
		return nil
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
		if err := a.Store.DeleteAsset(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("asset"), expected); err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]bool{"deleted": true})
		return nil
	}))
}
