package document

import (
	"fmt"
	"slices"
	"sort"
)

type ReportIssue struct {
	Code       string  `json:"code"`
	Message    string  `json:"message"`
	Path       string  `json:"path"`
	ChapterID  *string `json:"chapter_id"`
	FragmentID *string `json:"fragment_id"`
	BlockID    *string `json:"block_id"`
}
type ChapterReport struct {
	ChapterID   string     `json:"chapter_id"`
	Reachable   []string   `json:"reachable_fragment_ids"`
	Unreachable []string   `json:"unreachable_fragment_ids"`
	Endings     []string   `json:"ending_ids"`
	Cycles      [][]string `json:"cycles"`
}
type RouteReport struct {
	ProjectID     string          `json:"project_id"`
	StoryRevision int64           `json:"story_revision"`
	Ready         bool            `json:"ready"`
	Errors        []ReportIssue   `json:"errors"`
	Warnings      []ReportIssue   `json:"warnings"`
	Chapters      []ChapterReport `json:"chapters"`
}
type stringSet map[string]bool

func keys(s stringSet) []string {
	out := []string{}
	for id := range s {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
func issue(code, message, path, chapter, fragment, block string) ReportIssue {
	p := func(v string) *string {
		if v == "" {
			return nil
		}
		return &v
	}
	return ReportIssue{code, message, path, p(chapter), p(fragment), p(block)}
}
func strongComponents(nodes stringSet, edges map[string]stringSet) [][]string {
	index := 0
	indices, low := map[string]int{}, map[string]int{}
	stack := []string{}
	onStack := stringSet{}
	out := [][]string{}
	var visit func(string)
	visit = func(node string) {
		indices[node], low[node] = index, index
		index++
		stack = append(stack, node)
		onStack[node] = true
		for _, target := range keys(edges[node]) {
			if !nodes[target] {
				continue
			}
			if _, ok := indices[target]; !ok {
				visit(target)
				low[node] = min(low[node], low[target])
			} else if onStack[target] {
				low[node] = min(low[node], indices[target])
			}
		}
		if low[node] != indices[node] {
			return
		}
		component := []string{}
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			delete(onStack, n)
			component = append(component, n)
			if n == node {
				break
			}
		}
		if len(component) > 1 || edges[node][node] {
			slices.Sort(component)
			out = append(out, component)
		}
	}
	for _, node := range keys(nodes) {
		if _, ok := indices[node]; !ok {
			visit(node)
		}
	}
	return out
}
func routeCall(kind string) bool  { return kind == "branch" || kind == "if" || kind == "callFragment" }
func terminator(kind string) bool { return kind == "endChapter" || kind == "returnToEntry" }
func namedIDs(items []Object) stringSet {
	s := stringSet{}
	for _, v := range items {
		s[text(v["id"])] = true
	}
	return s
}

// RouteReport evaluates the same normalized document used by editing and playback.
// Asset bytes, duration and package validation are added by the owning service.
func (d Document) RouteReport(project string, revision int64) RouteReport {
	out := RouteReport{ProjectID: project, StoryRevision: revision, Errors: []ReportIssue{}, Warnings: []ReportIssue{}, Chapters: []ChapterReport{}}
	chapters := members(d.Value, "chapters")
	ordered := slices.Clone(chapters)
	sort.SliceStable(ordered, func(i, j int) bool { return num(ordered[i]["order"]) < num(ordered[j]["order"]) })
	enabled := []Object{}
	for _, ch := range ordered {
		if ch["disabled"] != true {
			enabled = append(enabled, ch)
		}
	}
	entry := text(d.Value["entryChapterId"])
	reachableChapters := stringSet{entry: true}
	canAdvance, finalStop := true, false
	chars := map[string]Object{}
	for _, c := range members(d.Value, "characters") {
		chars[text(c["id"])] = c
	}
	presentation := object(d.Value["presentation"])
	paragraph := object(presentation["paragraph"])
	system := object(presentation["systemMessage"])
	paragraphStyles := namedIDs(members(paragraph, "customStyles"))
	messageStyles := namedIDs(members(system, "customStyles"))
	unavailable := func(ref Object, known stringSet) bool {
		return ref["source"] == "extension" || (ref["source"] == "project" && !known[text(ref["id"])])
	}
	for _, style := range []struct {
		path, label string
		ref         Object
		known       stringSet
	}{{"/presentation/paragraph/defaultStyleRef", "段落样式", object(paragraph["defaultStyleRef"]), paragraphStyles}, {"/presentation/systemMessage/binding", "系统消息槽位", object(system["binding"]), messageStyles}} {
		if unavailable(style.ref, style.known) {
			out.Warnings = append(out.Warnings, issue("unavailable_style_source", style.label+"来源当前不可用，运行时会回退到内置样式", style.path, "", "", ""))
		}
	}
	for ci, ch := range chapters {
		chapterID := text(ch["id"])
		fragments := members(ch, "fragments")
		byID := map[string]Object{}
		positions := map[string]int{}
		edges, calls := map[string]stringSet{}, map[string]stringSet{}
		endings := map[string]string{}
		terminal, natural := stringSet{}, stringSet{}
		for fi, fragment := range fragments {
			id := text(fragment["id"])
			byID[id] = fragment
			positions[id] = fi
			edges[id] = stringSet{}
			calls[id] = stringSet{}
		}
		if ch["disabled"] == true {
			out.Warnings = append(out.Warnings, issue("disabled_chapter", "章节“"+text(ch["title"])+"”已禁用，试玩时会跳过", fmt.Sprintf("/chapters/%d/disabled", ci), chapterID, "", ""))
		}
		for fi, fragment := range fragments {
			id := text(fragment["id"])
			blocks := members(fragment, "blocks")
			term := -1
			for bi, b := range blocks {
				if terminator(text(b["type"])) {
					term = bi
					break
				}
			}
			visible := blocks
			if term >= 0 {
				visible = blocks[:term+1]
			}
			for bi, b := range visible {
				path := fmt.Sprintf("/chapters/%d/fragments/%d/blocks/%d", ci, fi, bi)
				blockID := text(b["id"])
				kind := text(b["type"])
				if kind == "dialogue" {
					if c := chars[text(b["characterId"])]; c != nil {
						if v := text(b["displayNameId"]); v != "" && !namedIDs(members(c, "displayNames"))[v] {
							out.Warnings = append(out.Warnings, issue("missing_display_name", "对白显示名方案已失效，将回退角色本名", path+"/displayNameId", chapterID, id, blockID))
						}
						if v := text(object(b["portrait"])["skinId"]); v != "" && !namedIDs(members(c, "portraitSkins"))[v] {
							out.Warnings = append(out.Warnings, issue("missing_portrait_skin", "对白立绘皮肤已失效，将回退默认立绘", path+"/portrait/skinId", chapterID, id, blockID))
						}
					}
				} else if kind == "paragraphParams" {
					if ref := object(b["styleRef"]); ref != nil && unavailable(ref, paragraphStyles) {
						out.Warnings = append(out.Warnings, issue("unavailable_paragraph_style", "段落参数引用的样式不可用，将回退内置样式", path+"/styleRef", chapterID, id, blockID))
					}
				}
				targets := stringSet{}
				switch kind {
				case "branch":
					for _, choice := range members(b, "choices") {
						targets[text(choice["targetFragmentId"])] = true
					}
				case "if":
					targets[text(b["thenFragmentId"])] = true
					if v := text(b["elseFragmentId"]); v != "" {
						targets[v] = true
					}
				case "callFragment":
					targets[text(b["targetFragmentId"])] = true
				}
				for target := range targets {
					edges[id][target] = true
					if routeCall(kind) {
						calls[id][target] = true
					}
				}
			}
			if term < 0 {
				natural[id] = true
				continue
			}
			b := blocks[term]
			if term < len(blocks)-1 {
				out.Errors = append(out.Errors, issue("dead_blocks", "Fragment“"+text(fragment["title"])+"”在终止 Block 后仍有内容", fmt.Sprintf("/chapters/%d/fragments/%d/blocks/%d", ci, fi, term+1), chapterID, id, text(blocks[term+1]["id"])))
			}
			if b["type"] == "endChapter" {
				terminal[id] = true
				ending := text(b["endingId"])
				if ending == "" {
					ending = chapterID
				}
				endings[id] = ending
			}
		}
		reachable := stringSet{}
		if reachableChapters[chapterID] {
			queue := []string{text(ch["entryFragmentId"])}
			for len(queue) > 0 {
				id := queue[0]
				queue = queue[1:]
				if reachable[id] {
					continue
				}
				reachable[id] = true
				for _, target := range keys(edges[id]) {
					if !reachable[target] {
						queue = append(queue, target)
					}
				}
			}
		}
		unreachable := []string{}
		for id := range byID {
			if !reachable[id] {
				unreachable = append(unreachable, id)
			}
		}
		slices.Sort(unreachable)
		for _, id := range unreachable {
			v := issue("unreachable_fragment", "Fragment“"+text(byID[id]["title"])+"”无法从章节入口到达", fmt.Sprintf("/chapters/%d/fragments/%d", ci, positions[id]), chapterID, id, "")
			if ch["disabled"] == true {
				out.Warnings = append(out.Warnings, v)
			} else {
				out.Errors = append(out.Errors, v)
			}
		}
		reachableEndings := []string{}
		hasEnd, hasNatural := false, false
		for id := range reachable {
			if terminal[id] {
				reachableEndings = append(reachableEndings, endings[id])
				hasEnd = true
			}
			if natural[id] {
				hasNatural = true
			}
		}
		slices.Sort(reachableEndings)
		cycles := strongComponents(reachable, calls)
		for _, cycle := range cycles {
			inside := stringSet{}
			for _, id := range cycle {
				inside[id] = true
			}
			trapped := true
			for _, id := range cycle {
				blocks := members(byID[id], "blocks")
				if len(blocks) == 0 || !routeCall(text(blocks[len(blocks)-1]["type"])) {
					trapped = false
				}
				for target := range calls[id] {
					if !inside[target] {
						trapped = false
					}
				}
			}
			code, msg := "cycle", "线路包含可以退出的递归调用，请确认是有意设计"
			if trapped {
				code, msg = "trapped_cycle", "Fragment 递归调用没有可达出口"
			}
			v := issue(code, msg, fmt.Sprintf("/chapters/%d/fragments", ci), chapterID, cycle[0], "")
			if trapped {
				out.Errors = append(out.Errors, v)
			} else {
				out.Warnings = append(out.Warnings, v)
			}
		}
		if reachableChapters[chapterID] && ch["disabled"] != true {
			position := -1
			for i, v := range enabled {
				if v["id"] == chapterID {
					position = i
					break
				}
			}
			if position+1 < len(enabled) {
				if hasEnd {
					reachableChapters[text(enabled[position+1]["id"])] = true
				} else if chapterID == entry || canAdvance {
					out.Warnings = append(out.Warnings, issue("chapter_stops_before_next", "章节“"+text(ch["title"])+"”会自然停止，不会进入下一章", fmt.Sprintf("/chapters/%d", ci), chapterID, "", ""))
					canAdvance = false
				}
			} else if hasEnd || hasNatural {
				finalStop = true
			}
		}
		out.Chapters = append(out.Chapters, ChapterReport{chapterID, keys(reachable), unreachable, reachableEndings, cycles})
	}
	entryPosition := 0
	for i, ch := range enabled {
		if ch["id"] == entry {
			entryPosition = i
			break
		}
	}
	for _, ch := range enabled[entryPosition:] {
		id := text(ch["id"])
		if !reachableChapters[id] {
			ci := 0
			for i, v := range chapters {
				if v["id"] == id {
					ci = i
					break
				}
			}
			out.Errors = append(out.Errors, issue("unreachable_chapter", "章节“"+text(ch["title"])+"”无法从入口章到达", fmt.Sprintf("/chapters/%d", ci), id, "", ""))
		}
	}
	if !finalStop {
		out.Errors = append(out.Errors, issue("no_reachable_final_stop", "故事没有可达的最终停止点", "/chapters", "", "", ""))
	}
	out.Ready = len(out.Errors) == 0
	return out
}
