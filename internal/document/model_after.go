package document

import "slices"

func afterModels(document Object) error {
	for _, character := range members(document, "characters") {
		if err := validateCharacterModels(character); err != nil {
			return err
		}
	}
	for _, key := range []string{"variables", "characterAttributeTemplates"} {
		for _, variable := range members(document, key) {
			if err := clean(variable, "name"); err != nil {
				return err
			}
			if !matchesType(text(variable["type"]), variable["defaultValue"]) {
				if key == "variables" {
					return invalid("变量默认值必须与声明类型一致")
				}
				return invalid("角色属性默认值必须与声明类型一致")
			}
		}
	}
	for _, cg := range members(document, "cgs") {
		if err := clean(cg, "name"); err != nil {
			return err
		}
		for _, variant := range members(cg, "variants") {
			if err := clean(variant, "label"); err != nil {
				return err
			}
		}
		if err := validateDefault(cg, "variants", "defaultVariantId", true, "同一 CG 的差分 ID 不能重复", "CG 默认差分不存在", "存在 CG 差分时必须指定默认差分"); err != nil {
			return err
		}
	}
	for _, group := range members(document, "sceneGroups") {
		if err := clean(group, "name"); err != nil {
			return err
		}
	}
	for _, scene := range members(document, "scenes") {
		if err := clean(scene, "name"); err != nil {
			return err
		}
		if err := uniqueField(members(scene, "layers"), "id", "同一场景的图层 ID 不能重复"); err != nil {
			return err
		}
		for _, layer := range members(scene, "layers") {
			if err := clean(layer, "name"); err != nil {
				return err
			}
		}
	}
	for _, asset := range members(document, "assets") {
		if asset["type"] == "audio" || asset["type"] == "video" {
			if err := clean(asset, "label"); err != nil {
				return err
			}
		}
	}
	presentation := object(document["presentation"])
	for _, group := range []struct{ parent, key, message string }{
		{"ui", "components", "界面组件 ID 不能重复"},
		{"paragraph", "customStyles", "项目段落样式 ID 不能重复"},
		{"systemMessage", "customStyles", "项目消息框样式 ID 不能重复"},
	} {
		items := members(object(presentation[group.parent]), group.key)
		if err := uniqueField(items, "id", group.message); err != nil {
			return err
		}
		for _, item := range items {
			if err := clean(item, "name"); err != nil {
				return err
			}
		}
	}
	settings := object(document["settings"])
	if err := validateStageSettings(object(settings["characterStage"])); err != nil {
		return err
	}
	for _, override := range object(settings["characterStageOverrides"]) {
		if err := validateStageSettings(object(override)); err != nil {
			return err
		}
	}
	if err := validateLocalizationModels(object(document["localizations"])); err != nil {
		return err
	}
	for _, chapter := range members(document, "chapters") {
		if err := clean(chapter, "title"); err != nil {
			return err
		}
		for _, fragment := range members(chapter, "fragments") {
			if err := clean(fragment, "title"); err != nil {
				return err
			}
			for _, block := range members(fragment, "blocks") {
				if err := afterBlock(block); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func durationMode(object Object, message string) error {
	if object["mode"] == "duration" && !present(object["durationMs"]) {
		return invalid(message)
	}
	if object["mode"] == "player" {
		object["durationMs"] = nil
	}
	return nil
}
func afterBlock(block Object) error {
	if slices.Contains(rules.TextBlocks, text(block["type"])) {
		if present(block["startMs"]) != present(block["endMs"]) {
			return invalid("时间轴对白的开始和结束时间必须成对提供")
		}
		if present(block["startMs"]) && num(block["endMs"]) <= num(block["startMs"]) {
			return invalid("时间轴对白的结束时间必须晚于开始时间")
		}
	}
	if content := object(block["content"]); content != nil {
		plain := ""
		for _, node := range members(content, "nodes") {
			switch node["type"] {
			case "text", "ruby":
				plain += text(node["text"])
			case "lineBreak":
				plain += "\n"
			case "wait":
				if err := durationMode(node, "定时文字等待必须提供时长"); err != nil {
					return err
				}
			}
		}
		block["text"] = plain
	}
	switch block["type"] {
	case "setStageCast":
		return uniqueField(members(block, "members"), "characterId", "同一舞台构图不能重复放置角色")
	case "removeCharacter":
		if truth(block["all"]) == present(block["characterId"]) {
			return invalid("角色退场必须指定一个角色或 all: true")
		}
	case "paragraphParams":
		for _, key := range []string{"textSpeedCps", "fadeMs", "revealEffect", "readBehavior", "historyLimit", "styleRef"} {
			if present(block[key]) {
				return nil
			}
		}
		return invalid("段落参数至少需要修改一项")
	case "systemMessage":
		if block["mode"] == "alert" && present(block["resultVariableId"]) {
			return invalid("提示消息不能保存确认结果")
		}
	case "wait":
		return durationMode(block, "定时等待必须提供时长")
	case "dialogue":
		if speakers := list(block["speakerIds"]); speakers != nil {
			seen := map[string]bool{}
			for _, speaker := range speakers {
				id := text(speaker)
				if seen[id] {
					return invalid("对白的同时说话角色不能重复")
				}
				seen[id] = true
			}
			if speakers[0] != block["characterId"] {
				return invalid("对白的主说话角色必须是 speakerIds 的第一项")
			}
		}
	case "audio", "video":
		if block["action"] == "play" && !present(block["assetId"]) {
			if block["type"] == "audio" {
				return invalid("播放声音时必须选择声音素材")
			}
			return invalid("播放视频时必须选择视频素材")
		}
		if block["action"] == "stop" && present(block["assetId"]) {
			if block["type"] == "audio" {
				return invalid("停止声音时不能指定声音素材")
			}
			return invalid("停止视频时不能指定视频素材")
		}
		if block["type"] == "video" && truth(block["loop"]) && truth(block["waitForCompletion"]) {
			return invalid("循环视频不能等待播放完成")
		}
	case "branch":
		return uniqueField(members(block, "choices"), "id", "同一分支的选项 ID 不能重复")
	case "endChapter":
		return clean(block, "label")
	}
	return nil
}
