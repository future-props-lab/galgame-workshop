package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/future-props-lab/galgame-workshop/internal/contracts"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

type Operation struct {
	entityedit.Operation
	Entity    string  `json:"entity"`
	ChapterID *string `json:"chapter_id"`
}
type Batch struct {
	Expected   jsonio.Integer64 `json:"expected_revision"`
	RequestID  string           `json:"request_id"`
	Operations []Operation      `json:"operations"`
	Settings   Object           `json:"settings"`
	canonical  Object
}

func ParseBatch(raw []byte) (Batch, error) {
	var result Batch
	normalized, err := contracts.Normalize("GalgameOperationsIn", raw)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(normalized, &result); err != nil {
		return Batch{}, fault.New(422, "invalid_operation", "操作批次或数值超出范围")
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	if err := decoder.Decode(&result.canonical); err != nil {
		return Batch{}, fault.New(422, "invalid_operation", "操作批次格式无效")
	}
	return result, nil
}
func (b Batch) Fingerprint() (string, error) {
	if b.canonical == nil {
		return "", fault.New(422, "invalid_operation", "需要已校验的操作批次")
	}
	return receiptFingerprint(b.canonical)
}
func receiptFingerprint(value any) (string, error) {
	raw, err := jsonio.PythonJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func editCollection(original []any, operation entityedit.Operation) ([]any, error) {
	raw, err := json.Marshal(original)
	if err != nil {
		return nil, err
	}
	var items []entityedit.Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, invalid("操作目标列表格式无效")
	}
	items, err = entityedit.Edit(items, operation)
	if err != nil {
		return nil, err
	}
	raw, err = json.Marshal(items)
	if err != nil {
		return nil, err
	}
	var result []any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		return nil, invalid("操作结果格式无效")
	}
	return result, nil
}
func find(items []Object, id string) (Object, error) {
	for _, item := range items {
		if text(item["id"]) == id {
			return item, nil
		}
	}
	return nil, fault.New(404, "operation_target_not_found", "操作目标不存在")
}
func cleanCharacterMetadata(document Object) {
	used, identities := map[string]bool{}, map[string]bool{}
	for _, character := range members(document, "characters") {
		identities[text(character["id"])] = true
		for _, expression := range members(character, "expressions") {
			used[text(expression["assetId"])] = true
			for _, frame := range members(object(expression["sequence"]), "frames") {
				used[text(frame["assetId"])] = true
			}
		}
		for _, skin := range members(character, "portraitSkins") {
			for _, override := range members(skin, "overrides") {
				used[text(override["assetId"])] = true
			}
		}
	}
	assets := []any{}
	for _, asset := range members(document, "assets") {
		if asset["type"] != "image" || asset["role"] != "characterPortrait" || used[text(asset["id"])] {
			assets = append(assets, asset)
		}
	}
	document["assets"] = assets
	settings := object(document["settings"])
	overrides := Object{}
	for id, value := range object(settings["characterStageOverrides"]) {
		if identities[id] {
			overrides[id] = value
		}
	}
	settings["characterStageOverrides"] = overrides
}
func (d Document) Apply(batch Batch) (Document, error) {
	if batch.canonical == nil {
		return Document{}, fault.New(422, "invalid_operation", "需要已校验的操作批次")
	}
	candidate, err := detached(d.Value)
	if err != nil {
		return Document{}, err
	}
	for key, value := range batch.Settings {
		if key != "synopsis" && key != "entryChapterId" {
			return Document{}, fault.New(422, "invalid_operation", "settings 仅支持 synopsis 与 entryChapterId")
		}
		candidate[key] = value
	}
	for _, operation := range batch.Operations {
		parent, key := candidate, operation.Entity+"s"
		switch operation.Entity {
		case "fragment":
			id := ""
			if operation.ParentID != nil {
				id = *operation.ParentID
			}
			parent, err = find(members(candidate, "chapters"), id)
			if err != nil {
				return Document{}, err
			}
			key = "fragments"
		case "block":
			chapters := members(candidate, "chapters")
			if operation.ChapterID != nil {
				chapter, err := find(chapters, *operation.ChapterID)
				if err != nil {
					return Document{}, err
				}
				chapters = []Object{chapter}
			}
			matches := []Object{}
			id := ""
			if operation.ParentID != nil {
				id = *operation.ParentID
			}
			for _, chapter := range chapters {
				for _, fragment := range members(chapter, "fragments") {
					if text(fragment["id"]) == id {
						matches = append(matches, fragment)
					}
				}
			}
			if len(matches) != 1 {
				return Document{}, fault.New(422, "ambiguous_fragment", "Fragment 不存在或 ID 不唯一")
			}
			parent = matches[0]
			key = "blocks"
		}
		if operation.Action == "duplicate" && (operation.Entity == "chapter" || operation.Entity == "fragment") {
			return Document{}, fault.New(422, "invalid_operation", "复制章节或 Fragment 请显式提供重新映射 ID 后的 insert 内容")
		}
		edited, err := editCollection(list(parent[key]), operation.Operation)
		if err != nil {
			return Document{}, err
		}
		parent[key] = edited
		_, expressions := operation.Value["expressions"]
		_, skins := operation.Value["portraitSkins"]
		if operation.Entity == "character" && (operation.Action == "remove" || expressions || skins) {
			cleanCharacterMetadata(candidate)
		}
	}
	return Normalize(candidate)
}
