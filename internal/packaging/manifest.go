// Package packaging evaluates the provider's package policy without filesystem
// discovery or model execution. The owning service supplies scoped metadata.
package packaging

import (
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"path"
	"slices"
	"strings"
)

type File struct {
	ID          string    `json:"id"`
	Filename    string    `json:"original_filename"`
	DisplayName string    `json:"display_name"`
	Kind        string    `json:"media_kind"`
	Bytes       int64     `json:"byte_size"`
	Exists      bool      `json:"exists"`
	Metadata    *Metadata `json:"metadata"`
}
type Metadata struct {
	Policy   string `json:"packaging_policy"`
	Path     string `json:"virtual_path"`
	Duration *int64 `json:"duration_ms"`
}
type Item struct {
	AssetID string `json:"assetId"`
	Path    string `json:"virtualPath"`
	Bytes   int64  `json:"byteSize"`
	Reason  string `json:"reason"`
}
type Issue struct {
	Code         string  `json:"code"`
	AssetID      *string `json:"assetId"`
	StoryAssetID *string `json:"storyAssetId"`
	Message      string  `json:"message"`
}
type Manifest struct {
	Ready  bool    `json:"ready"`
	Bytes  int64   `json:"totalBytes"`
	Items  []Item  `json:"items"`
	Issues []Issue `json:"issues"`
}

func DefaultPath(f File) string {
	directory := "assets"
	if f.Kind == "video" {
		directory = "video"
	} else if f.Kind == "font" {
		directory = "fonts"
	}
	base := path.Base(f.Filename)
	ext := path.Ext(base)
	if strings.HasPrefix(base, ".") && strings.Count(base, ".") == 1 {
		ext = ""
	}
	if ext == "." {
		ext = ""
	}
	return directory + "/" + f.DisplayName + strings.ToLower(ext)
}
func Build(doc document.Document, files []File) Manifest {
	result := Manifest{Items: []Item{}, Issues: []Issue{}}
	refs := doc.AssetReferences()
	seen := map[string]string{}
	rows := map[string]bool{}
	storyByFile := map[string]string{}
	storyAssets, _ := doc.Value["assets"].([]any)
	for _, v := range storyAssets {
		a := v.(map[string]any)
		storyByFile[a["fileId"].(string)] = a["id"].(string)
	}
	pointer := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	add := func(code, id, story, message string) {
		result.Issues = append(result.Issues, Issue{code, pointer(id), pointer(story), message})
	}
	referenced := func(id string) bool {
		for _, ref := range refs[id] {
			if ref["kind"] != "storyAsset" {
				return true
			}
		}
		return false
	}
	for _, f := range files {
		rows[f.ID] = true
		used := referenced(f.ID)
		policy, virtual := "auto", DefaultPath(f)
		if f.Metadata != nil {
			policy, virtual = f.Metadata.Policy, f.Metadata.Path
		}
		if used && policy == "exclude" {
			add("referenced_asset_excluded", f.ID, storyByFile[f.ID], "被剧本引用的素材已设为强制排除")
		}
		if used && !f.Exists {
			add("missing_asset_file", f.ID, storyByFile[f.ID], "被剧本引用的素材文件不存在")
		}
		include := policy == "include" || (policy == "auto" && used)
		if !include || policy == "exclude" || !f.Exists {
			continue
		}
		fold := textutil.Fold(virtual)
		if prior, ok := seen[fold]; ok {
			add("duplicate_virtual_path", f.ID, "", "虚拟路径与素材 "+prior+" 冲突")
			continue
		}
		seen[fold] = f.ID
		reason := "referenced"
		if policy == "include" {
			reason = "forced"
		}
		result.Items = append(result.Items, Item{f.ID, virtual, f.Bytes, reason})
	}
	for _, v := range storyAssets {
		a := v.(map[string]any)
		file := a["fileId"].(string)
		if !rows[file] && referenced(file) {
			add("missing_asset_record", "", a["id"].(string), "被剧本引用的素材记录不存在")
		}
	}
	slices.SortStableFunc(result.Items, func(a, b Item) int { return strings.Compare(textutil.Fold(a.Path), textutil.Fold(b.Path)) })
	for _, item := range result.Items {
		result.Bytes += item.Bytes
	}
	result.Ready = len(result.Issues) == 0
	return result
}
