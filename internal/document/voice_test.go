package document

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

func TestProviderVoiceScoringAndAssignments(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-voice.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name      string
			Document  Object
			Voices    []Voice
			Options   VoiceOptions
			Expected  Object
			Matches   []VoiceMatch
			Unmatched []string
		}
		Ratios []struct {
			A, B     string
			Expected float64
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 64 || len(corpus.Ratios) != 307 {
		t.Fatal("incomplete voice corpus")
	}
	for i, pair := range corpus.Ratios {
		score, err := sequenceRatio(context.Background(), []rune(pair.A), []rune(pair.B))
		if err != nil || math.Abs(score-pair.Expected) > 1e-15 {
			t.Fatalf("ratio %d mismatch: %g want %g (%v)", i, score, pair.Expected, err)
		}
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			doc, err := Normalize(sample.Document)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := doc.JSON()
			candidate, result, err := doc.MatchVoices(context.Background(), sample.Voices, sample.Options)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(candidate.Value, sample.Expected) {
				t.Fatal("matched story differs from source")
			}
			if !reflect.DeepEqual(result.Matches, sample.Matches) || !reflect.DeepEqual(result.Unmatched, sample.Unmatched) {
				t.Fatalf("assignment differs: %+v", result)
			}
			after, _ := doc.JSON()
			if !bytes.Equal(before, after) {
				t.Fatal("matching changed the input document")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sequenceRatio(ctx, []rune("generated"), []rune("generated")); err == nil {
		t.Fatal("canceled matching continued")
	}
}
