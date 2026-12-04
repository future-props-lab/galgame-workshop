package document

import (
	"bytes"
	"encoding/json"

	"github.com/future-props-lab/galgame-workshop/internal/contracts"
)

type Document struct{ Value Object }

func Normalize(value any) (Document, error) {
	structure, err := structure(value)
	if err != nil {
		return Document{}, err
	}
	if err := afterModels(structure); err != nil {
		return Document{}, err
	}
	index, err := buildIndex(structure)
	if err != nil {
		return Document{}, err
	}
	if err := validateLocalizations(structure, index); err != nil {
		return Document{}, err
	}
	expressions, err := validateCharacters(structure, index)
	if err != nil {
		return Document{}, err
	}
	variants, err := validateAssets(structure, index)
	if err != nil {
		return Document{}, err
	}
	if err := validateFlow(structure, index, expressions, variants); err != nil {
		return Document{}, err
	}
	raw, err := json.Marshal(structure)
	if err != nil {
		return Document{}, invalid("故事文档无法编码")
	}
	raw, err = contracts.Project("GalgameStoryProject", raw)
	if err != nil {
		return Document{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result Object
	if err := decoder.Decode(&result); err != nil {
		return Document{}, invalid("故事文档无法编码")
	}
	return Document{Value: result}, nil
}
func Default() Document {
	value, err := Normalize(defaultInput())
	if err != nil {
		panic(err)
	}
	return value
}
func (d Document) JSON() ([]byte, error) { return json.Marshal(d.Value) }
