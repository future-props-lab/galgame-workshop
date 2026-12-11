// Package snapshot owns Galgame portable project values. It never opens a
// business database or publishes an original; the provider coordinates that.
package snapshot

import (
	"bytes"
	"encoding/json"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

type Values struct {
	Title          string           `json:"title"`
	Status         string           `json:"status"`
	Document       document.Object  `json:"document"`
	Assets         []map[string]any `json:"assets"`
	Language       string           `json:"language"`
	Concurrency    int              `json:"concurrency"`
	ModelReference any              `json:"model_reference"`
}

func invalid() error {
	return fault.New(422, "invalid_project_snapshot", "Galgame 项目快照结构或素材元数据无效")
}

func HasModelHint(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	case json.Number:
		n, err := v.Float64()
		return err == nil && n != 0
	default:
		return true
	}
}
func decode(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(target)
}
func text(value any) string {
	// Portable identifiers and labels are strings in valid provider exports.
	// Preserve Python's scalar coercion for older hand-built packages too.
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return string(v)
	case bool:
		if v {
			return "True"
		}
		return ""
	default:
		return ""
	}
}
func integer(value any) (int64, bool) {
	n, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseInt(string(n), 10, 64)
	return v, err == nil
}
func parts(value string) []string {
	out := []string{}
	for _, part := range strings.Split(value, "/") {
		if part != "" && part != "." {
			out = append(out, part)
		}
	}
	return out
}

func Validate(raw json.RawMessage, manifest projectarchive.Manifest) (Values, error) {
	var out Values
	var payload map[string]any
	if decode(raw, &payload) != nil || payload == nil {
		return out, invalid()
	}
	version, valid := integer(payload["schema_version"])
	if number, ok := payload["schema_version"].(json.Number); ok {
		n, err := number.Float64()
		if err == nil && n == 1 {
			version, valid = 1, true
		}
	}
	if payload["schema_version"] == true {
		version, valid = 1, true
	}
	if !valid || version != 1 {
		return out, invalid()
	}
	source, ok := payload["project"].(map[string]any)
	if !ok {
		return out, invalid()
	}
	projectRaw, _ := json.Marshal(source)
	projectRaw, err := contracts.Normalize("GalgameWorkshopProjectCreateIn", projectRaw)
	if err != nil {
		return out, invalid()
	}
	var project struct {
		Title string `json:"title"`
	}
	if json.Unmarshal(projectRaw, &project) != nil {
		return out, invalid()
	}
	project.Title = textutil.Trim(project.Title)
	if project.Title == "" {
		return out, invalid()
	}
	out.Status = text(source["status"])
	if out.Status != "draft" && out.Status != "completed" {
		return out, invalid()
	}
	title := []rune(project.Title)
	if len(title) > 116 {
		title = title[:116]
	}
	out.Title = string(title) + "（副本）"
	story, err := document.Normalize(payload["story"])
	if err != nil {
		return out, invalid()
	}
	out.Document = story.Value
	declared := map[string]projectarchive.Asset{}
	for _, asset := range manifest.Assets {
		declared[asset.ID] = asset
	}
	items, ok := payload["assets"].([]any)
	if !ok {
		return out, invalid()
	}
	out.Assets = []map[string]any{}
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return out, invalid()
		}
		id := text(record["id"])
		filename := text(record["original_filename"])
		// pathlib.Path.name drops trailing separators, retaining the final part.
		filename = path.Base(strings.TrimRight(filename, "/"))
		if filename == "." || filename == "/" {
			filename = ""
		}
		name := textutil.Trim(text(record["display_name"]))
		virtual := text(record["virtual_path"])
		count, valid := integer(record["byte_size"])
		revisionValue, present := record["transcript_revision"]
		if !present {
			revisionValue = json.Number("0")
		}
		revision, validRevision := integer(revisionValue)
		kind, _ := record["media_kind"].(string)
		category, _ := record["category"].(string)
		policy, _ := record["packaging_policy"].(string)
		status, _ := record["transcript_status"].(string)
		source := record["transcript_source"]
		if id == "" || ids[id] || declared[id].ID == "" || filename == "" || name == "" || !valid || count < 1 || !validRevision || revision < 0 ||
			!slices.Contains([]string{"image", "video", "audio", "font", "document"}, kind) || text(record["mime_type"]) == "" ||
			!slices.Contains([]string{"character", "scene", "cg", "bgm", "ambient", "sfx", "voice", "video", "font", "other"}, category) ||
			!slices.Contains([]string{"auto", "include", "exclude"}, policy) || !slices.Contains([]string{"pending", "queued", "running", "ready", "failed"}, status) ||
			(source != nil && source != "asr" && source != "manual") || strings.HasPrefix(virtual, "/") || slices.Contains(parts(virtual), "..") || len(parts(virtual)) < 2 || paths[textutil.Fold(virtual)] {
			return out, invalid()
		}
		// Byte count must also agree with the independently verified envelope.
		if count != declared[id].Bytes {
			return out, invalid()
		}
		for _, field := range []string{"width", "height", "duration_ms"} {
			if value := record[field]; value != nil {
				n, valid := integer(value)
				if !valid || n < 0 {
					return out, invalid()
				}
			}
		}
		rawRecord, _ := json.Marshal(record)
		metadata, err := contracts.Normalize("SnapshotMediaMetadata", rawRecord)
		if err != nil {
			return out, invalid()
		}
		var normalized map[string]any
		if decode(metadata, &normalized) != nil {
			return out, invalid()
		}
		segments, exists := record["transcript_segments"]
		if !exists {
			segments = []any{}
		}
		segmentItems, ok := segments.([]any)
		if !ok {
			return out, invalid()
		}
		normalizedSegments := []any{}
		for _, segment := range segmentItems {
			rawSegment, _ := json.Marshal(segment)
			value, err := contracts.Normalize("GalgameTranscriptSegmentOut", rawSegment)
			if err != nil {
				return out, invalid()
			}
			var v any
			if decode(value, &v) != nil {
				return out, invalid()
			}
			normalizedSegments = append(normalizedSegments, v)
		}
		for key, value := range normalized {
			record[key] = value
		}
		record["id"], record["original_filename"], record["display_name"] = id, filename, name
		record["transcript_revision"], record["transcript_segments"] = revision, normalizedSegments
		out.Assets = append(out.Assets, record)
		ids[id], paths[textutil.Fold(virtual)] = true, true
	}
	if len(ids) != len(declared) {
		return out, invalid()
	}
	for _, value := range out.Document["assets"].([]any) {
		asset := value.(map[string]any)
		id := text(asset["fileId"])
		if id != "" && !ids[id] {
			return out, invalid()
		}
	}
	settings, ok := payload["asset_settings"].(map[string]any)
	if !ok {
		settings = map[string]any{}
	}
	out.Language = text(settings["default_language"])
	if out.Language == "" {
		out.Language = "auto"
	}
	if !slices.Contains([]string{"auto", "zh", "ja"}, out.Language) {
		return out, invalid()
	}
	concurrency, present := settings["concurrency"]
	if !present {
		concurrency = json.Number("2")
	}
	n, valid := integer(concurrency)
	if boolean, ok := concurrency.(bool); ok && boolean {
		n, valid = 1, true
	}
	if !valid || n < 1 || n > 8 {
		return out, invalid()
	}
	out.Concurrency = int(n)
	out.ModelReference = settings["model_reference"]
	return out, nil
}

func (v Values) WithFiles(identities map[string]string) (document.Document, error) {
	raw, err := json.Marshal(v.Document)
	if err != nil {
		return document.Document{}, err
	}
	var detached document.Object
	if decode(raw, &detached) != nil {
		return document.Document{}, invalid()
	}
	for _, value := range detached["assets"].([]any) {
		asset := value.(map[string]any)
		old := text(asset["fileId"])
		replacement, exists := identities[old]
		if !exists || replacement == "" {
			return document.Document{}, invalid()
		}
		asset["fileId"] = replacement
	}
	return document.Normalize(detached)
}
