package document

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderSavedProjectPreviewOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-previews.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string          `json:"name"`
			Document json.RawMessage `json:"document"`
			Expected *Preview        `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 55 {
		t.Fatal("incomplete preview corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			preview, err := ProjectPreview(sample.Document, 71)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(preview, sample.Expected) {
				a, _ := json.Marshal(preview)
				b, _ := json.Marshal(sample.Expected)
				t.Fatalf("got %s\nwant %s", a, b)
			}
		})
	}
}
