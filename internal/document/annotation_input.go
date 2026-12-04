package document

import (
	"encoding/json"
	"regexp"
)

var annotationStableID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func validateAnnotationMappings(raw json.RawMessage) error {
	var value struct {
		Speakers  map[string]string   `json:"speakerMap"`
		Overrides map[string][]string `json:"segmentSpeakerOverrides"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	for source, target := range value.Speakers {
		if !annotationStableID.MatchString(source) || !annotationStableID.MatchString(target) {
			return invalid("说话人映射必须使用稳定 ID")
		}
	}
	for segment, speakers := range value.Overrides {
		if !annotationStableID.MatchString(segment) || len(speakers) == 0 {
			return invalid("片段说话人覆盖必须使用非空且不重复的稳定 ID")
		}
		seen := map[string]bool{}
		for _, speaker := range speakers {
			if !annotationStableID.MatchString(speaker) || seen[speaker] {
				return invalid("片段说话人覆盖必须使用非空且不重复的稳定 ID")
			}
			seen[speaker] = true
		}
	}
	return nil
}
