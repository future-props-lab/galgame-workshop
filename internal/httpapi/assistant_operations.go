package httpapi

import (
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

// InstallAssistantOperations reuses this workshop's owner-scoped project reads.
func InstallAssistantOperations(mux *http.ServeMux, peers ...*apphost.PeerRoutes) error {
	return apphost.InstallAssistantOperations(mux, []apphost.ReadOperation{
		{ID: "galgame.list_projects", Resource: "galgame", Path: "/v1/galgame-workshop/projects", Summary: "列出本账号Galgame项目"},
		{ID: "galgame.get_project", Resource: "galgame", Path: "/v1/galgame-workshop/projects/{project_id}", Summary: "读取本账号Galgame项目", Project: true},
	}, peers...)
}
