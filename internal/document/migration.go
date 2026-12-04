package document

import (
	"bytes"
	"encoding/json"
)

// InspectMigration reads the stored version without rewriting it. A valid 1.4
// document remains current even if its normalized public view adds defaults.
func InspectMigration(raw json.RawMessage) (string, Document) {
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || value == nil {
		return "invalid", Document{}
	}
	version := value["schemaVersion"]
	legacy := version == nil || version == "1.0" || version == "1.1" || version == "1.2" || version == "1.3"
	if !legacy && version != "1.4" {
		return "invalid", Document{}
	}
	doc, err := Normalize(value)
	if err != nil {
		return "invalid", Document{}
	}
	if legacy {
		return "pending", doc
	}
	return "current", doc
}
