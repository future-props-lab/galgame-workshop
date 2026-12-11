package assetmeta

import (
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"slices"
	"strings"
	"unicode/utf8"
)

type Edit struct {
	Expected int64   `json:"expectedRevision"`
	Name     *string `json:"displayName"`
	Category *string `json:"category"`
	Path     *string `json:"virtualPath"`
	Policy   *string `json:"packagingPolicy"`
}
type Existing struct {
	Filename, Name, Kind string
	Category, Path       *string
}

func (e Edit) Values(row Existing) (string, string, string, error) {
	bad := func() (string, string, string, error) {
		return "", "", "", fault.New(422, "validation_error", "素材修改字段无效")
	}
	if e.Expected < 0 || e.Name == nil && e.Category == nil && e.Path == nil && e.Policy == nil {
		return bad()
	}
	if e.Name != nil && (!utf8.ValidString(*e.Name) || utf8.RuneCountInString(*e.Name) < 1 || utf8.RuneCountInString(*e.Name) > 255) {
		return bad()
	}
	if e.Path != nil && (!utf8.ValidString(*e.Path) || utf8.RuneCountInString(*e.Path) < 1 || utf8.RuneCountInString(*e.Path) > 512) {
		return bad()
	}
	if e.Policy != nil && !slices.Contains([]string{"auto", "include", "exclude"}, *e.Policy) {
		return bad()
	}
	name := row.Name
	if e.Name != nil {
		name = *e.Name
	}
	name = textutil.Trim(name)
	if name == "" {
		return "", "", "", fault.New(422, "invalid_display_name", "显示名称不能为空")
	}
	category := "other"
	if row.Kind == "video" {
		category = "video"
	} else if row.Kind == "font" {
		category = "font"
	}
	if row.Category != nil {
		category = *row.Category
	}
	if e.Category != nil {
		category = *e.Category
	}
	if _, ok := directories[category]; !ok {
		return bad()
	}
	current := "assets/" + row.Name + strings.ToLower(suffix(row.Filename))
	if row.Kind == "video" {
		current = "video/" + row.Name + strings.ToLower(suffix(row.Filename))
	} else if row.Kind == "font" {
		current = "fonts/" + row.Name + strings.ToLower(suffix(row.Filename))
	}
	if row.Path != nil {
		current = *row.Path
	}
	path := ""
	if e.Path != nil {
		path = strings.Trim(textutil.Trim(strings.ReplaceAll(*e.Path, `\`, "/")), "/")
	} else {
		currentParts := parts(current)
		directory := "."
		if len(currentParts) > 1 {
			directory = strings.Join(currentParts[:len(currentParts)-1], "/")
		}
		if strings.HasPrefix(current, "/") {
			directory = "/" + directory
		}
		if e.Category != nil {
			directory = directories[category]
		}
		path = directory + "/" + name + strings.ToLower(suffix(row.Filename))
	}
	pathParts := parts(path)
	if strings.HasPrefix(path, "/") || slices.Contains(pathParts, "..") || len(pathParts) < 2 {
		return "", "", "", fault.New(422, "invalid_virtual_path", "虚拟路径必须是安全的项目相对路径")
	}
	return name, category, path, nil
}
