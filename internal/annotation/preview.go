// Package annotation owns Galgame's interpretation and acceptance of an
// independently authorized audio annotation snapshot. It never reads a peer DB.
package annotation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/document"
)

type LocalizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}
type Segment struct {
	ID        string          `json:"id"`
	Start     int64           `json:"start_ms"`
	End       int64           `json:"end_ms"`
	Speakers  []string        `json:"speaker_ids"`
	Text      string          `json:"text"`
	Language  *string         `json:"language"`
	Localized []LocalizedText `json:"localized_texts"`
}
type Speaker struct {
	ID string `json:"id"`
}
type Source struct {
	ID       string    `json:"id"`
	Asset    string    `json:"asset_id"`
	Duration int64     `json:"duration_ms"`
	Revision int64     `json:"revision"`
	Speakers []Speaker `json:"speakers"`
	Segments []Segment `json:"segments"`
}
type Requirements struct {
	Segments       int     `json:"segmentCount"`
	Speakers       int     `json:"speakerCount"`
	MultiSpeakers  int     `json:"multiSpeakerCount"`
	Curtains       int     `json:"curtainIntervalCount"`
	Transitions    int     `json:"stageTransitionCount"`
	Duration       int64   `json:"timelineDurationMs"`
	LastDialogue   int64   `json:"lastDialogueEndMs"`
	SHA            string  `json:"sourceChecksumSha256"`
	MaxDifference  int64   `json:"maxDurationDifferenceMs"`
	MinCorrelation float64 `json:"minContentCorrelation"`
}
type Input struct {
	Request        string              `json:"requestId"`
	Prefix         string              `json:"assetPrefix"`
	Source         string              `json:"sourceProjectId"`
	Master         string              `json:"masterAssetId"`
	ExpectedSource int64               `json:"expectedSourceRevision"`
	ExpectedStory  int64               `json:"expectedStoryRevision"`
	Language       string              `json:"language"`
	Speakers       map[string]string   `json:"speakerMap"`
	Overrides      map[string][]string `json:"segmentSpeakerOverrides"`
	Requirements   Requirements        `json:"requirements"`
	Document       document.Object     `json:"document"`
}
type Issue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path"`
}
type Binding struct {
	Segment        string   `json:"segmentId"`
	Block          string   `json:"blockId"`
	Asset          string   `json:"storyAssetId"`
	Start          int64    `json:"startMs"`
	End            int64    `json:"endMs"`
	Text           string   `json:"text"`
	SourceSpeakers []string `json:"sourceSpeakerIds"`
	StorySpeakers  []string `json:"storySpeakerIds"`
}
type Preview struct {
	Ready          bool      `json:"ready"`
	Source         string    `json:"sourceProjectId"`
	SourceRevision int64     `json:"sourceRevision"`
	StoryRevision  int64     `json:"storyRevision"`
	SourceAsset    string    `json:"sourceAssetId"`
	Master         string    `json:"masterAssetId"`
	SHA            string    `json:"sourceChecksumSha256"`
	Duration       int64     `json:"timelineDurationMs"`
	SegmentCount   int       `json:"segmentCount"`
	SpeakerCount   int       `json:"speakerCount"`
	MultiSpeakers  int       `json:"multiSpeakerCount"`
	Curtains       int       `json:"curtainIntervalCount"`
	Transitions    int       `json:"stageTransitionCount"`
	Issues         []Issue   `json:"issues"`
	Segments       []Binding `json:"segments"`
}

func Parse(raw json.RawMessage) (Input, error) {
	normalized, err := document.NormalizeInput("GalgameAnnotationImportIn", raw)
	if err != nil {
		return Input{}, err
	}
	var value Input
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	decoder.UseNumber()
	err = decoder.Decode(&value)
	return value, err
}
func effectiveText(segment Segment) string {
	for _, localized := range segment.Localized {
		if localized.Language == "zh" {
			if value := textutil.Trim(localized.Text); value != "" {
				return value
			}
		}
	}
	if segment.Language == nil || *segment.Language == "zh" {
		return textutil.Trim(segment.Text)
	}
	return ""
}
func obj(v any) document.Object { m, _ := v.(map[string]any); return m }
func str(v any) string          { s, _ := v.(string); return s }
func rows(v any) []document.Object {
	out := []document.Object{}
	a, _ := v.([]any)
	for _, value := range a {
		if m := obj(value); m != nil {
			out = append(out, m)
		}
	}
	return out
}
func number(v any) int64 {
	switch n := v.(type) {
	case json.Number:
		value, _ := n.Int64()
		return value
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}
func stringsOf(v any) []string {
	out := []string{}
	a, _ := v.([]any)
	for _, value := range a {
		out = append(out, str(value))
	}
	return out
}

// BuildPreview is pure: both the story revision and peer source have already
// been read within their respective owner's authorized boundary.
func BuildPreview(storyRevision int64, body Input, source Source, sha string, masterMatches bool) Preview {
	out := Preview{Source: source.ID, SourceRevision: source.Revision, StoryRevision: storyRevision, SourceAsset: source.Asset, Master: body.Master, SHA: sha, Duration: source.Duration, SegmentCount: len(source.Segments), SpeakerCount: len(source.Speakers), Issues: []Issue{}, Segments: []Binding{}}
	issue := func(code, message, path string) { out.Issues = append(out.Issues, Issue{code, message, path}) }
	if source.Revision != body.ExpectedSource {
		issue("source_revision_conflict", fmt.Sprintf("标注文档 revision 已从 %d 变为 %d", body.ExpectedSource, source.Revision), "/expectedSourceRevision")
	}
	if storyRevision != body.ExpectedStory {
		issue("story_revision_conflict", fmt.Sprintf("Story revision 已从 %d 变为 %d", body.ExpectedStory, storyRevision), "/expectedStoryRevision")
	}
	r := body.Requirements
	if len(source.Segments) != r.Segments {
		issue("segment_count_mismatch", "标注片段数量不符合导入要求", "/requirements/segmentCount")
	}
	if len(source.Speakers) != r.Speakers {
		issue("speaker_count_mismatch", "标注说话人数量不符合导入要求", "/requirements/speakerCount")
	}
	if source.Duration != r.Duration {
		issue("timeline_duration_mismatch", "源音频时长不符合导入要求", "/requirements/timelineDurationMs")
	}
	if sha != r.SHA {
		issue("source_checksum_mismatch", "源音频校验和不符合导入要求", "/requirements/sourceChecksumSha256")
	}
	if len(source.Segments) > 0 && source.Segments[len(source.Segments)-1].End != r.LastDialogue {
		issue("last_dialogue_mismatch", "末句结束时间不符合导入要求", "/requirements/lastDialogueEndMs")
	}
	speakerSet := map[string]bool{}
	for _, speaker := range source.Speakers {
		speakerSet[speaker.ID] = true
	}
	mapped := len(body.Speakers) == len(speakerSet)
	for key := range body.Speakers {
		if !speakerSet[key] {
			mapped = false
		}
	}
	if !mapped {
		issue("speaker_map_mismatch", "说话人映射必须完整且不能包含未知说话人", "/speakerMap")
	}
	segmentMap := map[string]Segment{}
	for _, segment := range source.Segments {
		segmentMap[segment.ID] = segment
	}
	// JSON object insertion order is not significant. Deterministic key order
	// avoids changing diagnostics between identical retries.
	keys := make([]string, 0, len(body.Overrides))
	for key := range body.Overrides {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		segment, exists := segmentMap[key]
		if !exists {
			issue("unknown_speaker_override_segment", "片段说话人覆盖引用了不存在的 segmentId", "/segmentSpeakerOverrides")
			continue
		}
		if len(segment.Speakers) > 0 {
			issue("annotated_speaker_override", "已有标注说话人的片段不能被导入配置覆盖", "/segmentSpeakerOverrides/"+key)
			continue
		}
		for _, speaker := range body.Overrides[key] {
			if _, ok := body.Speakers[speaker]; !ok {
				issue("unknown_speaker_override", "片段说话人覆盖引用了未知说话人", "/segmentSpeakerOverrides/"+key)
				break
			}
		}
	}
	var previous int64
	for index, segment := range source.Segments {
		path := fmt.Sprintf("/segments/%d", index)
		if effectiveText(segment) == "" {
			issue("missing_chinese_text", "片段缺少中文对白", path)
		}
		if segment.Start < previous {
			issue("overlapping_segments", "标注片段存在重叠", path)
		}
		previous = segment.End
		if _, exists := body.Overrides[segment.ID]; len(segment.Speakers) == 0 && !exists {
			issue("missing_segment_speaker", "片段没有标注说话人，必须提供显式覆盖", path)
		}
	}
	fragments := []document.Object{}
	for _, chapter := range rows(body.Document["chapters"]) {
		fragments = append(fragments, rows(chapter["fragments"])...)
	}
	var fragment document.Object
	if len(fragments) != 1 {
		issue("fragment_count_mismatch", "导入 Story 必须只有一个 Fragment", "/document/chapters")
	} else {
		fragment = fragments[0]
		timeline := obj(fragment["timeline"])
		if timeline == nil || number(timeline["durationMs"]) != source.Duration {
			issue("story_timeline_mismatch", "Story 时间轴必须与完整源音频等长", "/document/chapters/0/fragments/0/timeline")
		}
	}
	voice, masters := []document.Object{}, []document.Object{}
	for _, asset := range rows(body.Document["assets"]) {
		if asset["type"] != "audio" {
			continue
		}
		switch asset["role"] {
		case "voiceLine":
			voice = append(voice, asset)
		case "timelineMaster":
			masters = append(masters, asset)
		}
	}
	if len(masters) != 1 || str(masters[0]["fileId"]) != body.Master {
		issue("master_audio_mismatch", "时间轴主音轨必须引用请求指定的完整广播剧音频", "/document/assets")
	} else if fragment != nil {
		timeline := obj(fragment["timeline"])
		master := obj(timeline["masterAudio"])
		if timeline == nil || master == nil || str(master["assetId"]) != str(masters[0]["id"]) {
			issue("master_audio_timeline_mismatch", "Fragment 未引用完整主音轨", "/document/chapters/0/fragments/0/timeline/masterAudio")
		}
	}
	if !masterMatches {
		issue("master_audio_metadata_mismatch", "完整源音频必须具有当前 Galgame 项目可用的准确素材元数据", "/document/assets")
	}
	voiceIDs, segmentIDs := []string{}, []string{}
	for _, asset := range voice {
		voiceIDs = append(voiceIDs, str(asset["fileId"]))
	}
	for _, segment := range source.Segments {
		segmentIDs = append(segmentIDs, segment.ID)
	}
	if len(voice) != len(source.Segments) || !sameIDSets(voiceIDs, segmentIDs) {
		issue("voice_placeholder_mismatch", "每个标注 segmentId 必须对应一个唯一 voiceLine 素材占位", "/document/assets")
	}
	dialogues := []document.Object{}
	byVoice := map[string][]document.Object{}
	blocks := rows(fragment["blocks"])
	for _, block := range blocks {
		if block["type"] == "dialogue" {
			dialogues = append(dialogues, block)
			if id := str(block["voiceAssetId"]); id != "" {
				byVoice[id] = append(byVoice[id], block)
			}
		}
	}
	for index, asset := range voice {
		segment, exists := segmentMap[str(asset["fileId"])]
		linked := byVoice[str(asset["id"])]
		if !exists || len(linked) != 1 {
			issue("dialogue_binding_mismatch", "voiceLine 必须恰好绑定一条对应对白", fmt.Sprintf("/document/assets/%d", index))
			continue
		}
		dialogue := linked[0]
		speakers := append([]string{}, segment.Speakers...)
		if len(speakers) == 0 {
			speakers = append([]string{}, body.Overrides[segment.ID]...)
		}
		storySpeakers := []string{}
		for _, speaker := range speakers {
			if target, ok := body.Speakers[speaker]; ok {
				storySpeakers = append(storySpeakers, target)
			}
		}
		if len(speakers) > 1 {
			out.MultiSpeakers++
		}
		path := "/document/blocks/" + str(dialogue["id"])
		if dialogue["startMs"] == nil || dialogue["endMs"] == nil || number(dialogue["startMs"]) != segment.Start || number(dialogue["endMs"]) != segment.End {
			issue("dialogue_time_mismatch", "对白时间与标注片段不一致", path)
		}
		if textutil.Trim(str(dialogue["text"])) != effectiveText(segment) {
			issue("dialogue_text_mismatch", "对白中文与标注文档不一致", path)
		}
		effective := stringsOf(dialogue["speakerIds"])
		if len(effective) == 0 {
			effective = []string{str(dialogue["characterId"])}
		}
		if !reflect.DeepEqual(effective, storySpeakers) {
			issue("dialogue_speaker_mismatch", "对白说话人与标注映射不一致", path)
		}
		out.Segments = append(out.Segments, Binding{segment.ID, str(dialogue["id"]), str(asset["id"]), segment.Start, segment.End, effectiveText(segment), speakers, storySpeakers})
	}
	if len(dialogues) != r.Segments || len(out.Segments) != len(source.Segments) {
		issue("dialogue_count_mismatch", "Story 对白数量或绑定数量不符合要求", "/document/chapters")
	}
	if out.MultiSpeakers != r.MultiSpeakers {
		issue("multi_speaker_count_mismatch", "多人对白数量不符合要求", "/requirements/multiSpeakerCount")
	}
	if len(source.Segments) > 0 {
		if source.Segments[0].Start >= 500 {
			out.Curtains++
		}
		for index := 1; index < len(source.Segments); index++ {
			if source.Segments[index].Start-source.Segments[index-1].End >= 500 {
				out.Curtains++
			}
		}
		if source.Duration-source.Segments[len(source.Segments)-1].End >= 500 {
			out.Curtains++
		}
	}
	if out.Curtains != r.Curtains {
		issue("curtain_interval_mismatch", "不少于 500ms 的幕布区间数量不符合要求", "/requirements/curtainIntervalCount")
	}
	curtainEvents := 0
	transitions := map[int64]bool{}
	for _, block := range blocks {
		if block["type"] == "curtain" {
			curtainEvents++
		}
		if block["type"] == "removeCharacter" && block["all"] == true && number(block["atMs"]) != 0 {
			transitions[number(block["atMs"])] = true
		}
	}
	expectedCurtains := out.Curtains*2 - 1
	if expectedCurtains < 0 {
		expectedCurtains = 0
	}
	if curtainEvents != expectedCurtains {
		issue("curtain_event_mismatch", "Story 幕布事件没有完整覆盖选定空档", "/document/chapters")
	}
	out.Transitions = len(transitions)
	if out.Transitions != r.Transitions {
		issue("stage_transition_mismatch", "舞台站位切换次数不符合要求", "/requirements/stageTransitionCount")
	}
	sort.SliceStable(out.Segments, func(i, j int) bool { return out.Segments[i].Start < out.Segments[j].Start })
	out.Ready = len(out.Issues) == 0
	return out
}
func sameIDSets(a, b []string) bool {
	x, y := map[string]bool{}, map[string]bool{}
	for _, v := range a {
		x[v] = true
	}
	for _, v := range b {
		y[v] = true
	}
	return reflect.DeepEqual(x, y)
}
