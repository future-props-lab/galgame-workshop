package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/annotation"
)

func (a Projects) installAnnotation(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/{project}/annotation-imports/preview", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		if _, err := a.Store.Story(r.Context(), p.OwnerID, r.PathValue("project")); err != nil {
			return err
		}
		raw, err := jsonio.Decode[json.RawMessage](w, r, 17<<20)
		if err != nil {
			return err
		}
		body, err := annotation.Parse(raw)
		if err != nil {
			return err
		}
		if a.Annotation == nil {
			return fault.New(503, "annotation_source_unavailable", "标注导入来源尚未连接")
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		source, sha, err := a.Annotation.Read(r.Context(), p.Actor, r.PathValue("project"), body.Source)
		if err != nil {
			return err
		}
		preview, err := a.Store.AnnotationPreview(r.Context(), p.OwnerID, r.PathValue("project"), body, source, sha)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, preview)
		return nil
	}))
}
