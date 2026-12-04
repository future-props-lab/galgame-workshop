package document

import "strconv"

type PortraitItem struct {
	CharacterID  string   `json:"characterId"`
	ExpressionID string   `json:"expressionId"`
	Current      *float64 `json:"currentHeightPercent"`
	Target       *float64 `json:"targetHeightPercent"`
	Status       string   `json:"status"`
}
type PortraitPreview struct {
	StoryRevision int64          `json:"storyRevision"`
	Items         []PortraitItem `json:"items"`
}

func (d Document) PortraitPreview(revision int64, heights map[string]int64) PortraitPreview {
	result := PortraitPreview{StoryRevision: revision, Items: []PortraitItem{}}
	assets := map[string]Object{}
	for _, a := range members(d.Value, "assets") {
		assets[text(a["id"])] = a
	}
	canvasHeight := num(object(object(d.Value["settings"])["canvas"])["height"])
	for _, c := range members(d.Value, "characters") {
		for _, e := range members(c, "expressions") {
			item := PortraitItem{CharacterID: text(c["id"]), ExpressionID: text(e["id"]), Status: "missing_metadata"}
			if e["heightPercent"] != nil {
				current := num(e["heightPercent"])
				item.Current = &current
			}
			asset := assets[text(e["assetId"])]
			if asset["type"] == "image" && asset["role"] == "characterPortrait" {
				if height := heights[text(asset["fileId"])]; height != 0 {
					value := float64(height) / canvasHeight * 100
					target, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 4, 64), 64)
					item.Target = &target
					item.Status = "ready"
				}
			}
			result.Items = append(result.Items, item)
		}
	}
	return result
}
func (d Document) UpgradePortraits(preview PortraitPreview) (Document, error) {
	candidate, err := detached(d.Value)
	if err != nil {
		return Document{}, err
	}
	targets := map[[2]string]float64{}
	for _, item := range preview.Items {
		if item.Status == "ready" && item.Target != nil {
			targets[[2]string{item.CharacterID, item.ExpressionID}] = *item.Target
		}
	}
	for _, c := range members(candidate, "characters") {
		for _, e := range members(c, "expressions") {
			if target, ok := targets[[2]string{text(c["id"]), text(e["id"])}]; ok {
				e["heightPercent"] = target
			}
		}
	}
	return Normalize(candidate)
}
