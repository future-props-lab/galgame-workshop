package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestCompleteProviderStoryDocumentOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-documents.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string `json:"name"`
			Input    Object `json:"input"`
			Expected Object `json:"expected"`
			Error    bool   `json:"error"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) < 70 {
		t.Fatal("incomplete document oracles")
	}
	for index, sample := range fixture.Cases {
		before, _ := json.Marshal(sample.Input)
		value, err := Normalize(sample.Input)
		if sample.Error {
			if err == nil {
				t.Errorf("case %d %s accepted invalid story", index, sample.Name)
			}
			continue
		}
		if err != nil {
			t.Errorf("case %d %s: %v", index, sample.Name, err)
			continue
		}
		if !reflect.DeepEqual(value.Value, sample.Expected) {
			got, _ := json.Marshal(value.Value)
			want, _ := json.Marshal(sample.Expected)
			t.Errorf("case %d %s\ngot %s\nwant %s", index, sample.Name, got, want)
		}
		after, _ := json.Marshal(sample.Input)
		if !bytes.Equal(before, after) {
			t.Errorf("case %d mutated input", index)
		}
	}
}
func TestDefaultStoryPassesFullSemanticValidation(t *testing.T) {
	document := Default()
	if document.Value["entryChapterId"] != "chapter-1" {
		t.Fatal("default story entry")
	}
	if _, err := Normalize(document.Value); err != nil {
		t.Fatal("stored default cannot reopen", err)
	}
}
