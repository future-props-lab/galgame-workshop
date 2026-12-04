package document

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
)

// migrateLegacy reproduces the provider's pure 1.0–1.3 input migration. This
// does not validate a story or persist a migration; callers must do both through
// the application's normal validation and explicit versioned write paths.
func migrateLegacy(value any) (Object, error) {
	document, err := detached(value)
	if err != nil {
		return nil, err
	}
	version := document["schemaVersion"]
	if version != nil {
		if _, ok := version.(string); !ok {
			return nil, invalid("故事版本格式无效")
		}
	}
	legacy := version == nil || version == "1.0" || version == "1.1" || version == "1.2" || version == "1.3"
	if legacy {
		document["schemaVersion"] = "1.4"
	}
	chapters, err := objects(document, "chapters")
	if err != nil {
		return nil, err
	}
	for _, chapter := range chapters {
		fallback(chapter, "disabled", false)
	}
	document["chapters"] = array(chapters)
	if !truth(document["entryChapterId"]) && len(chapters) > 0 {
		first := chapters[0]
		for _, chapter := range chapters[1:] {
			earlier, err := less(defaultValue(chapter, "order", 1), defaultValue(first, "order", 1))
			if err != nil {
				return nil, err
			}
			if earlier {
				first = chapter
			}
		}
		document["entryChapterId"] = first["id"]
	}
	fallback(document, "characterAttributeTemplates", []any{})
	characters, err := objects(document, "characters")
	if err != nil {
		return nil, err
	}
	for index, character := range characters {
		fallback(character, "themeColor", themePalette[index%len(themePalette)])
		avatar, err := dictionary(character["dialogueAvatar"])
		if err != nil {
			return nil, err
		}
		crop := pop(avatar, "crop")
		character["dialogueAvatar"] = avatar
		expressions, err := objects(character, "expressions")
		if err != nil {
			return nil, err
		}
		for _, expression := range expressions {
			fallback(expression, "renderMode", "staticImage")
			if crop != nil {
				fallback(expression, "dialogueAvatar", Object{"source": "portrait", "crop": crop})
			}
		}
		character["expressions"] = array(expressions)
	}
	document["characters"] = array(characters)
	settings, err := dictionary(document["settings"])
	if err != nil {
		return nil, err
	}
	stage, err := dictionary(settings["characterStage"])
	if err != nil {
		return nil, err
	}
	if scale := pop(stage, "defaultScale"); scale != nil {
		fallback(stage, "legacyDefaultScale", scale)
	}
	fallback(stage, "defaultHeightPercent", 100)
	if _, exists := stage["positionPresets"]; !exists {
		hasLegacy := false
		for _, key := range []string{"positions", "anchorX", "anchorY"} {
			if _, exists := stage[key]; exists {
				hasLegacy = true
			}
		}
		positions, err := dictionary(pop(stage, "positions"))
		if err != nil {
			return nil, err
		}
		y, exists := stage["anchorY"]
		delete(stage, "anchorY")
		if !exists {
			y = 50
			if hasLegacy {
				y = 100
			}
		}
		delete(stage, "anchorX")
		presets := []any{}
		for _, preset := range []struct {
			id, name, key string
			x             any
		}{
			{"position-outer-left", "极左", "", 12}, {"position-left", "左", "left", 25}, {"position-center-left", "中左", "centerLeft", 37.5}, {"position-center", "中", "center", 50}, {"position-center-right", "中右", "centerRight", 62.5}, {"position-right", "右", "right", 75}, {"position-outer-right", "极右", "", 88},
		} {
			x := preset.x
			if preset.key != "" {
				x = defaultValue(positions, preset.key, x)
			}
			item := Object{"id": preset.id, "name": preset.name, "x": x, "y": y}
			if preset.key != "" {
				item["builtinKey"] = preset.key
			}
			presets = append(presets, item)
		}
		stage["positionPresets"] = presets
	}
	fallback(stage, "defaultPositionId", "position-center")
	fallback(stage, "anchor", "center")
	settings["characterStage"] = stage
	document["settings"] = settings
	assets, err := objects(document, "assets")
	if err != nil {
		return nil, err
	}
	for _, asset := range assets {
		if asset["role"] == "sceneBackground" {
			asset["role"] = "sceneLayer"
		}
	}
	document["assets"] = array(assets)
	fallback(document, "sceneGroups", []any{})
	if version == nil || version == "1.0" || version == "1.1" {
		if err := splitLegacyScenes(document, chapters); err != nil {
			return nil, err
		}
	}
	return document, nil
}

func splitLegacyScenes(document Object, chapters []Object) error {
	scenes, err := objects(document, "scenes")
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, scene := range scenes {
		if truth(scene["id"]) {
			used[pythonText(scene["id"])] = true
		}
	}
	type sceneBackground struct{ scene, background string }
	split := map[sceneBackground]string{}
	normalized := []any{}
	for _, scene := range scenes {
		backgrounds, err := objects(scene, "backgrounds")
		if err != nil {
			return err
		}
		delete(scene, "backgrounds")
		defaultID := pop(scene, "defaultBackgroundId")
		if len(backgrounds) == 0 {
			fallback(scene, "layers", []any{})
			normalized = append(normalized, scene)
			continue
		}
		first := 0
		for index, background := range backgrounds {
			if reflect.DeepEqual(background["id"], defaultID) {
				first = index
				break
			}
		}
		ordered := append([]Object{backgrounds[first]}, backgrounds[:first]...)
		ordered = append(ordered, backgrounds[first+1:]...)
		for index, background := range ordered {
			sceneID := pythonText(defaultValue(scene, "id", "scene"))
			backgroundID := pythonText(defaultValue(background, "id", fmt.Sprintf("layer-%d", index+1)))
			target := sceneID
			if index > 0 {
				sum := sha1.Sum([]byte(sceneID + ":" + backgroundID))
				digest := hex.EncodeToString(sum[:])[:10]
				prefix := strings.TrimRight(truncate(sceneID+"-"+backgroundID, 53), "-")
				target = prefix + "-" + digest
				if used[target] {
					target = strings.TrimRight(truncate(sceneID, 52), "-") + "-" + digest
				}
				used[target] = true
			}
			split[sceneBackground{sceneID, backgroundID}] = target
			copy := Object{}
			for key, value := range scene {
				copy[key] = value
			}
			copy["id"] = target
			if index > 0 {
				suffix := background["label"]
				if !truth(suffix) {
					suffix = backgroundID
				}
				copy["name"] = truncate(pythonText(defaultValue(scene, "name", sceneID))+" · "+pythonText(suffix), 120)
			}
			name := background["label"]
			if !truth(name) {
				name = backgroundID
			}
			copy["layers"] = []any{Object{"id": backgroundID, "name": pythonText(name), "assetId": background["assetId"], "distance": 1, "offsetX": 0, "offsetY": 0}}
			normalized = append(normalized, copy)
		}
	}
	document["scenes"] = normalized
	for _, chapter := range chapters {
		fragments, err := objects(chapter, "fragments")
		if err != nil {
			return err
		}
		for _, fragment := range fragments {
			blocks, err := objects(fragment, "blocks")
			if err != nil {
				return err
			}
			for _, block := range blocks {
				if block["type"] != "scene" {
					continue
				}
				sceneID := pythonText(defaultValue(block, "sceneId", ""))
				if backgroundID := pop(block, "backgroundId"); backgroundID != nil {
					target, found := split[sceneBackground{sceneID, pythonText(backgroundID)}]
					if !found {
						target = sceneID
					}
					block["sceneId"] = target
				}
			}
		}
	}
	return nil
}
