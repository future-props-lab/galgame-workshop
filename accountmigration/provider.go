// Package accountmigration registers the application's stopped storage adapter.
package accountmigration

import (
	"github.com/future-props-lab/fpl-core/packages/go/accountmerge"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
)

func Provider() accountmerge.Provider {
	return accountmerge.Provider{App: "dsh-galgame-workshop", Service: "galgame", Projects: "galgame_workshop_projects", Port: 9365, Open: schema.Open, Restricted: []string{"galgame_annotation_authorizations"}}
}
