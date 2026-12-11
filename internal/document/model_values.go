package document

import (
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"golang.org/x/text/cases"
)

func clean(object Object, key string) error {
	value, exists := object[key]
	if !exists {
		return nil
	}
	cleaned := textutil.Trim(text(value))
	if cleaned == "" {
		return invalid("名称不能为空")
	}
	object[key] = cleaned
	return nil
}
func uniqueField(items []Object, key, message string) error {
	seen := map[string]bool{}
	for _, item := range items {
		value := text(item[key])
		if seen[value] {
			return invalid(message)
		}
		seen[value] = true
	}
	return nil
}
func validateDefault(object Object, listKey, defaultKey string, required bool, duplicate, missing, unset string) error {
	items := members(object, listKey)
	values, err := indexed(items, duplicate)
	if err != nil {
		return err
	}
	if present(object[defaultKey]) {
		if _, exists := values[text(object[defaultKey])]; !exists {
			return invalid(missing)
		}
	} else if required && len(items) > 0 {
		return invalid(unset)
	}
	return nil
}
func validateStageSettings(stage Object) error {
	if stage == nil {
		return nil
	}
	presets := members(stage, "positionPresets")
	names, builtins := map[string]bool{}, map[string]bool{}
	if err := uniqueField(presets, "id", "角色位置预设 ID 不能重复"); err != nil {
		return err
	}
	for _, preset := range presets {
		if err := clean(preset, "name"); err != nil {
			return err
		}
		name := cases.Fold().String(text(preset["name"]))
		if names[name] {
			return invalid("角色位置预设名称不能重复")
		}
		names[name] = true
		if present(preset["builtinKey"]) {
			key := text(preset["builtinKey"])
			if builtins[key] {
				return invalid("五个内置角色位置预设必须完整且不能重复")
			}
			builtins[key] = true
		}
	}
	if len(builtins) != 5 {
		return invalid("五个内置角色位置预设必须完整且不能重复")
	}
	for _, key := range []string{"left", "centerLeft", "center", "centerRight", "right"} {
		if !builtins[key] {
			return invalid("五个内置角色位置预设必须完整且不能重复")
		}
	}
	for _, preset := range presets {
		if preset["id"] == stage["defaultPositionId"] {
			return nil
		}
	}
	return invalid("默认角色位置预设不存在")
}
func validateAvatar(avatar Object) error {
	if avatar["source"] == "independent" && !present(avatar["assetId"]) {
		return invalid("独立对白头像必须绑定图片素材")
	}
	if avatar["source"] == "portrait" && present(avatar["assetId"]) {
		return invalid("跟随立绘的对白头像不能绑定独立素材")
	}
	return nil
}
func validateCharacterModels(character Object) error {
	if err := clean(character, "name"); err != nil {
		return err
	}
	if err := validateDefault(character, "expressions", "defaultExpressionId", true, "同一角色的表情 ID 不能重复", "角色默认表情不存在", "存在立绘表情时必须指定默认表情"); err != nil {
		return err
	}
	if err := validateDefault(character, "displayNames", "defaultDisplayNameId", false, "同一角色的显示名方案 ID 不能重复", "角色默认显示名方案不存在", ""); err != nil {
		return err
	}
	if err := validateDefault(character, "portraitSkins", "defaultPortraitSkinId", false, "同一角色的立绘皮肤 ID 不能重复", "角色默认立绘皮肤不存在", ""); err != nil {
		return err
	}
	for _, expression := range members(character, "expressions") {
		if err := clean(expression, "label"); err != nil {
			return err
		}
		if err := uniqueField(members(expression, "overlays"), "id", "同一表情的图形覆盖 ID 不能重复"); err != nil {
			return err
		}
		for _, overlay := range members(expression, "overlays") {
			if err := clean(overlay, "name"); err != nil {
				return err
			}
		}
		sequence := object(expression["sequence"])
		if sequence != nil {
			if err := uniqueField(members(sequence, "frames"), "id", "同一表情序列的帧 ID 不能重复"); err != nil {
				return err
			}
			if sequence["playbackMode"] == "lipSync" && len(members(sequence, "frames")) != 3 {
				return invalid("语音口型序列必须依次保存闭口、半口和张口三帧")
			}
		}
		if expression["renderMode"] == "staticImage" && sequence != nil {
			return invalid("静态图片表情不能保存序列帧配置")
		}
		if expression["renderMode"] == "frameSequence" {
			if sequence == nil {
				return invalid("序列帧表情必须保存序列帧配置")
			}
			if members(sequence, "frames")[0]["assetId"] != expression["assetId"] {
				return invalid("序列帧表情的代表素材必须与首帧一致")
			}
		}
		if err := validateAvatar(object(expression["dialogueAvatar"])); err != nil {
			return err
		}
	}
	for _, skin := range members(character, "portraitSkins") {
		if err := clean(skin, "name"); err != nil {
			return err
		}
		if err := uniqueField(members(skin, "overrides"), "expressionId", "同一立绘皮肤不能重复覆盖同一表情"); err != nil {
			return err
		}
	}
	for _, name := range members(character, "displayNames") {
		switch name["source"] {
		case "literal":
			if textutil.Trim(text(name["value"])) == "" {
				return invalid("固定显示名不能为空")
			}
			if present(name["variableId"]) || present(name["attributeId"]) {
				return invalid("固定显示名不能绑定变量或角色属性")
			}
		case "variable":
			if !present(name["variableId"]) {
				return invalid("变量显示名必须绑定变量")
			}
			if present(name["attributeId"]) {
				return invalid("变量显示名不能同时绑定角色属性")
			}
		case "attribute":
			if !present(name["attributeId"]) {
				return invalid("角色属性显示名必须绑定属性")
			}
			if present(name["variableId"]) {
				return invalid("角色属性显示名不能同时绑定变量")
			}
		}
	}
	if voice := object(character["voiceProfile"]); voice != nil {
		if err := clean(voice, "name"); err != nil {
			return err
		}
		if err := clean(voice, "language"); err != nil {
			return err
		}
	}
	return nil
}
func validateLocalizationModels(localizations Object) error {
	if localizations == nil {
		return nil
	}
	locales := map[string]bool{}
	for _, target := range members(localizations, "targets") {
		locale := strings.ToLower(text(target["locale"]))
		if locales[locale] {
			return invalid("目标语言不能重复")
		}
		locales[locale] = true
		seen := map[[3]string]bool{}
		for _, entry := range members(target, "entries") {
			choice := present(entry["choiceId"])
			if entry["field"] == "choiceText" && !choice {
				return invalid("选项译文必须引用 Choice ID")
			}
			if entry["field"] != "choiceText" && choice {
				return invalid("只有选项译文可以引用 Choice ID")
			}
			key := [3]string{text(entry["blockId"]), text(entry["field"]), text(entry["choiceId"])}
			if seen[key] {
				return invalid("同一目标语言不能重复保存同一个翻译单元")
			}
			seen[key] = true
		}
	}
	source := strings.ToLower(text(localizations["sourceLocale"]))
	if locales[source] {
		return invalid("源语言不能同时作为目标语言")
	}
	locale := strings.ToLower(text(localizations["defaultLocale"]))
	if locale != source && !locales[locale] {
		return invalid("游戏启动语言必须是源语言或已配置的目标语言")
	}
	return nil
}
