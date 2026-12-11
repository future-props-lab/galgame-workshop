package document

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"net/url"
	"slices"
	"sort"
)

type Preview struct {
	Kind           string    `json:"kind"`
	SourceRevision int64     `json:"source_revision"`
	SourceID       string    `json:"source_id"`
	SourceTime     int64     `json:"source_time"`
	Version        string    `json:"version"`
	URLs           []string  `json:"urls"`
	Label          string    `json:"label"`
	Text           string    `json:"text"`
	Peaks          []float64 `json:"peaks"`
	Cells          [][]any   `json:"cells"`
}

// ProjectPreview projects the saved value without silently upgrading it or
// replacing its version fingerprint with the in-memory normalized story.
func ProjectPreview(raw json.RawMessage, revision int64) (*Preview, error) {
	doc, err := detached(raw)
	if err != nil {
		return nil, err
	}
	chapters := slices.Clone(members(doc, "chapters"))
	sort.SliceStable(chapters, func(i, j int) bool { return num(chapters[i]["order"]) < num(chapters[j]["order"]) })
	var chapter Object
	if len(chapters) > 0 {
		chapter = chapters[0]
	}
	for _, ch := range chapters {
		if ch["id"] == doc["entryChapterId"] {
			chapter = ch
			break
		}
	}
	fragments := members(chapter, "fragments")
	var fragment Object
	if len(fragments) > 0 {
		fragment = fragments[0]
	}
	for _, f := range fragments {
		if f["id"] == chapter["entryFragmentId"] {
			fragment = f
			break
		}
	}
	if fragment == nil {
		return nil, nil
	}
	blocks := members(fragment, "blocks")
	if len(blocks) == 0 {
		return nil, nil
	}
	scenes := map[string]Object{}
	for _, scene := range members(doc, "scenes") {
		scenes[text(scene["id"])] = scene
	}
	urls := []string{}
	at := int64(500)
	for _, b := range blocks {
		if b["type"] != "scene" {
			continue
		}
		for _, layer := range members(scenes[text(b["sceneId"])], "layers") {
			if id := text(layer["assetId"]); id != "" {
				urls = append(urls, "/v1/files/"+url.PathEscape(id)+"/thumbnail?size=640")
				if len(urls) == 4 {
					break
				}
			}
		}
		if len(urls) > 0 {
			at = int64(num(b["atMs"])+num(object(b["transition"])["durationMs"])) + 500
			break
		}
	}
	if timeline := object(fragment["timeline"]); len(timeline) > 0 {
		at = min(at, max(0, int64(num(timeline["durationMs"]))-1))
	}
	body, err := jsonio.PythonJSONASCII([]any{revision, doc})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(body)
	return &Preview{Kind: "scene", SourceRevision: revision, SourceID: text(fragment["id"]), SourceTime: at, Version: hex.EncodeToString(hash[:])[:24], URLs: urls, Text: truncate(text(doc["synopsis"]), 400), Peaks: []float64{}, Cells: [][]any{}}, nil
}
