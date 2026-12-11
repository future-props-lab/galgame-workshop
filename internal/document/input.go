package document

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
)

// NormalizeInput uses provider-owned declarations. Story custom validators run
// before structural validation, just as they do for direct document editing.
func NormalizeInput(name string, raw json.RawMessage) (json.RawMessage, error) {
	switch name {
	case "GalgameStoryMigrationRunIn":
	case "GalgameVideoExportPreviewIn", "GalgameVideoExportCreateIn", "GalgameVideoExportFrameIn":
	case "GalgameWorkshopProjectCreateIn", "GalgameWorkshopProjectPatchIn", "GalgameStorySnapshotRestoreIn", "GalgamePortraitUpgradeApplyIn", "GalgameAssetImportPreviewIn", "GalgameTranscriptPatchIn", "GalgameVoiceMatchIn", "GalgameProjectAssetPatchIn", "GalgameAsrSettingsPatchIn", "GalgameTranscriptionCreateIn", "GalgameMissingAssetRepairIn":
	case "GalgameStoryDocumentPutIn", "GalgameAnnotationImportIn":
		value, err := detached(raw)
		if err != nil {
			return nil, err
		}
		doc, err := Normalize(value["document"])
		if err != nil {
			return nil, err
		}
		value["document"] = doc.Value
		raw, err = json.Marshal(value)
		if err != nil {
			return nil, err
		}
	default:
		return nil, invalid("请求接口无效")
	}
	normalized, err := contracts.Normalize(name, raw)
	if err == nil && name == "GalgameAsrSettingsPatchIn" {
		var original, value map[string]json.RawMessage
		if err := json.Unmarshal(raw, &original); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(normalized, &value); err != nil {
			return nil, err
		}
		if _, alias := original["modelId"]; !alias {
			if _, field := original["model_id"]; !field {
				delete(value, "modelId")
			}
		}
		normalized, err = json.Marshal(value)
	}
	if err == nil && name == "GalgameProjectAssetPatchIn" {
		var value map[string]any
		if err := json.Unmarshal(normalized, &value); err != nil {
			return nil, err
		}
		if value["displayName"] == nil && value["category"] == nil && value["virtualPath"] == nil && value["packagingPolicy"] == nil {
			return nil, fault.New(422, "validation_error", "至少需要提供一个修改字段")
		}
	}
	if err == nil && name == "GalgameAnnotationImportIn" {
		normalized, err = contracts.Project(name, normalized)
		if err != nil {
			return nil, err
		}
		if err = validateAnnotationMappings(normalized); err != nil {
			return nil, err
		}
	}
	return normalized, err
}
func (d Document) Block(fragmentID, blockID string) (json.RawMessage, error) {
	b, err := targetBlock(d.Value, fragmentID, blockID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(b)
}
