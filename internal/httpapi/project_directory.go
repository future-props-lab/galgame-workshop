package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"net/http"
)

func (a Projects) installProjectDirectory(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/{project}/open-folder", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		if p.Actor.AuthKind != "session" {
			return fault.New(403, "browser_session_required", "打开文件夹必须使用浏览器 Session")
		}
		if !p.Actor.Local {
			return fault.New(403, "local_access_required", "请从本机网站入口打开文件夹")
		}
		if a.Reveal == nil {
			return fault.New(503, "folder_open_unavailable", "本机文件管理器连接不可用")
		}
		path, err := a.Store.ProjectDirectory(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		if err := a.Reveal(r.Context(), path); err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"opened": true})
		return nil
	}))
}
