package document

import "github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"

func (d Document) RepairFile(storyAssetID, fileID, kind string) (Document, error) {
	payload, err := detached(d.Value)
	if err != nil {
		return Document{}, err
	}
	for _, a := range members(payload, "assets") {
		if text(a["id"]) != storyAssetID {
			continue
		}
		if a["type"] != kind {
			return Document{}, fault.New(400, "media_kind_mismatch", "替换文件类型与故事素材不一致")
		}
		a["fileId"] = fileID
		return Normalize(payload)
	}
	return Document{}, fault.New(404, "story_asset_not_found", "故事素材不存在")
}
