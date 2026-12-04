package document

import "fmt"

type storyIndex struct {
	characters, sceneGroups, scenes, cgs, assets, variables, attributes, blocks map[string]Object
}

func indexed(items []Object, message string) (map[string]Object, error) {
	result := make(map[string]Object, len(items))
	for _, item := range items {
		id := text(item["id"])
		if _, duplicate := result[id]; duplicate {
			return nil, invalid(message)
		}
		result[id] = item
	}
	return result, nil
}
func buildIndex(document Object) (storyIndex, error) {
	var result storyIndex
	for _, entry := range []struct {
		key, message string
		destination  *map[string]Object
	}{
		{"characters", "角色 ID 不能重复", &result.characters}, {"sceneGroups", "场景分组 ID 不能重复", &result.sceneGroups},
		{"scenes", "场景 ID 不能重复", &result.scenes}, {"cgs", "CG ID 不能重复", &result.cgs},
		{"assets", "素材 ID 不能重复", &result.assets}, {"variables", "变量 ID 不能重复", &result.variables},
		{"characterAttributeTemplates", "角色属性模板 ID 不能重复", &result.attributes},
	} {
		value, err := indexed(members(document, entry.key), entry.message)
		if err != nil {
			return result, err
		}
		*entry.destination = value
	}
	chapters, err := indexed(members(document, "chapters"), "章节 ID 不能重复")
	if err != nil {
		return result, err
	}
	orders := map[float64]bool{}
	for _, chapter := range members(document, "chapters") {
		order := num(chapter["order"])
		if orders[order] {
			return result, invalid("章节顺序不能重复")
		}
		orders[order] = true
	}
	entry, exists := chapters[text(document["entryChapterId"])]
	if !exists {
		return result, invalid("入口章节不存在")
	}
	if truth(entry["disabled"]) {
		return result, invalid("入口章节不能禁用")
	}
	for id := range object(object(document["settings"])["characterStageOverrides"]) {
		if _, exists := result.characters[id]; !exists {
			return result, invalid("角色舞台独立方案引用了不存在的角色")
		}
	}
	result.blocks = map[string]Object{}
	for _, chapter := range members(document, "chapters") {
		for _, fragment := range members(chapter, "fragments") {
			for _, block := range members(fragment, "blocks") {
				result.blocks[text(block["id"])] = block
			}
		}
	}
	return result, nil
}
func requireAsset(index storyIndex, id, role, missing, mismatch string) error {
	asset, exists := index.assets[id]
	if !exists {
		return invalid(missing)
	}
	if text(asset["role"]) != role {
		return invalid(mismatch)
	}
	return nil
}

func validateCharacters(document Object, index storyIndex) (map[string]map[string]bool, error) {
	expressions := map[string]map[string]bool{}
	for _, character := range members(document, "characters") {
		for id, value := range object(character["attributes"]) {
			attribute, exists := index.attributes[id]
			if !exists {
				return nil, invalid("角色包含未声明的属性")
			}
			if !matchesType(text(attribute["type"]), value) {
				return nil, invalid("角色属性值与模板类型不一致")
			}
		}
		known := map[string]bool{}
		for _, expression := range members(character, "expressions") {
			known[text(expression["id"])] = true
		}
		expressions[text(character["id"])] = known
		for _, name := range members(character, "displayNames") {
			switch name["source"] {
			case "variable":
				variable, exists := index.variables[text(name["variableId"])]
				if !exists {
					return nil, invalid("角色显示名引用了不存在的变量")
				}
				if variable["type"] != "string" {
					return nil, invalid("角色显示名只能引用字符串变量")
				}
			case "attribute":
				attribute, exists := index.attributes[text(name["attributeId"])]
				if !exists {
					return nil, invalid("角色显示名引用了不存在的角色属性")
				}
				if attribute["type"] != "string" {
					return nil, invalid("角色显示名只能引用字符串角色属性")
				}
			}
		}
		if err := validateCharacterAssets(character, index, known); err != nil {
			return nil, err
		}
	}
	return expressions, nil
}
func validateCharacterAssets(character Object, index storyIndex, expressions map[string]bool) error {
	for _, expression := range members(character, "expressions") {
		if err := requireAsset(index, text(expression["assetId"]), "characterPortrait", "角色表情引用了不存在的立绘素材", "角色表情只能引用角色立绘素材"); err != nil {
			return err
		}
		for _, frame := range members(object(expression["sequence"]), "frames") {
			if err := requireAsset(index, text(frame["assetId"]), "characterPortrait", "角色表情序列帧引用了不存在的立绘素材", "角色表情序列帧只能引用角色立绘素材"); err != nil {
				return err
			}
		}
		avatar := object(expression["dialogueAvatar"])
		if present(avatar["assetId"]) {
			if err := requireAsset(index, text(avatar["assetId"]), "dialogueAvatar", "表情对白头像引用了不存在的图片素材", "独立对白头像只能引用对白头像素材"); err != nil {
				return err
			}
		}
		for _, overlay := range members(expression, "overlays") {
			if err := requireAsset(index, text(overlay["assetId"]), "characterOverlay", "表情图形覆盖引用了不存在的图片素材", "表情图形覆盖只能引用角色覆盖素材"); err != nil {
				return err
			}
		}
	}
	for _, skin := range members(character, "portraitSkins") {
		for _, override := range members(skin, "overrides") {
			if !expressions[text(override["expressionId"])] {
				return invalid("立绘皮肤覆盖了不存在的角色表情")
			}
			if err := requireAsset(index, text(override["assetId"]), "characterPortrait", "立绘皮肤引用了不存在的立绘素材", "立绘皮肤只能引用角色立绘素材"); err != nil {
				return err
			}
		}
	}
	voice := object(character["voiceProfile"])
	if present(voice["sampleAssetId"]) {
		if err := requireAsset(index, text(voice["sampleAssetId"]), "voiceSample", "角色声线引用了不存在的试听样本", "角色声线只能引用试听样本素材"); err != nil {
			return err
		}
	}
	return nil
}
func validateAssets(document Object, index storyIndex) (map[string]map[string]bool, error) {
	for _, scene := range members(document, "scenes") {
		if present(scene["groupId"]) {
			if _, exists := index.sceneGroups[text(scene["groupId"])]; !exists {
				return nil, invalid("场景引用了不存在的分组")
			}
		}
		for _, layer := range members(scene, "layers") {
			if err := requireAsset(index, text(layer["assetId"]), "sceneLayer", "场景图层引用了不存在的图片素材", "场景图层只能引用场景图层素材"); err != nil {
				return nil, err
			}
		}
	}
	variants := map[string]map[string]bool{}
	for _, cg := range members(document, "cgs") {
		known := map[string]bool{}
		for _, variant := range members(cg, "variants") {
			known[text(variant["id"])] = true
			if err := requireAsset(index, text(variant["assetId"]), "storyCg", "CG 差分引用了不存在的图片素材", "CG 差分只能引用剧情 CG 素材"); err != nil {
				return nil, err
			}
		}
		variants[text(cg["id"])] = known
	}
	presentation := object(document["presentation"])
	dialogue := object(presentation["dialogueBox"])
	if present(dialogue["assetId"]) {
		if err := requireAsset(index, text(dialogue["assetId"]), "dialogueBox", "对话框样式引用了不存在的图片素材", "对话框样式只能引用对话框底图素材"); err != nil {
			return nil, err
		}
	}
	for _, group := range []struct {
		parent     Object
		key, label string
	}{
		{object(presentation["ui"]), "components", "界面组件"}, {object(presentation["systemMessage"]), "customStyles", "消息框样式"},
	} {
		for _, item := range members(group.parent, group.key) {
			if !present(item["assetId"]) {
				continue
			}
			name := text(item["name"])
			if err := requireAsset(index, text(item["assetId"]), "uiComponent", fmt.Sprintf("%s“%s”引用了不存在的图片素材", group.label, name), fmt.Sprintf("%s“%s”只能引用界面组件素材", group.label, name)); err != nil {
				return nil, err
			}
		}
	}
	return variants, nil
}

func validateLocalizations(document Object, index storyIndex) error {
	for _, target := range members(object(document["localizations"]), "targets") {
		for _, entry := range members(target, "entries") {
			block, exists := index.blocks[text(entry["blockId"])]
			if !exists {
				return invalid("译文引用的 Block 不存在")
			}
			allowed := map[string]bool{}
			switch block["type"] {
			case "narration", "storyParagraph", "dialogue", "floatingText":
				allowed["text"] = true
			case "systemMessage":
				for _, field := range []string{"text", "title", "acceptLabel", "cancelLabel"} {
					allowed[field] = true
				}
			case "branch":
				allowed["prompt"] = true
				allowed["choiceText"] = true
			case "endChapter":
				allowed["label"] = true
			}
			if !allowed[text(entry["field"])] {
				return invalid("译文字段与 Block 类型不匹配")
			}
			if entry["field"] == "choiceText" {
				found := false
				for _, choice := range members(block, "choices") {
					if choice["id"] == entry["choiceId"] {
						found = true
						break
					}
				}
				if !found {
					return invalid("译文引用的 Choice 不存在")
				}
			}
		}
	}
	return nil
}
