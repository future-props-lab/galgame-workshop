package packaging

import (
	"encoding/json"
	"fmt"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

func Complete(report document.RouteReport, doc document.Document, files []File, manifest Manifest) document.RouteReport {
	report.Errors = append([]document.ReportIssue{}, report.Errors...)
	index := map[string]File{}
	for _, file := range files {
		index[file.ID] = file
	}
	add := func(code, message, path string) {
		report.Errors = append(report.Errors, document.ReportIssue{Code: code, Message: message, Path: path})
	}
	assets := map[string]map[string]any{}
	for i, v := range doc.Value["assets"].([]any) {
		a := v.(map[string]any)
		assets[a["id"].(string)] = a
		if file, ok := index[a["fileId"].(string)]; ok && !file.Exists {
			add("missing_asset_file", "故事素材文件不存在", fmt.Sprintf("/assets/%d", i))
		}
	}
	object := func(v any) map[string]any { o, _ := v.(map[string]any); return o }
	list := func(v any) []any { a, _ := v.([]any); return a }
	for ci, cv := range list(doc.Value["chapters"]) {
		ch := object(cv)
		for fi, fv := range list(ch["fragments"]) {
			f := object(fv)
			timeline := object(f["timeline"])
			master := object(timeline["masterAudio"])
			if master == nil {
				continue
			}
			asset := assets[master["assetId"].(string)]
			file := index[asset["fileId"].(string)]
			path := fmt.Sprintf("/chapters/%d/fragments/%d/timeline/masterAudio/assetId", ci, fi)
			if file.Metadata == nil || file.Metadata.Duration == nil {
				add("timeline_master_audio_duration_unknown", "时间轴主音轨缺少可校验的媒体时长", path)
				continue
			}
			expected, _ := timeline["durationMs"].(json.Number).Int64()
			duration := *file.Metadata.Duration
			if duration < expected-1 || duration > expected+1 {
				add("timeline_master_audio_duration_mismatch", fmt.Sprintf("时间轴主音轨时长与剧情时间轴不一致：%dms / %dms", duration, expected), path)
			}
		}
	}
	seen := map[[2]string]bool{}
	for _, issue := range report.Errors {
		seen[[2]string{issue.Code, issue.Message}] = true
	}
	for _, issue := range manifest.Issues {
		key := [2]string{issue.Code, issue.Message}
		if !seen[key] {
			add(issue.Code, issue.Message, "/assets")
			seen[key] = true
		}
	}
	report.Ready = len(report.Errors) == 0
	return report
}
