package document

import (
	"bytes"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
)

type Edits struct {
	Expected  int64
	Value     Object
	canonical Object
}

func ParseEdits(name string, raw []byte) (Edits, error) {
	switch name {
	case "GalgameStoryDialoguePatchIn", "GalgameStoryStageExpressionPatchIn", "GalgameStoryEditsPatchIn":
	default:
		return Edits{}, invalid("编辑接口无效")
	}
	candidate, err := detached(json.RawMessage(raw))
	if err != nil {
		return Edits{}, err
	}
	if name == "GalgameStoryDialoguePatchIn" {
		portraitBefore(object(candidate["portrait"]))
	}
	if name == "GalgameStoryEditsPatchIn" {
		for _, edit := range members(candidate, "edits") {
			if edit["type"] == "dialogue" {
				portraitBefore(object(edit["portrait"]))
			}
		}
	}
	raw, err = json.Marshal(candidate)
	if err != nil {
		return Edits{}, invalid("故事编辑格式无效")
	}
	normalized, err := contracts.Normalize(name, raw)
	if err != nil {
		return Edits{}, err
	}
	var value Object
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return Edits{}, invalid("故事编辑格式无效")
	}
	var revision struct {
		Expected jsonio.Integer64 `json:"expected_revision"`
	}
	if json.Unmarshal(normalized, &revision) != nil {
		return Edits{}, invalid("故事修订版本超出范围")
	}
	projected, err := contracts.Project(name, normalized)
	if err != nil {
		return Edits{}, err
	}
	canonical, err := detached(json.RawMessage(projected))
	if err != nil {
		return Edits{}, err
	}
	if name != "GalgameStoryEditsPatchIn" {
		kind := "dialogue"
		if name == "GalgameStoryStageExpressionPatchIn" {
			kind = "stageExpression"
		}
		edit := Object{}
		for key, item := range value {
			if key != "expected_revision" {
				edit[key] = item
			}
		}
		edit["type"] = kind
		value["edits"] = []any{edit}
	}
	seen := map[[4]string]bool{}
	for _, edit := range members(value, "edits") {
		key := [4]string{text(edit["type"]), text(edit["fragmentId"]), text(edit["blockId"]), ""}
		if edit["type"] == "stageExpression" {
			key[3] = text(edit["characterId"])
		}
		if seen[key] {
			return Edits{}, invalid("同一批次不能重复编辑同一目标")
		}
		seen[key] = true
	}
	return Edits{Expected: int64(revision.Expected), Value: value, canonical: canonical}, nil
}

func (e Edits) Fingerprint() (string, error) {
	if e.canonical == nil {
		return "", invalid("需要已校验的故事编辑")
	}
	return receiptFingerprint(e.canonical)
}

func targetBlock(document Object, fragmentID, blockID string) (Object, error) {
	for _, chapter := range members(document, "chapters") {
		for _, fragment := range members(chapter, "fragments") {
			if text(fragment["id"]) != fragmentID {
				continue
			}
			for _, block := range members(fragment, "blocks") {
				if text(block["id"]) == blockID {
					return block, nil
				}
			}
			return nil, invalid("要保存的 Block 不存在")
		}
	}
	return nil, invalid("要保存的 Fragment 不存在")
}
func editExpression(document Object, characterID string, expression any) error {
	for _, character := range members(document, "characters") {
		if text(character["id"]) != characterID {
			continue
		}
		if expression == nil {
			return nil
		}
		for _, candidate := range members(character, "expressions") {
			if candidate["id"] == expression {
				return nil
			}
		}
		return invalid("表情不属于当前角色")
	}
	return invalid("舞台角色不存在")
}
func (d Document) Edit(edits Edits) (Document, error) {
	if edits.Value == nil {
		return Document{}, invalid("需要已校验的故事编辑")
	}
	candidate, err := detached(d.Value)
	if err != nil {
		return Document{}, err
	}
	for _, edit := range members(edits.Value, "edits") {
		block, err := targetBlock(candidate, text(edit["fragmentId"]), text(edit["blockId"]))
		if err != nil {
			return Document{}, err
		}
		switch edit["type"] {
		case "dialogue":
			if block["type"] != "dialogue" {
				return Document{}, invalid("目标 Block 不是对白")
			}
			if err := editExpression(candidate, text(block["characterId"]), edit["expressionId"]); err != nil {
				return Document{}, err
			}
			nodes := []any{}
			if text(edit["text"]) != "" {
				nodes = append(nodes, Object{"type": "text", "text": edit["text"]})
			}
			block["text"] = edit["text"]
			block["content"] = Object{"nodes": nodes}
			block["expressionId"] = edit["expressionId"]
			block["portrait"] = edit["portrait"]
		case "stageExpression":
			if err := editExpression(candidate, text(edit["characterId"]), edit["expressionId"]); err != nil {
				return Document{}, err
			}
			switch block["type"] {
			case "showCharacter":
				if block["characterId"] != edit["characterId"] {
					return Document{}, invalid("登场指令不包含当前角色")
				}
				block["expressionId"] = edit["expressionId"]
			case "setStageCast":
				found := false
				for _, member := range members(block, "members") {
					if member["characterId"] == edit["characterId"] {
						member["expressionId"] = edit["expressionId"]
						found = true
					}
				}
				if !found {
					return Document{}, invalid("舞台阵容不包含当前角色")
				}
			default:
				return Document{}, invalid("目标 Block 不是角色登场指令")
			}
		default:
			return Document{}, invalid("故事编辑类型无效")
		}
	}
	return Normalize(candidate)
}
