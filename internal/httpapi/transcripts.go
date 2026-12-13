package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"net/http"
)

func (a Projects) installTranscripts(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/{project}/assets/asr/match-dialogue", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body document.VoiceOptions
		if err := input(w, r, "GalgameVoiceMatchIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.MatchVoices(r.Context(), p.OwnerID, r.PathValue("project"), body, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
	mux.HandleFunc("PATCH /v1/galgame-workshop/projects/{project}/assets/{asset}/transcript", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body storage.TranscriptEdit
		if err := input(w, r, "GalgameTranscriptPatchIn", &body); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.PatchTranscript(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("asset"), body)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
