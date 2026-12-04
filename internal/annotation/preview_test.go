package annotation

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestPreviewMatchesProvider(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-previews.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name          string
			Input         json.RawMessage
			Source        Source
			StoryRevision int64
			SHA           string
			MasterMatches bool
			Invalid       bool
			Normalized    json.RawMessage
			Expected      json.RawMessage
		}
	}
	if json.Unmarshal(raw, &corpus) != nil || len(corpus.Cases) < 60 {
		t.Fatal("invalid provider corpus")
	}
	ready, invalid := 0, 0
	for _, row := range corpus.Cases {
		t.Run(row.Name, func(t *testing.T) {
			body, err := Parse(row.Input)
			if row.Invalid {
				invalid++
				if err == nil {
					t.Fatal("provider rejected input was accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			normalized, _ := json.Marshal(body)
			var gotInput, wantInput any
			json.Unmarshal(normalized, &gotInput)
			json.Unmarshal(row.Normalized, &wantInput)
			if !reflect.DeepEqual(gotInput, wantInput) {
				t.Fatalf("normalized annotation input differs: %s", firstDifference(gotInput, wantInput, ""))
			}
			preview := BuildPreview(row.StoryRevision, body, row.Source, row.SHA, row.MasterMatches)
			if preview.Ready {
				ready++
			}
			encoded, _ := json.Marshal(preview)
			var got, want any
			json.Unmarshal(encoded, &got)
			json.Unmarshal(row.Expected, &want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("preview differs\ngot %s\nwant %s", encoded, row.Expected)
			}
		})
	}
	if ready == 0 || invalid < 8 {
		t.Fatal("missing success or mapping validation cases", ready, invalid)
	}
}
func firstDifference(got, want any, path string) string {
	if reflect.DeepEqual(got, want) {
		return ""
	}
	if g, ok := got.(map[string]any); ok {
		if w, ok := want.(map[string]any); ok {
			for key, v := range w {
				if !reflect.DeepEqual(g[key], v) {
					return firstDifference(g[key], v, path+"/"+key)
				}
			}
			for key, v := range g {
				if !reflect.DeepEqual(w[key], v) {
					return firstDifference(v, w[key], path+"/"+key)
				}
			}
		}
	}
	if g, ok := got.([]any); ok {
		if w, ok := want.([]any); ok && len(g) == len(w) {
			for i, v := range w {
				if !reflect.DeepEqual(g[i], v) {
					return firstDifference(g[i], v, fmt.Sprintf("%s/%d", path, i))
				}
			}
		}
	}
	return fmt.Sprintf("%s got=%v want=%v", path, got, want)
}
