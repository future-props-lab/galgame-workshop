package video

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

const CompilerVersion = "galgame-render-plan-v3"

var Presets = map[string][3]int{"1080p30": {1920, 1080, 30}, "720p30": {1280, 720, 30}, "1080p60": {1920, 1080, 60}, "720p60": {1280, 720, 60}}

type File struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Bytes    int64  `json:"bytes"`
	Updated  string `json:"updatedAt"`
}
type Capacity struct {
	Missing   []string `json:"missing_programs"`
	FontIssue *string  `json:"font_issue"`
	Free      int64    `json:"free_bytes"`
}
type Preview struct {
	Ready       bool      `json:"ready"`
	Revision    int64     `json:"storyRevision"`
	Preset      string    `json:"preset"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	FPS         int       `json:"fps"`
	Fingerprint string    `json:"previewFingerprint"`
	Route       Route     `json:"route"`
	Decision    *Decision `json:"nextDecision"`
	Blockers    []Issue   `json:"blockers"`
	Warnings    []Issue   `json:"warnings"`
}

func (o Options) Validate() error {
	bad := func() error {
		return fault.New(422, "validation_error", "视频导出范围、分支或取景框无效")
	}
	if o.Expected < 0 || o.Scope != "route" && o.Scope != "fragments" && o.Scope != "clip" || Presets[o.Preset] == [3]int{} || o.Locale == "" {
		return bad()
	}
	if o.Scope == "fragments" && len(o.Fragments) == 0 || o.Scope != "fragments" && len(o.Fragments) > 0 || o.Scope != "route" && len(o.Selections) > 0 || o.Scope == "clip" && o.Clip == nil || o.Scope != "clip" && o.Clip != nil {
		return bad()
	}
	seen := map[string]bool{}
	for _, id := range o.Fragments {
		if seen[id] {
			return bad()
		}
		seen[id] = true
	}
	seen = map[string]bool{}
	for _, s := range o.Selections {
		if seen[s.Block] {
			return bad()
		}
		seen[s.Block] = true
	}
	if c := o.Clip; c != nil && (c.Start < 0 || c.End <= c.Start || c.End-c.Start > 300000) {
		return bad()
	}
	c := o.Capture
	if c.X < 0 || c.Y < 0 || c.X > 1600 || c.Y > 900 || c.Width < 320 || c.Height < 180 || c.Width > 1920 || c.Height > 1080 || c.X%2 != 0 || c.Y%2 != 0 || c.Width%2 != 0 || c.Height%2 != 0 || c.Width*9 != c.Height*16 || c.X+c.Width > 1920 || c.Y+c.Height > 1080 {
		return bad()
	}
	return nil
}
func FingerprintTime(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, value); err == nil {
			t = t.UTC()
			if t.Nanosecond()/1000 != 0 {
				return t.Format("2006-01-02T15:04:05.000000")
			}
			return t.Format("2006-01-02T15:04:05")
		}
	}
	return value
}

func BuildPreview(ctx context.Context, document Object, revision int64, options Options, files []File, available map[string]bool, durations map[string]int64, capacity Capacity) (Preview, error) {
	var out Preview
	if err := options.Validate(); err != nil {
		return out, err
	}
	blockers := []Issue{}
	if revision != options.Expected {
		blockers = append(blockers, Issue{"story_revision_conflict", fmt.Sprintf("Story 已更新到 revision %d，请刷新后重新预览", revision), "/expectedStoryRevision"})
	}
	assetDurations := map[string]int64{}
	for i, asset := range members(document["assets"]) {
		id := text(asset["fileId"])
		if duration, ok := durations[id]; ok {
			assetDurations[text(asset["id"])] = duration
		}
		if !available[id] {
			label := text(asset["label"])
			if label == "" {
				label = text(asset["id"])
			}
			blockers = append(blockers, Issue{"missing_asset", fmt.Sprintf("素材“%s”不可用", label), fmt.Sprintf("/assets/%d", i)})
		}
	}
	for _, program := range capacity.Missing {
		blockers = append(blockers, Issue{"renderer_dependency_missing", "视频导出缺少运行程序：" + program, "/renderer"})
	}
	if capacity.FontIssue != nil && *capacity.FontIssue != "" {
		blockers = append(blockers, Issue{"renderer_font_missing", *capacity.FontIssue, "/renderer/fonts"})
	}
	var plan Plan
	var err error
	switch options.Scope {
	case "fragments":
		plan, err = PlanFragments(ctx, document, options.Fragments, assetDurations)
	case "clip":
		plan = PlanClip(document, *options.Clip)
	default:
		selections := map[string]string{}
		for _, s := range options.Selections {
			selections[s.Block] = s.Choice
		}
		plan, err = PlanRoute(ctx, document, selections, assetDurations)
		if err == nil && len(plan.Route.Fragments) > 0 && len(plan.Route.Durations) == 0 {
			fragments, e := PlanFragments(ctx, document, plan.Route.Fragments, assetDurations)
			if e != nil {
				return out, e
			}
			plan.Route.Durations = fragments.Route.Durations
			if len(plan.Route.Durations) > 0 {
				var total int64
				for _, n := range plan.Route.Durations {
					total += n
				}
				plan.Route.Durations[len(plan.Route.Durations)-1] += max(0, plan.Route.Duration-total)
			}
		}
	}
	if err != nil {
		return out, err
	}
	blockers = append(blockers, plan.Blockers...)
	bitrate := 10.
	if options.Preset == "720p30" {
		bitrate = 6
	} else if options.Preset == "1080p60" {
		bitrate = 18
	}
	work := max(int64(2<<30), int64(math.RoundToEven(float64(plan.Route.Duration)/1000*bitrate*1000000/8*3)))
	if capacity.Free < work {
		blockers = append(blockers, Issue{"insufficient_disk_space", "可用磁盘空间不足以安全完成本次视频导出", "/renderer/disk"})
	}
	ordered := append([]File{}, files...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	for i := range ordered {
		ordered[i].Updated = FingerprintTime(ordered[i].Updated)
	}
	fragments := options.Fragments
	if fragments == nil {
		fragments = []string{}
	}
	selections := options.Selections
	if selections == nil {
		selections = []BranchSelection{}
	}
	payload := map[string]any{"compilerVersion": CompilerVersion, "storyRevision": revision, "locale": options.Locale, "preset": options.Preset, "scope": options.Scope, "fragmentIds": fragments, "clipRange": options.Clip, "branchSelections": selections, "captureFrame": options.Capture, "route": plan.Route, "decision": plan.Decision, "assets": ordered}
	raw, err := jsonio.PythonJSON(payload)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	preset := Presets[options.Preset]
	return Preview{Ready: len(blockers) == 0 && plan.Decision == nil, Revision: revision, Preset: options.Preset, Width: preset[0], Height: preset[1], FPS: preset[2], Fingerprint: hex.EncodeToString(sum[:]), Route: plan.Route, Decision: plan.Decision, Blockers: blockers, Warnings: plan.Warnings}, nil
}
