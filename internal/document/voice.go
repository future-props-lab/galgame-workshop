package document

import (
	"context"
	"sort"
	"strconv"
	"unicode"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"golang.org/x/text/unicode/norm"
)

type Voice struct{ ID, Name, Transcript string }
type VoiceOptions struct {
	Expected int64     `json:"expectedStoryRevision"`
	AssetIDs *[]string `json:"assetIds"`
	BlockIDs *[]string `json:"blockIds"`
	Minimum  float64   `json:"minimumSimilarity"`
}
type VoiceMatch struct {
	AssetID    string  `json:"assetId"`
	BlockID    string  `json:"blockId"`
	Similarity float64 `json:"similarity"`
}
type VoiceMatches struct {
	Revision  int64        `json:"storyRevision"`
	Matches   []VoiceMatch `json:"matches"`
	Unmatched []string     `json:"unmatchedAssetIds"`
}

func normalizedSpeech(value string) []rune {
	value = textutil.Fold(norm.NFKC.String(value))
	result := []rune{}
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			result = append(result, r)
		}
	}
	return result
}

// sequenceRatio follows the published longest-contiguous-match scoring,
// including Python SequenceMatcher's default popular-element heuristic.
// No edit-distance substitution is used: it would change match assignments.
func sequenceRatio(ctx context.Context, a, b []rune) (float64, error) {
	if len(a)+len(b) == 0 {
		return 1, nil
	}
	positions := map[rune][]int{}
	for j, r := range b {
		positions[r] = append(positions[r], j)
	}
	if len(b) >= 200 {
		for r, indices := range positions {
			if len(indices) > len(b)/100+1 {
				delete(positions, r)
			}
		}
	}
	type region struct{ alo, ahi, blo, bhi int }
	pending := []region{{0, len(a), 0, len(b)}}
	matched := 0
	for len(pending) > 0 {
		area := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		besti, bestj, size := area.alo, area.blo, 0
		previous := map[int]int{}
		for i := area.alo; i < area.ahi; i++ {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			current := map[int]int{}
			for _, j := range positions[a[i]] {
				if j < area.blo {
					continue
				}
				if j >= area.bhi {
					break
				}
				length := previous[j-1] + 1
				current[j] = length
				if length > size {
					besti, bestj, size = i-length+1, j-length+1, length
				}
			}
			previous = current
		}
		for besti > area.alo && bestj > area.blo && a[besti-1] == b[bestj-1] {
			besti--
			bestj--
			size++
		}
		for besti+size < area.ahi && bestj+size < area.bhi && a[besti+size] == b[bestj+size] {
			size++
		}
		if size == 0 {
			continue
		}
		matched += size
		if area.alo < besti && area.blo < bestj {
			pending = append(pending, region{area.alo, besti, area.blo, bestj})
		}
		if besti+size < area.ahi && bestj+size < area.bhi {
			pending = append(pending, region{besti + size, area.ahi, bestj + size, area.bhi})
		}
	}
	return 2 * float64(matched) / float64(len(a)+len(b)), nil
}

func (d Document) MatchVoices(ctx context.Context, voices []Voice, options VoiceOptions) (Document, VoiceMatches, error) {
	result := VoiceMatches{Matches: []VoiceMatch{}, Unmatched: []string{}}
	payload, err := detached(d.Value)
	if err != nil {
		return Document{}, result, err
	}
	type dialogue struct {
		block      Object
		normalized []rune
	}
	dialogues := []dialogue{}
	requested := map[string]bool{}
	if options.BlockIDs != nil {
		for _, id := range *options.BlockIDs {
			requested[id] = true
		}
	}
	for _, c := range members(payload, "chapters") {
		for _, f := range members(c, "fragments") {
			for _, b := range members(f, "blocks") {
				if b["type"] == "dialogue" && textutil.Trim(text(b["text"])) != "" && (options.BlockIDs == nil || requested[text(b["id"])]) {
					dialogues = append(dialogues, dialogue{b, normalizedSpeech(text(b["text"]))})
				}
			}
		}
	}
	byFile := map[string]Object{}
	for _, a := range members(payload, "assets") {
		if a["type"] == "audio" {
			byFile[text(a["fileId"])] = a
		}
	}
	type candidate struct {
		score    float64
		name, id string
		block    Object
		voice    Voice
	}
	candidates := []candidate{}
	for _, voice := range voices {
		transcript := normalizedSpeech(voice.Transcript)
		if len(transcript) == 0 {
			continue
		}
		for _, b := range dialogues {
			score, err := sequenceRatio(ctx, transcript, b.normalized)
			if err != nil {
				return Document{}, result, err
			}
			if score >= options.Minimum {
				candidates = append(candidates, candidate{score, textutil.Fold(voice.Name), text(b.block["id"]), b.block, voice})
			}
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.name != b.name {
			return a.name < b.name
		}
		return a.id < b.id
	})
	usedAssets, usedBlocks := map[string]bool{}, map[string]bool{}
	for _, c := range candidates {
		if usedAssets[c.voice.ID] || usedBlocks[c.id] {
			continue
		}
		asset := byFile[c.voice.ID]
		if asset == nil {
			asset = Object{"id": "voice-" + c.voice.ID, "type": "audio", "role": "voiceLine", "label": c.voice.Name, "fileId": c.voice.ID, "status": "ready"}
			payload["assets"] = append(payload["assets"].([]any), asset)
			byFile[c.voice.ID] = asset
		} else if asset["role"] != "voiceLine" {
			continue
		}
		c.block["voiceAssetId"] = asset["id"]
		usedAssets[c.voice.ID], usedBlocks[c.id] = true, true
		rounded, _ := strconv.ParseFloat(strconv.FormatFloat(c.score, 'f', 6, 64), 64)
		result.Matches = append(result.Matches, VoiceMatch{c.voice.ID, c.id, rounded})
	}
	for _, voice := range voices {
		if !usedAssets[voice.ID] {
			result.Unmatched = append(result.Unmatched, voice.ID)
		}
	}
	normalized, err := Normalize(payload)
	return normalized, result, err
}
