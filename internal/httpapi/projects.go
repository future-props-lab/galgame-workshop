package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/annotation"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

type Projects struct {
	Store          *storage.Store
	Staging        string
	Tools          mediatools.Tools
	MaxUploadBytes int64
	Models         ModelCatalog
	Renderer       *video.Renderer
	Reveal         func(context.Context, string) error
	Annotation     *annotation.Client
}

func handle(next func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := next(w, r); err != nil {
			var inUse *storage.AssetUseError
			if errors.As(err, &inUse) {
				p, accessErr := principal(r, true)
				if accessErr == nil {
					accessErr = p.Refresh(r.Context())
				}
				if accessErr != nil {
					fault.WriteProblem(w, r, accessErr)
					return
				}
				jsonio.Write(w, 409, map[string]any{"detail": map[string]any{"code": "asset_in_use", "message": inUse.Message, "references": inUse.References}})
				return
			}
			var notReady *storage.NotReady
			if errors.As(err, &notReady) {
				jsonio.Write(w, 422, map[string]any{"detail": map[string]any{"code": "story_not_ready", "message": notReady.Error(), "report": notReady.Report}})
				return
			}
			fault.WriteProblem(w, r, err)
		}
	}
}
func principal(r *http.Request, writing bool) (apphost.Principal, error) {
	p, err := apphost.Current(r.Context())
	if err != nil {
		return p, err
	}
	if !slices.Contains(p.Actor.Scopes, "studio:private_read") || (writing && !slices.Contains(p.Actor.Scopes, "studio:write")) {
		return p, fault.New(403, "forbidden", "当前授权不能操作此剧情")
	}
	return p, nil
}
func input(w http.ResponseWriter, r *http.Request, name string, out any) error {
	raw, err := jsonio.Decode[json.RawMessage](w, r, 17<<20)
	if err != nil {
		return err
	}
	normalized, err := document.NormalizeInput(name, raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(normalized, out); err != nil {
		return fault.New(422, "validation_error", "请求数值或字段超出有效范围")
	}
	return nil
}

// Keep generated output projection independent of read and write policy.
func projectResponse(model string, value any, operationErr error) (json.RawMessage, error) {
	if operationErr != nil {
		return nil, operationErr
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	out, err := contracts.Project(model, raw)
	if err != nil {
		// The request was already accepted. Never report an invalid response as
		// a client input rejection, which could prompt a second submission.
		return nil, fault.New(500, "internal_error", "返回内容暂时无法读取")
	}
	return out, nil
}

func (a Projects) Install(mux *http.ServeMux) {
	pc.Handler{Kind: "galgame", Apply: a.Store.CertifyProject}.Install(mux)
	a.installImport(mux)
	a.installAssetCatalog(mux)
	a.installUploads(mux)
	a.installTranscripts(mux)
	a.installAssetEdits(mux)
	a.installASRSettings(mux)
	a.installSnapshotExport(mux)
	a.installSnapshotImport(mux)
	a.installVideoPreviews(mux)
	a.installStoryMigrations(mux)
	a.installProjectDirectory(mux)
	a.installAnnotation(mux)
	const base = "/v1/galgame-workshop/projects"
	mux.HandleFunc("GET "+base+"/{project}/story/portrait-upgrade", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.PortraitPreview(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
	mux.HandleFunc("POST "+base+"/{project}/story/portrait-upgrade", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Expected jsonio.Integer64 `json:"expectedStoryRevision"`
		}
		if err := input(w, r, "GalgamePortraitUpgradeApplyIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.UpgradePortraits(r.Context(), p.OwnerID, r.PathValue("project"), int64(body.Expected), p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("GET "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		items, err := a.Store.List(r.Context(), p.OwnerID)
		return projecthttp.WriteRead(w, r, p, map[string]any{"items": items}, err)
	}))
	mux.HandleFunc("POST "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Title string `json:"title"`
		}
		if err := input(w, r, "GalgameWorkshopProjectCreateIn", &body); err != nil {
			return err
		}
		request, err := operations.ProjectRequestID(r.Header)
		if err != nil {
			return err
		}
		out, err := a.Store.Create(r.Context(), p.OwnerID, request, body.Title, p.Refresh)
		if err == nil && request != "" {
			w.Header().Set("X-FPL-Operation-ID", request)
		}
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Project(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
	mux.HandleFunc("PATCH "+base+"/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Expected jsonio.Integer64 `json:"expected_revision"`
			Title    *string          `json:"title"`
			Status   *string          `json:"status"`
		}
		if err := input(w, r, "GalgameWorkshopProjectPatchIn", &body); err != nil {
			return err
		}
		out, err := a.Store.Patch(r.Context(), p.OwnerID, r.PathValue("project"), int64(body.Expected), body.Title, body.Status, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{project}/story", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Story(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
	mux.HandleFunc("PUT "+base+"/{project}/story", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Expected jsonio.Integer64 `json:"expected_revision"`
			Document json.RawMessage  `json:"document"`
		}
		if err := input(w, r, "GalgameStoryDocumentPutIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.Put(r.Context(), p.OwnerID, r.PathValue("project"), int64(body.Expected), body.Document, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("POST "+base+"/{project}/story/operations", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		raw, err := jsonio.Decode[json.RawMessage](w, r, 17<<20)
		if err != nil {
			return err
		}
		batch, err := document.ParseBatch(raw)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.Operations(r.Context(), p.OwnerID, r.PathValue("project"), batch, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	for _, route := range []struct {
		path, model string
		single      bool
	}{{"dialogue", "GalgameStoryDialoguePatchIn", true}, {"stage-expression", "GalgameStoryStageExpressionPatchIn", true}, {"edits", "GalgameStoryEditsPatchIn", false}} {
		mux.HandleFunc("PATCH "+base+"/{project}/story/"+route.path, handle(func(w http.ResponseWriter, r *http.Request) error {
			p, err := principal(r, true)
			if err != nil {
				return err
			}
			raw, err := jsonio.Decode[json.RawMessage](w, r, 17<<20)
			if err != nil {
				return err
			}
			edits, err := document.ParseEdits(route.model, raw)
			if err != nil {
				return err
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			out, err := a.Store.Edit(r.Context(), p.OwnerID, r.PathValue("project"), edits, p.Refresh)
			if err != nil || !route.single {
				return projecthttp.WriteEdit(w, r, p, out, err)
			}
			doc, err := document.Normalize(out.Document)
			if err != nil {
				return err
			}
			block, err := doc.Block(edits.Value["fragmentId"].(string), edits.Value["blockId"].(string))
			if err != nil {
				return err
			}
			jsonio.Write(w, 200, map[string]any{"project_id": out.ProjectID, "revision": out.Revision, "updated_at": out.UpdatedAt, "block": block})
			return nil
		}))
	}
	mux.HandleFunc("GET "+base+"/{project}/story/snapshots", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Snapshots(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
	mux.HandleFunc("POST "+base+"/{project}/story/snapshots/{snapshot}/restore", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body struct {
			Expected jsonio.Integer64 `json:"expectedStoryRevision"`
		}
		if err := input(w, r, "GalgameStorySnapshotRestoreIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.RestoreSnapshot(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("snapshot"), int64(body.Expected), p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{project}/story/report", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Report(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
	mux.HandleFunc("GET "+base+"/{project}/assets/package-manifest", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.Manifest(r.Context(), p.OwnerID, r.PathValue("project"))
		return projecthttp.WriteRead(w, r, p, out, err)
	}))
}
