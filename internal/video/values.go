// Package video owns Galgame export planning. Rendering receives an immutable
// validated plan; it does not decide routes, authorizations or business state.
package video

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Object = map[string]any
type Issue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path"`
}
type BranchSelection struct {
	Block  string `json:"branchBlockId"`
	Choice string `json:"choiceId"`
}
type Clip struct {
	Fragment string `json:"fragmentId"`
	Start    int64  `json:"startMs"`
	End      int64  `json:"endMs"`
}
type Capture struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}
type Options struct {
	Expected   int64             `json:"expectedStoryRevision"`
	Locale     string            `json:"locale"`
	Preset     string            `json:"preset"`
	Scope      string            `json:"scope"`
	Fragments  []string          `json:"fragmentIds"`
	Clip       *Clip             `json:"clipRange"`
	Selections []BranchSelection `json:"branchSelections"`
	Capture    Capture           `json:"captureFrame"`
}
type Route struct {
	Chapters  []string `json:"chapterIds"`
	Fragments []string `json:"fragmentIds"`
	Durations []int64  `json:"fragmentDurationsMs"`
	Branches  []string `json:"branchBlockIds"`
	Ending    string   `json:"endingLabel"`
	Duration  int64    `json:"estimatedDurationMs"`
	Exact     bool     `json:"exactDuration"`
}
type Choice struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Target string `json:"targetFragmentId"`
}
type Decision struct {
	Block   string   `json:"branchBlockId"`
	Prompt  string   `json:"prompt"`
	Choices []Choice `json:"choices"`
}
type Plan struct {
	Route    Route     `json:"route"`
	Decision *Decision `json:"nextDecision"`
	Blockers []Issue   `json:"blockers"`
	Warnings []Issue   `json:"warnings"`
}

func emptyPlan() Plan {
	return Plan{Route: Route{Chapters: []string{}, Fragments: []string{}, Durations: []int64{}, Branches: []string{}, Ending: "故事结束", Exact: true}, Blockers: []Issue{}, Warnings: []Issue{}}
}
func text(value any) string   { s, _ := value.(string); return s }
func object(value any) Object { v, _ := value.(map[string]any); return v }
func members(value any) []Object {
	out := []Object{}
	for _, v := range array(value) {
		if item := object(v); item != nil {
			out = append(out, item)
		}
	}
	return out
}
func array(value any) []any { v, _ := value.([]any); return v }
func truth(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		n, _, ok := numeric(value)
		return ok && n.Sign() != 0
	}
}
func numeric(value any) (*big.Rat, bool, bool) {
	floating := false
	var raw string
	switch v := value.(type) {
	case json.Number:
		raw = string(v)
		floating = strings.ContainsAny(raw, ".eE")
	case int64:
		raw = strconv.FormatInt(v, 10)
	case int:
		raw = strconv.Itoa(v)
	case float64:
		raw = strconv.FormatFloat(v, 'g', -1, 64)
		floating = true
	default:
		return nil, false, false
	}
	n, ok := new(big.Rat).SetString(raw)
	if floating {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, true, false
		}
		n = new(big.Rat).SetFloat64(f)
		ok = n != nil
	}
	return n, floating, ok
}
func integer(value any) int64 {
	n, _, ok := numeric(value)
	if !ok {
		return 0
	}
	return new(big.Int).Quo(n.Num(), n.Denom()).Int64()
}
func scalarNumber(n *big.Rat, floating bool) any {
	if !floating && n.IsInt() {
		return json.Number(n.Num().String())
	}
	f, _ := n.Float64()
	raw := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(raw, ".eE") {
		raw += ".0"
	}
	return json.Number(raw)
}
func arithmetic(current, value any, operator string) any {
	if operator == "toggle" {
		return !truth(current)
	}
	left, lf, ok := numeric(current)
	right, rf, valid := numeric(value)
	if !ok || !valid {
		return value
	}
	if lf || rf {
		l, _ := left.Float64()
		r, _ := right.Float64()
		var f float64
		switch operator {
		case "add":
			f = l + r
		case "subtract":
			f = l - r
		case "multiply":
			f = l * r
		case "divide":
			if r == 0 {
				return current
			}
			f = l / r
		default:
			return value
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return value
		}
		return scalarNumber(new(big.Rat).SetFloat64(f), true)
	}
	switch operator {
	case "add":
		return scalarNumber(new(big.Rat).Add(left, right), lf || rf)
	case "subtract":
		return scalarNumber(new(big.Rat).Sub(left, right), lf || rf)
	case "multiply":
		return scalarNumber(new(big.Rat).Mul(left, right), lf || rf)
	case "divide":
		if right.Sign() == 0 {
			return current
		}
		return scalarNumber(new(big.Rat).Quo(left, right), true)
	default:
		return value
	}
}
func estimate(block Object, durations map[string]int64) (int64, bool) {
	switch text(block["type"]) {
	case "dialogue", "narration", "storyParagraph", "floatingText":
		if voice := text(block["voiceAssetId"]); voice != "" {
			if n, ok := durations[voice]; ok {
				return n + 400, false
			}
		}
		content := ""
		if value, ok := block["text"].(string); ok {
			content = value
		} else if value, ok := block["content"].(string); ok {
			content = value
		} else {
			content = text(object(block["content"])["text"])
		}
		speed := integer(block["textSpeedCps"])
		if speed == 0 {
			speed = 40
		}
		speed = max(1, speed)
		return max(400, int64(math.RoundToEven(float64(utf8.RuneCountInString(content))/float64(speed)*1000))+400), false
	case "wait":
		if block["mode"] == "player" {
			return 1200, false
		}
		return max(0, integer(block["durationMs"])), true
	case "systemMessage":
		return 1200, false
	}
	if truth(block["waitForCompletion"]) {
		if n, float, ok := numeric(block["durationMs"]); ok && !float {
			return max(0, n.Num().Int64()), true
		}
	}
	return 0, true
}
