// Package contracts holds provider-owned structural declarations. Domain code
// supplies dynamic defaults, cross-field rules and authorization independently.
package contracts

import (
	_ "embed"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/contract"
)

//go:embed schema.json
var schema []byte
var bundle = func() *contract.Bundle {
	value, err := contract.New(schema)
	if err != nil {
		panic(err)
	}
	return value
}()

func Normalize(name string, raw []byte) ([]byte, error) { return bundle.NormalizePython(name, raw) }
func Project(name string, raw []byte) ([]byte, error)   { return bundle.Project(name, raw) }
