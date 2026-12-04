package document

import "math"

func portraitBefore(portrait Object) {
	if portrait == nil {
		return
	}
	switch portrait["mode"] {
	case "hidden":
		portrait["mode"] = "stage"
		fallback(portrait, "visible", false)
	case "solo":
		portrait["mode"] = "soloLegacy"
	}
}

func beforeModels(document Object) error {
	for _, asset := range members(document, "assets") {
		if asset["type"] != "image" {
			continue
		}
		switch asset["role"] {
		case "dateHud", "quickControls", "choicePanel", "advanceIndicator":
			asset["role"] = "uiComponent"
		case "sceneBackground":
			asset["role"] = "sceneLayer"
		}
	}
	if ui := object(object(document["presentation"])["ui"]); ui != nil {
		if !truth(ui["components"]) {
			ui["components"] = []any{}
		}
		components, err := objects(ui, "components")
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, component := range components {
			if truth(component["assetId"]) {
				known[text(component["assetId"])] = true
			}
		}
		for _, slot := range []struct {
			key, id, name string
			x, y, width   int
			visibility    string
			layer         int
		}{
			{"dateHudAssetId", "legacy-date-hud", "日期 HUD", 2, 2, 32, "always", 3},
			{"quickControlsAssetId", "legacy-quick-controls", "快捷控制栏", 2, 82, 23, "dialogue", 5},
			{"choicePanelAssetId", "legacy-choice-panel", "分支选项底板", 10, 34, 80, "choices", 1},
			{"advanceIndicatorAssetId", "legacy-advance-indicator", "继续指示符", 88, 80, 5, "dialogue", 5},
		} {
			id := pop(ui, slot.key)
			if !truth(id) || known[text(id)] {
				continue
			}
			components = append(components, Object{"id": slot.id, "name": slot.name, "assetId": id, "x": slot.x, "y": slot.y, "width": slot.width, "visibility": slot.visibility, "layer": slot.layer})
			known[text(id)] = true
		}
		ui["components"] = array(components)
	}
	for _, chapter := range members(document, "chapters") {
		for _, fragment := range members(chapter, "fragments") {
			for _, block := range members(fragment, "blocks") {
				switch block["type"] {
				case "scene":
					for _, key := range []string{"clearCharacters", "clear_characters"} {
						if value, exists := block[key]; exists && value == nil {
							block[key] = true
						}
					}
				case "dialogue":
					fallback(block, "voiceVolume", 100)
					if block["voiceVolume"] == nil {
						block["voiceVolume"] = 100
					}
					portraitBefore(object(block["portrait"]))
				case "paragraphParams":
					speed := pop(block, "textSpeedMs")
					pop(block, "autoAdvanceMs")
					pop(block, "skippable")
					if _, exists := block["textSpeedCps"]; !exists && speed != nil {
						value, valid := numeric(speed)
						if !valid {
							return invalid("旧版文本速度格式无效")
						}
						if value == 0 {
							block["revealEffect"] = "instant"
						} else {
							block["textSpeedCps"] = int(math.Max(1, math.Min(240, math.RoundToEven(1000/value))))
						}
					}
				case "audio":
					if block["channel"] == "sfx" {
						fallback(block, "volume", 100)
						fallback(block, "loop", false)
						fallback(block, "fadeMs", 0)
					} else {
						fallback(block, "volume", 70)
						fallback(block, "loop", true)
						fallback(block, "fadeMs", 1000)
					}
				}
			}
		}
	}
	return nil
}
