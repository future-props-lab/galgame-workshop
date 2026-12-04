package document

import "fmt"

// AssetReferences is the shared semantic index for diagnostics, packaging and
// deletion review. Declarations alone do not force an asset into a package.
func (d Document) AssetReferences() map[string][]Object {
	byAsset := map[string][]Object{}
	for _, a := range members(d.Value, "assets") {
		byAsset[text(a["id"])] = []Object{}
	}
	add := func(id string, ref Object) {
		if _, ok := byAsset[id]; ok {
			ref["storyAssetId"] = id
			byAsset[id] = append(byAsset[id], ref)
		}
	}
	for _, c := range members(d.Value, "characters") {
		cid, name := text(c["id"]), text(c["name"])
		for _, e := range members(c, "expressions") {
			label := text(e["label"])
			add(text(e["assetId"]), Object{"kind": "characterExpression", "characterId": cid, "label": "角色“" + name + "”· " + label})
			for i, f := range members(object(e["sequence"]), "frames") {
				add(text(f["assetId"]), Object{"kind": "characterExpressionFrame", "characterId": cid, "label": fmt.Sprintf("角色“%s”· %s · 第 %d 帧", name, label, i+1)})
			}
			add(text(object(e["dialogueAvatar"])["assetId"]), Object{"kind": "dialogueAvatar", "characterId": cid, "label": "角色“" + name + "”· " + label + "对白头像"})
			for _, overlay := range members(e, "overlays") {
				add(text(overlay["assetId"]), Object{"kind": "characterOverlay", "characterId": cid, "label": "角色“" + name + "”· " + label + "· " + text(overlay["name"])})
			}
		}
		for _, skin := range members(c, "portraitSkins") {
			for _, override := range members(skin, "overrides") {
				add(text(override["assetId"]), Object{"kind": "portraitSkin", "characterId": cid, "label": "角色“" + name + "”· 皮肤“" + text(skin["name"]) + "”"})
			}
		}
	}
	presentation := object(d.Value["presentation"])
	add(text(object(presentation["dialogueBox"])["assetId"]), Object{"kind": "dialogueBoxStyle", "label": "个性化 · 对话框底图"})
	for _, c := range members(object(presentation["ui"]), "components") {
		add(text(c["assetId"]), Object{"kind": "uiComponent", "label": "个性化 · 界面组件“" + text(c["name"]) + "”"})
	}
	for _, s := range members(object(presentation["systemMessage"]), "customStyles") {
		add(text(s["assetId"]), Object{"kind": "systemMessageStyle", "label": "个性化 · 消息框样式“" + text(s["name"]) + "”"})
	}
	for _, scene := range members(d.Value, "scenes") {
		for _, layer := range members(scene, "layers") {
			add(text(layer["assetId"]), Object{"kind": "sceneLayer", "sceneId": scene["id"], "label": "场景“" + text(scene["name"]) + "”· " + text(layer["name"])})
		}
	}
	variants, defaults := map[string]map[string]string{}, map[string]string{}
	for _, cg := range members(d.Value, "cgs") {
		id := text(cg["id"])
		variants[id] = map[string]string{}
		defaults[id] = text(cg["defaultVariantId"])
		for _, v := range members(cg, "variants") {
			variants[id][text(v["id"])] = text(v["assetId"])
			add(text(v["assetId"]), Object{"kind": "cgVariant", "cgId": id, "variantId": v["id"], "label": "剧情 CG“" + text(cg["name"]) + "”· " + text(v["label"])})
		}
	}
	for _, c := range members(d.Value, "characters") {
		add(text(object(c["voiceProfile"])["sampleAssetId"]), Object{"kind": "characterVoiceSample", "characterId": c["id"], "label": "角色“" + text(c["name"]) + "”的声线样本"})
	}
	for _, ch := range members(d.Value, "chapters") {
		for _, fragment := range members(ch, "fragments") {
			prefix := text(ch["title"]) + " · " + text(fragment["title"])
			add(text(object(object(fragment["timeline"])["masterAudio"])["assetId"]), Object{"kind": "timelineMaster", "chapterId": ch["id"], "fragmentId": fragment["id"], "label": prefix + " · 时间轴主音轨"})
			for i, b := range members(fragment, "blocks") {
				kind, id := "", ""
				variant := ""
				switch b["type"] {
				case "dialogue":
					kind, id = "dialogueVoice", text(b["voiceAssetId"])
				case "audio":
					kind, id = "audioBlock", text(b["assetId"])
				case "video":
					kind, id = "videoBlock", text(b["assetId"])
				case "showCg":
					variant = text(b["variantId"])
					cg := text(b["cgId"])
					if variant == "" {
						variant = defaults[cg]
					}
					kind, id = "showCg", variants[cg][variant]
				}
				if id == "" {
					continue
				}
				ref := Object{"kind": kind, "chapterId": ch["id"], "fragmentId": fragment["id"], "blockId": b["id"], "label": fmt.Sprintf("%s · Block %d", prefix, i+1)}
				if b["type"] == "showCg" {
					ref["cgId"], ref["variantId"] = b["cgId"], variant
				}
				add(id, ref)
			}
		}
	}
	out := map[string][]Object{}
	for _, a := range members(d.Value, "assets") {
		id, file := text(a["id"]), text(a["fileId"])
		refs := byAsset[id]
		if len(refs) == 0 {
			label := text(a["label"])
			if label == "" {
				label = "故事素材库"
			}
			refs = []Object{{"kind": "storyAsset", "storyAssetId": id, "label": label}}
		}
		out[file] = append(out[file], refs...)
	}
	return out
}
