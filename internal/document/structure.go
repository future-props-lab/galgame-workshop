package document

import (
	"bytes"
	"encoding/json"

	"github.com/future-props-lab/galgame-workshop/internal/contracts"
)

func defaultInput() Object {
	return Object{"schemaVersion": "1.4", "entryChapterId": "chapter-1", "synopsis": "", "characters": []any{}, "scenes": []any{}, "cgs": []any{}, "variables": []any{}, "assets": []any{}, "chapters": []any{Object{"id": "chapter-1", "title": "第一章", "order": 1, "entryFragmentId": "main", "fragments": []any{Object{"id": "main", "title": "main", "blocks": []any{}}}}}}
}

// structure is only the structural portion of story validation. It is private
// so handlers cannot publish a document without the provider's semantic checks.
func structure(value any) (Object, error) {
	candidate, err := detached(value)
	if err != nil {
		return nil, err
	}
	if _, declared := candidate["schemaVersion"]; !declared {
		candidate["schemaVersion"] = "1.4"
		defaults := Object{"synopsis": "", "characters": []any{}, "scenes": []any{}, "cgs": []any{}, "variables": []any{}, "assets": []any{}}
		for key, defaultValue := range defaults {
			fallback(candidate, key, defaultValue)
		}
		if !truth(candidate["chapters"]) {
			candidate["chapters"] = defaultInput()["chapters"]
		}
	}
	candidate, err = migrateLegacy(candidate)
	if err != nil {
		return nil, err
	}
	chapters, err := objects(candidate, "chapters")
	if err != nil {
		return nil, err
	}
	for _, chapter := range chapters {
		if chapter["disabled"] == nil {
			chapter["disabled"] = false
		}
	}
	variables, err := objects(candidate, "variables")
	if err != nil {
		return nil, err
	}
	for _, variable := range variables {
		if display := pop(variable, "displayName"); display != nil {
			variable["name"] = display
		}
		if legacy := pop(variable, "default"); legacy != nil {
			fallback(variable, "defaultValue", legacy)
		}
		scope := pop(variable, "scope")
		persistence := defaultValue(variable, "persistence", scope)
		if persistence == "slot" {
			variable["persistence"] = "session"
		} else if persistence == "shared" {
			variable["persistence"] = "project"
		}
	}
	if err := beforeModels(candidate); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return nil, invalid("故事文档无法编码")
	}
	raw, err = contracts.Normalize("GalgameStoryProject", raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var normalized Object
	if err := decoder.Decode(&normalized); err != nil {
		return nil, invalid("故事文档结构无效")
	}
	return normalized, nil
}
