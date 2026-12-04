package document

import "slices"

type timedCue struct {
	position int
	start    float64
}
type characterEvent struct {
	id       string
	explicit bool
}
type audioEvent struct {
	time    float64
	channel string
}
type simultaneous struct {
	scenes, cgs map[float64]bool
	characters  map[float64][]characterEvent
	audio       map[audioEvent]bool
}

func resolvePointTime(block Object, position int, cues []timedCue, duration float64) float64 {
	if present(block["atMs"]) {
		return num(block["atMs"])
	}
	next, found := timedCue{}, false
	for _, cue := range cues {
		if cue.position > position {
			next = cue
			found = true
			break
		}
	}
	switch block["type"] {
	case "showCharacter", "setStageCast", "removeCharacter":
		if found {
			return next.start
		}
		return duration
	}
	if found && len(cues) > 0 && cues[0].position > position {
		return 0
	}
	if found {
		return next.start
	}
	return duration
}
func (events simultaneous) record(block Object, time float64) error {
	explicit := present(block["atMs"])
	switch block["type"] {
	case "scene":
		previous, exists := events.scenes[time]
		if exists && (explicit || previous) {
			return invalid("同一时刻只能切换一次场景")
		}
		events.scenes[time] = previous || explicit
	case "showCg", "hideCg":
		previous, exists := events.cgs[time]
		if exists && (explicit || previous) {
			return invalid("同一时刻只能有一个 CG 事件")
		}
		events.cgs[time] = previous || explicit
	case "showCharacter", "setStageCast", "removeCharacter":
		id := text(block["characterId"])
		if block["type"] == "setStageCast" || !present(block["characterId"]) {
			id = "__all__"
		}
		for _, previous := range events.characters[time] {
			if (id == previous.id || id == "__all__" || previous.id == "__all__") && (explicit || previous.explicit) {
				return invalid("同一角色在同一时刻只能有一个舞台事件")
			}
		}
		events.characters[time] = append(events.characters[time], characterEvent{id, explicit})
	case "audio":
		channel := text(block["channel"])
		if block["action"] == "play" && (channel == "bgm" || channel == "ambient") {
			key := audioEvent{time, channel}
			previous, exists := events.audio[key]
			if exists && (explicit || previous) {
				return invalid("同一时刻同一持续声音通道只能播放一个素材")
			}
			events.audio[key] = previous || explicit
		}
	}
	return nil
}
func validateTimeline(fragment Object, index storyIndex) error {
	timeline := object(fragment["timeline"])
	master := object(timeline["masterAudio"])
	if master != nil {
		asset, exists := index.assets[text(master["assetId"])]
		if !exists {
			return invalid("时间轴主音轨引用了不存在的音频素材")
		}
		if asset["type"] != "audio" || asset["role"] != "timelineMaster" {
			return invalid("时间轴主音轨只能引用 timelineMaster 音频素材")
		}
	}
	blocks := members(fragment, "blocks")
	cues := []timedCue{}
	for position, block := range blocks {
		if slices.Contains(rules.TextBlocks, text(block["type"])) && present(block["startMs"]) {
			cues = append(cues, timedCue{position, num(block["startMs"])})
		}
	}
	events := simultaneous{scenes: map[float64]bool{}, cgs: map[float64]bool{}, characters: map[float64][]characterEvent{}, audio: map[audioEvent]bool{}}
	previousEnd := float64(0)
	for position, block := range blocks {
		point := slices.Contains(rules.PointBlocks, text(block["type"]))
		if timeline == nil {
			if point && present(block["atMs"]) {
				return invalid("普通 Fragment 的演出事件不能包含时间轴锚点")
			}
		} else if point {
			at := resolvePointTime(block, position, cues, num(timeline["durationMs"]))
			if at > num(timeline["durationMs"]) {
				return invalid("演出事件不能超过剧情时间轴总长")
			}
			if err := events.record(block, at); err != nil {
				return err
			}
		}
		if slices.Contains(rules.TextBlocks, text(block["type"])) {
			if timeline == nil {
				if present(block["startMs"]) || present(block["endMs"]) {
					return invalid("普通 Fragment 的对白不能包含时间轴范围")
				}
			} else {
				if !present(block["startMs"]) || !present(block["endMs"]) {
					return invalid("时间轴 Fragment 的对白必须包含开始和结束时间")
				}
				if num(block["startMs"]) < previousEnd {
					return invalid("时间轴对白不能重叠或逆序")
				}
				if num(block["endMs"]) > num(timeline["durationMs"]) {
					return invalid("时间轴对白不能超过剧情时间轴总长")
				}
				previousEnd = num(block["endMs"])
			}
		}
	}
	return nil
}
