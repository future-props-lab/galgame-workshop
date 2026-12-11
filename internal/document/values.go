// Package document owns Galgame story semantics. Structural declarations are
// embedded maintenance exports; Python is never used to validate a live story.
package document

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type Object = map[string]any

//go:embed rules.json
var ruleBytes []byte
var rules = func() struct {
	Palette     []string `json:"character_theme_palette"`
	TextBlocks  []string `json:"text_blocks"`
	PointBlocks []string `json:"point_blocks"`
} {
	var rules struct {
		Palette     []string `json:"character_theme_palette"`
		TextBlocks  []string `json:"text_blocks"`
		PointBlocks []string `json:"point_blocks"`
	}
	if err := json.Unmarshal(ruleBytes, &rules); err != nil || len(rules.Palette) == 0 || len(rules.TextBlocks) != 4 || len(rules.PointBlocks) != 16 {
		panic("invalid embedded story rules")
	}
	return rules
}()
var themePalette = rules.Palette

func object(value any) Object { result, _ := value.(Object); return result }
func list(value any) []any    { result, _ := value.([]any); return result }
func members(parent Object, key string) []Object {
	items := list(parent[key])
	result := make([]Object, 0, len(items))
	for _, item := range items {
		result = append(result, object(item))
	}
	return result
}
func num(value any) float64  { number, _ := numeric(value); return number }
func present(value any) bool { return value != nil }
func matchesType(kind string, value any) bool {
	switch kind {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		switch value.(type) {
		case json.Number, float64, int, int64:
			return true
		}
	}
	return false
}

func invalid(message string) error { return fault.New(422, "invalid_story_document", message) }
func detached(value any) (Object, error) {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 16<<20 {
		return nil, invalid("故事文档格式或大小无效")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var object Object
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, invalid("故事文档必须是对象")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, invalid("需要单个故事文档")
	}
	return object, nil
}
func truth(value any) bool {
	switch item := value.(type) {
	case nil:
		return false
	case bool:
		return item
	case string:
		return item != ""
	case []any:
		return len(item) > 0
	case Object:
		return len(item) > 0
	case json.Number:
		value, err := item.Float64()
		return err != nil || value != 0
	default:
		return true
	}
}
func dictionary(value any) (Object, error) {
	if !truth(value) {
		return Object{}, nil
	}
	object, ok := value.(Object)
	if !ok {
		return nil, invalid("故事文档中的对象格式无效")
	}
	return object, nil
}
func objects(parent Object, key string) ([]Object, error) {
	value, exists := parent[key]
	if !exists {
		return []Object{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, invalid("故事文档中的列表格式无效")
	}
	result := make([]Object, 0, len(items))
	for _, item := range items {
		object, ok := item.(Object)
		if !ok {
			return nil, invalid("故事文档列表必须包含对象")
		}
		result = append(result, object)
	}
	return result, nil
}
func array(objects []Object) []any {
	result := make([]any, len(objects))
	for index, object := range objects {
		result[index] = object
	}
	return result
}
func fallback(object Object, key string, value any) {
	if _, exists := object[key]; !exists {
		object[key] = value
	}
}
func pop(object Object, key string) any { value := object[key]; delete(object, key); return value }
func text(value any) string             { result, _ := value.(string); return result }
func pythonText(value any) string {
	switch item := value.(type) {
	case nil:
		return "None"
	case string:
		return item
	case bool:
		if item {
			return "True"
		}
		return "False"
	case json.Number:
		return string(item)
	case int:
		return strconv.Itoa(item)
	}
	return ""
}
func defaultValue(object Object, key string, value any) any {
	if item, exists := object[key]; exists {
		return item
	}
	return value
}
func numeric(value any) (float64, bool) {
	switch item := value.(type) {
	case json.Number:
		n, err := item.Float64()
		return n, err == nil
	case bool:
		if item {
			return 1, true
		}
		return 0, true
	case int:
		return float64(item), true
	case float64:
		return item, true
	}
	return 0, false
}
func less(a, b any) (bool, error) {
	if left, ok := a.(string); ok {
		if right, ok := b.(string); ok {
			return left < right, nil
		}
	}
	left, lok := numeric(a)
	right, rok := numeric(b)
	if !lok || !rok {
		return false, invalid("章节顺序格式无效")
	}
	return left < right, nil
}
func truncate(value string, maximum int) string {
	runes := []rune(value)
	if len(runes) > maximum {
		return string(runes[:maximum])
	}
	return value
}
