package document

import "fmt"

func validateCharacterReference(character, expression any, index storyIndex, expressions map[string]map[string]bool, label string) error {
	if _, exists := index.characters[text(character)]; !exists {
		return invalid(label + " Block 引用了不存在的角色")
	}
	if present(expression) && !expressions[text(character)][text(expression)] {
		return invalid(label + " Block 引用了不属于当前角色的表情")
	}
	return nil
}
func validateRichText(block Object, index storyIndex, expressions map[string]map[string]bool, dialogue bool) error {
	for _, node := range members(object(block["content"]), "nodes") {
		switch node["type"] {
		case "variable":
			if _, exists := index.variables[text(node["variableId"])]; !exists {
				if dialogue {
					return invalid("对白富文本引用了不存在的变量")
				}
				return invalid("富文本引用了不存在的变量")
			}
		case "expression":
			if !dialogue {
				return invalid("只有对白可以包含内联表情")
			}
			if !expressions[text(block["characterId"])][text(node["expressionId"])] {
				return invalid("对白内联表情不属于当前角色")
			}
		}
	}
	return nil
}
func validateVariableWrite(block Object, index storyIndex) error {
	variable, exists := index.variables[text(block["variableId"])]
	if !exists {
		return invalid("变量赋值 Block 引用了未声明变量")
	}
	operator := text(block["operator"])
	value := block["value"]
	switch variable["type"] {
	case "boolean":
		if operator != "set" && operator != "toggle" {
			return invalid("布尔变量只支持赋值或切换")
		}
		if operator == "set" && !matchesType("boolean", value) {
			return invalid("变量赋值与声明类型不一致")
		}
	case "number":
		if operator == "toggle" || !matchesType("number", value) {
			return invalid("数值变量操作必须使用数值")
		}
	case "string":
		if operator != "set" || !matchesType("string", value) {
			return invalid("字符串变量只支持字符串赋值")
		}
	}
	return nil
}
func validateBlock(block Object, index storyIndex, expressions, variants map[string]map[string]bool, fragments map[string]Object, endings map[string]bool) error {
	switch block["type"] {
	case "dialogue":
		speakers := list(block["speakerIds"])
		if len(speakers) == 0 {
			speakers = []any{block["characterId"]}
		}
		for _, speaker := range speakers {
			if _, exists := index.characters[text(speaker)]; !exists {
				return invalid("对白引用了不存在的说话角色")
			}
		}
		if present(block["expressionId"]) && !expressions[text(block["characterId"])][text(block["expressionId"])] {
			return invalid("对白引用了不属于当前角色的表情")
		}
		if present(block["voiceAssetId"]) {
			if err := requireAsset(index, text(block["voiceAssetId"]), "voiceLine", "对白引用了不存在的配音素材", "对白只能引用逐句配音素材"); err != nil {
				return err
			}
		}
		return validateRichText(block, index, expressions, true)
	case "narration", "storyParagraph":
		return validateRichText(block, index, expressions, false)
	case "systemMessage":
		if present(block["resultVariableId"]) {
			variable, exists := index.variables[text(block["resultVariableId"])]
			if !exists {
				return invalid("系统消息引用了不存在的结果变量")
			}
			if variable["type"] != "boolean" {
				return invalid("系统消息结果只能写入布尔变量")
			}
		}
	case "showCharacter":
		return validateCharacterReference(block["characterId"], block["expressionId"], index, expressions, "角色登场")
	case "setStageCast":
		for _, member := range members(block, "members") {
			if err := validateCharacterReference(member["characterId"], member["expressionId"], index, expressions, "舞台构图"); err != nil {
				return err
			}
		}
	case "removeCharacter":
		if present(block["characterId"]) {
			if _, exists := index.characters[text(block["characterId"])]; !exists {
				return invalid("角色退场 Block 引用了不存在的角色")
			}
		}
	case "scene":
		if _, exists := index.scenes[text(block["sceneId"])]; !exists {
			return invalid("场景 Block 引用了不存在的场景")
		}
	case "showCg":
		cg, exists := index.cgs[text(block["cgId"])]
		if !exists {
			return invalid("显示 CG Block 引用了不存在的 CG")
		}
		variant := block["variantId"]
		if !truth(variant) {
			variant = cg["defaultVariantId"]
		}
		if !present(variant) || !variants[text(block["cgId"])][text(variant)] {
			return invalid("显示 CG Block 必须引用有效的 CG 差分")
		}
	case "audio":
		if block["action"] == "play" {
			asset, exists := index.assets[text(block["assetId"])]
			if !exists {
				return invalid("声音 Block 引用了不存在的声音素材")
			}
			expected := map[string]string{"bgm": "backgroundMusic", "ambient": "ambientSound", "sfx": "soundEffect"}[text(block["channel"])]
			if asset["role"] != expected {
				return invalid("声音 Block 的素材与播放通道不匹配")
			}
		}
	case "video":
		if block["action"] == "play" {
			asset, exists := index.assets[text(block["assetId"])]
			if !exists || asset["type"] != "video" {
				return invalid("视频 Block 必须引用视频素材")
			}
		}
	case "animateSprite":
		if _, exists := index.characters[text(block["characterId"])]; !exists {
			return invalid("精灵动画 Block 引用了不存在的角色")
		}
	case "gallery":
		if _, exists := index.assets[text(block["assetId"])]; !exists {
			return invalid("鉴赏 Block 引用了不存在的素材")
		}
	case "branch":
		for _, choice := range members(block, "choices") {
			if _, exists := fragments[text(choice["targetFragmentId"])]; !exists {
				return invalid("分支选项引用了当前章节外的 Fragment")
			}
		}
	case "if":
		if _, exists := fragments[text(block["thenFragmentId"])]; !exists {
			return invalid("条件 Block 引用了当前章节外的 Fragment")
		}
		if present(block["elseFragmentId"]) {
			if _, exists := fragments[text(block["elseFragmentId"])]; !exists {
				return invalid("条件 Block 引用了当前章节外的 Fragment")
			}
		}
	case "callFragment":
		if _, exists := fragments[text(block["targetFragmentId"])]; !exists {
			return invalid("调用 Fragment Block 引用了当前章节外的 Fragment")
		}
	case "setVariable":
		return validateVariableWrite(block, index)
	case "endChapter":
		if present(block["endingId"]) {
			id := text(block["endingId"])
			if endings[id] {
				return invalid("结局 ID 必须在整个工程内唯一")
			}
			endings[id] = true
		}
	}
	return nil
}
func validateFlow(document Object, index storyIndex, expressions, variants map[string]map[string]bool) error {
	blocks, allFragments, endings := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, chapter := range members(document, "chapters") {
		fragments, err := indexed(members(chapter, "fragments"), fmt.Sprintf("章节“%s”的 Fragment ID 不能重复", text(chapter["title"])))
		if err != nil {
			return err
		}
		if _, exists := fragments[text(chapter["entryFragmentId"])]; !exists {
			return invalid(fmt.Sprintf("章节“%s”的入口 Fragment 不存在", text(chapter["title"])))
		}
		for _, fragment := range members(chapter, "fragments") {
			id := text(fragment["id"])
			if allFragments[id] {
				return invalid("Fragment ID 必须在整个工程内唯一")
			}
			allFragments[id] = true
			if err := validateTimeline(fragment, index); err != nil {
				return err
			}
			for _, block := range members(fragment, "blocks") {
				id := text(block["id"])
				if blocks[id] {
					return invalid("Block ID 必须在整个工程内唯一")
				}
				blocks[id] = true
				if err := validateBlock(block, index, expressions, variants, fragments, endings); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
