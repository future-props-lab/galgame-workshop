// Package assetmeta owns Galgame catalog naming and metadata policy.
package assetmeta

import (
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"golang.org/x/text/unicode/norm"
	"path"
	"strings"
	"unicode"
)

var directories = map[string]string{"character": "characters", "scene": "backgrounds", "cg": "cg", "bgm": "bgm", "ambient": "se", "sfx": "se", "voice": "voice", "video": "video", "font": "fonts", "other": "assets"}

type ImportPlan struct {
	Original string   `json:"originalName"`
	Final    string   `json:"finalName"`
	Path     string   `json:"virtualPath"`
	Reasons  []string `json:"reasons"`
}

func parts(value string) []string {
	out := []string{}
	for _, v := range strings.Split(value, "/") {
		if v != "" && v != "." {
			out = append(out, v)
		}
	}
	return out
}
func suffix(name string) string {
	base := name
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	i := strings.LastIndex(base, ".")
	if i <= 0 || i == len(base)-1 {
		return ""
	}
	return base[i:]
}
func NormalizeFilename(value string) (string, []string) {
	reasons := []string{}
	normalizedPath := strings.ReplaceAll(value, `\`, "/")
	p := parts(normalizedPath)
	base := ""
	if len(p) > 0 {
		base = p[len(p)-1]
	}
	if base != value {
		reasons = append(reasons, "已移除原始路径")
	}
	normalized := norm.NFC.String(base)
	var reserved strings.Builder
	badRun := false
	for _, r := range normalized {
		bad := r <= 0x1f || r == 0x7f || strings.ContainsRune(`%#?&<>:"|*`, r)
		if bad {
			if !badRun {
				reserved.WriteRune('-')
			}
			badRun = true
		} else {
			reserved.WriteRune(r)
			badRun = false
		}
	}
	var whitespace strings.Builder
	space := false
	for _, r := range reserved.String() {
		if unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) {
			if !space {
				whitespace.WriteByte(' ')
			}
			space = true
		} else {
			whitespace.WriteRune(r)
			space = false
		}
	}
	cleaned := strings.TrimRight(textutil.Trim(whitespace.String()), ". ")
	var collapsed strings.Builder
	hyphen := false
	for _, r := range cleaned {
		if r != '-' || !hyphen {
			collapsed.WriteRune(r)
		}
		hyphen = r == '-'
	}
	cleaned = collapsed.String()
	if cleaned != normalized {
		reasons = append(reasons, "已替换控制字符或保留符号")
	}
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		cleaned = "asset" + strings.ToLower(suffix(normalized))
		reasons = append(reasons, "空文件名已使用安全名称")
	}
	runes := []rune(cleaned)
	if len(runes) > 255 {
		cleaned = string(runes[:255])
	}
	return cleaned, reasons
}
func Plan(filenames []string, category string, existing []string) ([]ImportPlan, error) {
	directory, ok := directories[category]
	if !ok || len(filenames) < 1 || len(filenames) > 500 {
		return nil, fault.New(422, "validation_error", "素材类别或导入数量无效")
	}
	used := map[string]bool{}
	for _, value := range existing {
		if path.Dir(value) == directory {
			used[textutil.Fold(path.Base(value))] = true
		}
	}
	result := []ImportPlan{}
	for _, original := range filenames {
		name, reasons := NormalizeFilename(original)
		ext := suffix(name)
		stem := strings.TrimSuffix(name, ext)
		candidate := name
		for n := 2; used[textutil.Fold(candidate)]; n++ {
			candidate = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		used[textutil.Fold(candidate)] = true
		if candidate != name {
			reasons = append(reasons, "同名文件已追加序号")
		}
		result = append(result, ImportPlan{original, candidate, directory + "/" + candidate, reasons})
	}
	return result, nil
}
