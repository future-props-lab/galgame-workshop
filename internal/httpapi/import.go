package httpapi

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"io"
	"net/http"
)

func (a Projects) installImport(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/{project}/story/import", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
		reader, err := r.MultipartReader()
		if err != nil {
			return fault.New(422, "validation_error", "需要 Story 文件及 expectedRevision")
		}
		var file []byte
		var expected *jsonio.Integer64
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return fault.New(422, "validation_error", "导入表单无效")
			}
			switch part.FormName() {
			case "file":
				if file != nil {
					part.Close()
					return fault.New(422, "validation_error", "只能导入一份 Story 文件")
				}
				file, err = io.ReadAll(io.LimitReader(part, document.MaxLegacyImportBytes+1))
				if err == nil && len(file) > document.MaxLegacyImportBytes {
					err = fault.New(422, "invalid_story_document", "Story 导入文件不能超过 10 MB")
				}
			case "expectedRevision":
				var raw []byte
				raw, err = io.ReadAll(io.LimitReader(part, 129))
				if err == nil {
					var revision jsonio.Integer64
					if len(raw) > 128 || json.Unmarshal([]byte(textutil.Trim(string(raw))), &revision) != nil || revision < 0 {
						err = fault.New(422, "validation_error", "故事版本无效")
					} else {
						expected = &revision
					}
				}
			default:
				_, err = io.Copy(io.Discard, part)
			}
			part.Close()
			if err != nil {
				return err
			}
		}
		if file == nil || expected == nil {
			return fault.New(422, "validation_error", "需要 Story 文件及 expectedRevision")
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		out, err := a.Store.ImportLegacy(r.Context(), p.OwnerID, r.PathValue("project"), int64(*expected), file, p.Refresh)
		return projecthttp.WriteEdit(w, r, p, out, err)
	}))
}
