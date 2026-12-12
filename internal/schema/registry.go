// Package schema owns this application's frozen historical service schemas.
package schema

import (
	"context"
	"database/sql"
	_ "embed"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/workshopschema"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

//go:embed legacy.json
var legacy []byte

// Registries returns independent values, preventing callers from changing startup checks.
func Registries() map[string][]sqlite.Migration {
	result := workshopschema.MustRegistries(legacy)
	result["galgame"] = append(result["galgame"], dispatch.Migrations()...)
	result["galgame"] = append(result["galgame"], sqlite.Migration{ID: "0011_galgame_project_certification_events", SQL: pc.Schema})
	return result
}

func Open(ctx context.Context, root, service string) (*sql.DB, error) {
	return workshopschema.Open(ctx, root, service, Registries())
}

// Initialize is reserved for an explicit CLI operation in a new staging directory.
func Initialize(ctx context.Context, root string) error {
	return workshopschema.Initialize(ctx, root, Registries())
}
