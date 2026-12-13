package httpapi

import (
	"net/http"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

func (a Projects) installAssetCatalog(mux *http.ServeMux) {
	const base = "/v1/galgame-workshop/projects/{project}/assets"
	mux.HandleFunc("POST "+base+"/repair", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Expected int64  `json:"expectedStoryRevision"`
			StoryID  string `json:"storyAssetId"`
			FileID   string `json:"replacementFileId"`
		}
		if err := input(w, r, "GalgameMissingAssetRepairIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.RepairFile(r.Context(), p.OwnerID, r.PathValue("project"), body.StoryID, body.FileID, body.Expected, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("POST "+base+"/metadata-scan", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		out, err := a.Store.ScanMetadata(r.Context(), p.OwnerID, r.PathValue("project"), a.Tools, p.Refresh)
		raw, err := projectResponse("GalgameProjectAssetListOut", map[string]any{"items": out}, err)
		return projecthttp.WriteEdit(w, r, p, raw, err)
	}))
	mux.HandleFunc("GET "+base+"/overview", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Overview(r.Context(), p.OwnerID, r.PathValue("project"))
		raw, err := projectResponse("GalgameAssetOverviewOut", out, err)
		return projecthttp.WriteRead(w, r, p, raw, err)
	}))
	mux.HandleFunc("GET "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		if utf8.RuneCountInString(r.URL.Query().Get("query")) > 255 {
			return fault.New(422, "validation_error", "素材查询不能超过 255 个字符")
		}
		out, err := a.Store.Catalog(r.Context(), p.OwnerID, r.PathValue("project"), textutil.Trim(r.URL.Query().Get("query")))
		raw, err := projectResponse("GalgameProjectAssetListOut", map[string]any{"items": out}, err)
		return projecthttp.WriteRead(w, r, p, raw, err)
	}))
	mux.HandleFunc("POST "+base+"/import-preview", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		var body struct {
			Names    []string `json:"filenames"`
			Category string   `json:"category"`
		}
		if err := input(w, r, "GalgameAssetImportPreviewIn", &body); err != nil {
			return err
		}
		out, err := a.Store.ImportPreview(r.Context(), p.OwnerID, r.PathValue("project"), body.Category, body.Names)
		return projecthttp.WriteRead(w, r, p, map[string]any{"items": out}, err)
	}))
}
