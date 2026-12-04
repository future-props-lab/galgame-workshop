package video

import (
	"context"
	"fmt"
	"slices"
	"sort"
)

func decision(block Object) *Decision {
	out := &Decision{Block: text(block["id"]), Prompt: text(block["prompt"]), Choices: []Choice{}}
	for _, c := range members(block["choices"]) {
		out.Choices = append(out.Choices, Choice{ID: text(c["id"]), Text: text(c["text"]), Target: text(c["targetFragmentId"])})
	}
	return out
}

func PlanRoute(ctx context.Context, document Object, selections map[string]string, durations map[string]int64) (Plan, error) {
	plan := emptyPlan()
	chapters := []Object{}
	for _, chapter := range members(document["chapters"]) {
		if !truth(chapter["disabled"]) {
			chapters = append(chapters, chapter)
		}
	}
	sort.SliceStable(chapters, func(i, j int) bool { return integer(chapters[i]["order"]) < integer(chapters[j]["order"]) })
	byChapter := map[string]Object{}
	for _, c := range chapters {
		byChapter[text(c["id"])] = c
	}
	chapterID := text(document["entryChapterId"])
	chapter := byChapter[chapterID]
	if chapter == nil {
		plan.Blockers = append(plan.Blockers, Issue{"missing_entry", "项目入口章节不存在", "/entryChapterId"})
		return plan, nil
	}
	fragmentID := text(chapter["entryFragmentId"])
	blockIndex := 0
	type location struct {
		chapter, fragment string
		index             int
	}
	stack := []location{}
	variables := map[string]any{}
	for _, v := range members(document["variables"]) {
		variables[text(v["id"])] = v["defaultValue"]
	}
	for _, c := range members(document["characters"]) {
		for key, value := range object(c["attributes"]) {
			variables["character."+text(c["id"])+"."+key] = value
		}
	}
	timed := map[location]bool{}
	used := map[string]bool{}
	enter := func(target string) {
		stack = append(stack, location{chapterID, fragmentID, blockIndex + 1})
		fragmentID = target
		blockIndex = 0
	}
	finished := false
	for step := 0; step < 20000; step++ {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		chapter = byChapter[chapterID]
		var fragment Object
		for _, f := range members(chapter["fragments"]) {
			if f["id"] == fragmentID {
				fragment = f
				break
			}
		}
		if chapter == nil || fragment == nil {
			plan.Blockers = append(plan.Blockers, Issue{"missing_fragment", "路线引用了不存在的章节或 Fragment", fmt.Sprintf("/chapters/%s/fragments/%s", chapterID, fragmentID)})
			return plan, nil
		}
		if len(plan.Route.Chapters) == 0 || plan.Route.Chapters[len(plan.Route.Chapters)-1] != chapterID {
			plan.Route.Chapters = append(plan.Route.Chapters, chapterID)
		}
		if len(plan.Route.Fragments) == 0 || plan.Route.Fragments[len(plan.Route.Fragments)-1] != fragmentID {
			plan.Route.Fragments = append(plan.Route.Fragments, fragmentID)
		}
		blocks := members(fragment["blocks"])
		timeline := object(fragment["timeline"])
		visit := location{chapterID, fragmentID, len(stack)}
		if len(timeline) > 0 && !timed[visit] {
			plan.Route.Duration += max(0, integer(timeline["durationMs"]))
			timed[visit] = true
			blockIndex = len(blocks)
			for i, b := range blocks {
				if slices.Contains([]string{"branch", "endChapter", "returnToEntry"}, text(b["type"])) {
					blockIndex = i
					break
				}
			}
		}
		if blockIndex >= len(blocks) {
			if len(stack) > 0 {
				prior := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				chapterID, fragmentID, blockIndex = prior.chapter, prior.fragment, prior.index
				continue
			}
			plan.Route.Ending = "故事结束"
			finished = true
			break
		}
		block := blocks[blockIndex]
		kind := text(block["type"])
		id := text(block["id"])
		if id == "" {
			id = fmt.Sprintf("block-%d", blockIndex)
		}
		switch kind {
		case "branch":
			if slices.Contains(plan.Route.Branches, id) {
				plan.Blockers = append(plan.Blockers, Issue{"repeated_branch", "所选路线重复回到同一分支，无法生成有限视频", "/blocks/" + id})
				return plan, nil
			}
			plan.Route.Branches = append(plan.Route.Branches, id)
			selected, present := selections[id]
			var choice Object
			for _, c := range members(block["choices"]) {
				if text(c["id"]) == selected && present {
					choice = c
					break
				}
			}
			if choice == nil {
				if present {
					plan.Blockers = append(plan.Blockers, Issue{"invalid_choice", "分支选择已失效，请重新选择", "/blocks/" + id})
				}
				plan.Decision = decision(block)
				return plan, nil
			}
			used[id] = true
			plan.Route.Duration += 2000
			enter(text(choice["targetFragmentId"]))
			continue
		case "setVariable":
			key := text(block["variableId"])
			variables[key] = arithmetic(variables[key], block["value"], text(block["operator"]))
			blockIndex++
			continue
		case "if":
			matched, err := evaluate(text(block["condition"]), variables)
			if err != nil {
				plan.Blockers = append(plan.Blockers, Issue{"invalid_condition", err.Error(), "/blocks/" + id})
				return plan, nil
			}
			target := text(block["elseFragmentId"])
			if matched {
				target = text(block["thenFragmentId"])
			}
			if target != "" {
				enter(target)
			} else {
				blockIndex++
			}
			continue
		case "callFragment":
			enter(text(block["targetFragmentId"]))
			continue
		case "endChapter":
			current := -1
			for i, c := range chapters {
				if c["id"] == chapterID {
					current = i
					break
				}
			}
			if current+1 >= len(chapters) {
				plan.Route.Ending = text(block["label"])
				if plan.Route.Ending == "" {
					plan.Route.Ending = "故事结束"
				}
				finished = true
				break
			}
			chapter = chapters[current+1]
			chapterID, fragmentID, blockIndex = text(chapter["id"]), text(chapter["entryFragmentId"]), 0
			stack = nil
			continue
		case "returnToEntry":
			plan.Blockers = append(plan.Blockers, Issue{"return_to_entry_loop", "路线返回项目入口，无法确定有限导出时长", "/blocks/" + id})
			return plan, nil
		default:
			duration, exact := estimate(block, durations)
			plan.Route.Duration += duration
			plan.Route.Exact = plan.Route.Exact && exact
			blockIndex++
		}
		if finished {
			break
		}
	}
	if !finished {
		plan.Blockers = append(plan.Blockers, Issue{"route_step_limit", "路线执行超过安全步数，请检查递归或循环", "/chapters"})
	}
	unused := []string{}
	for id := range selections {
		if !used[id] {
			unused = append(unused, id)
		}
	}
	sort.Strings(unused)
	for _, id := range unused {
		plan.Warnings = append(plan.Warnings, Issue{"unused_selection", "有一项分支选择不在当前路线中，已忽略", "/branchSelections/" + id})
	}
	return plan, nil
}

func PlanFragments(ctx context.Context, document Object, ids []string, durations map[string]int64) (Plan, error) {
	plan := emptyPlan()
	type location struct{ chapter, fragment Object }
	locations := map[string]location{}
	for _, c := range members(document["chapters"]) {
		for _, f := range members(c["fragments"]) {
			locations[text(f["id"])] = location{c, f}
		}
	}
	selected := []location{}
	for i, id := range ids {
		location, exists := locations[id]
		if !exists {
			plan.Blockers = append(plan.Blockers, Issue{"missing_selected_fragment", fmt.Sprintf("所选 Fragment“%s”已不存在", id), fmt.Sprintf("/fragmentIds/%d", i)})
			continue
		}
		selected = append(selected, location)
	}
	if len(plan.Blockers) > 0 {
		return plan, nil
	}
	for _, item := range selected {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		plan.Route.Chapters = append(plan.Route.Chapters, text(item.chapter["id"]))
		plan.Route.Fragments = append(plan.Route.Fragments, text(item.fragment["id"]))
		before := plan.Route.Duration
		if timeline := object(item.fragment["timeline"]); len(timeline) > 0 {
			plan.Route.Duration += max(0, integer(timeline["durationMs"]))
			plan.Route.Durations = append(plan.Route.Durations, plan.Route.Duration-before)
			continue
		}
		for _, block := range members(item.fragment["blocks"]) {
			if slices.Contains([]string{"branch", "if", "callFragment", "endChapter", "returnToEntry"}, text(block["type"])) {
				continue
			}
			duration, exact := estimate(block, durations)
			plan.Route.Duration += duration
			plan.Route.Exact = plan.Route.Exact && exact
		}
		plan.Route.Durations = append(plan.Route.Durations, plan.Route.Duration-before)
	}
	if len(selected) == 1 {
		plan.Route.Ending = text(selected[0].fragment["title"])
		if plan.Route.Ending == "" {
			plan.Route.Ending = "单个片段"
		}
	} else {
		plan.Route.Ending = fmt.Sprintf("%d 个片段", len(selected))
	}
	return plan, nil
}
func clipTime(value int64) string {
	value = max(0, value)
	return fmt.Sprintf("%02dm%02d.%03ds", value/60000, value/1000%60, value%1000)
}
func PlanClip(document Object, clip Clip) Plan {
	plan := emptyPlan()
	var chapter, fragment Object
	for _, c := range members(document["chapters"]) {
		for _, f := range members(c["fragments"]) {
			if text(f["id"]) == clip.Fragment {
				chapter, fragment = c, f
				break
			}
		}
		if fragment != nil {
			break
		}
	}
	if fragment == nil {
		plan.Blockers = append(plan.Blockers, Issue{"missing_clip_fragment", fmt.Sprintf("快速试片 Fragment“%s”已不存在", clip.Fragment), "/clipRange/fragmentId"})
		return plan
	}
	timeline := object(fragment["timeline"])
	if len(timeline) == 0 {
		plan.Blockers = append(plan.Blockers, Issue{"clip_fragment_without_timeline", "快速试片只支持带时间轴的 Fragment", "/clipRange/fragmentId"})
		return plan
	}
	duration := max(0, integer(timeline["durationMs"]))
	if clip.Start >= duration || clip.End > duration {
		plan.Blockers = append(plan.Blockers, Issue{"clip_range_out_of_bounds", "快速试片范围超出了当前 Fragment 的时间轴", "/clipRange"})
		return plan
	}
	plan.Route.Chapters = append(plan.Route.Chapters, text(chapter["id"]))
	plan.Route.Fragments = append(plan.Route.Fragments, clip.Fragment)
	plan.Route.Duration = clip.End - clip.Start
	plan.Route.Durations = append(plan.Route.Durations, plan.Route.Duration)
	title := text(fragment["title"])
	if title == "" {
		title = clip.Fragment
	}
	plan.Route.Ending = title + " · " + clipTime(clip.Start) + "-" + clipTime(clip.End)
	return plan
}
