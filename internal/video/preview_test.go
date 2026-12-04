package video

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestVideoPreflightAndConditionEvaluationMatchProvider(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-plans.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name      string
			Document  Object
			Revision  int64
			Options   Options
			Files     []File
			Available map[string]bool
			Durations map[string]int64
			Capacity  Capacity
			Expected  json.RawMessage
		}
		Expressions []struct {
			Source   string
			Values   map[string]any
			Expected bool
			Error    string
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&corpus) != nil || len(corpus.Cases) < 50 || len(corpus.Expressions) < 20 {
		t.Fatal("invalid oracle corpus")
	}
	for _, row := range corpus.Cases {
		t.Run(row.Name, func(t *testing.T) {
			actual, err := BuildPreview(context.Background(), row.Document, row.Revision, row.Options, row.Files, row.Available, row.Durations, row.Capacity)
			if err != nil {
				t.Fatal(err)
			}
			gotRaw, _ := json.Marshal(actual)
			var want, got any
			json.Unmarshal(row.Expected, &want)
			json.Unmarshal(gotRaw, &got)
			if !reflect.DeepEqual(want, got) {
				// Keep failures small enough to locate a semantic difference.
				w, g := want.(map[string]any), got.(map[string]any)
				for key, value := range w {
					if !reflect.DeepEqual(value, g[key]) {
						t.Errorf("%s differs: actual=%v expected=%v", key, g[key], value)
					}
				}
			}
		})
	}
	for _, row := range corpus.Expressions {
		t.Run("condition-"+row.Source, func(t *testing.T) {
			got, err := evaluate(row.Source, row.Values)
			if row.Error != "" {
				if err == nil || err.Error() != row.Error {
					t.Fatal("condition error differs", err, row.Error)
				}
				return
			}
			if err != nil || got != row.Expected {
				t.Fatal("condition result differs", got, row.Expected, err)
			}
		})
	}
}

func TestPlanningCancellationAndInvalidCaptureNeverExecuteRendering(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PlanRoute(ctx, Object{"entryChapterId": "main", "chapters": []any{Object{"id": "main", "entryFragmentId": "fragment", "fragments": []any{Object{"id": "fragment", "blocks": []any{}}}}}}, nil, nil); err != context.Canceled {
		t.Fatal("route ignored cancellation", err)
	}
	options := Options{Expected: 0, Locale: "zh", Preset: "1080p30", Scope: "route", Capture: Capture{Width: 1920, Height: 1080}}
	if err := options.Validate(); err != nil {
		t.Fatal(err)
	}
	options.Capture.X = 2
	if err := options.Validate(); err == nil {
		t.Fatal("capture beyond stage accepted")
	}
	options.Capture = Capture{Width: 640, Height: 360}
	options.Scope = "fragments"
	if err := options.Validate(); err == nil {
		t.Fatal("empty fragment scope accepted")
	}
}
