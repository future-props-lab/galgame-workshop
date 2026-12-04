package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderLegacyFileImportOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-imports.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string `json:"name"`
			Bytes    []int  `json:"bytes"`
			Expected Object `json:"expected"`
			Error    bool   `json:"error"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 89 {
		t.Fatal("incomplete import corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			raw := make([]byte, len(sample.Bytes))
			for i, v := range sample.Bytes {
				raw[i] = byte(v)
			}
			doc, err := LegacyImport(raw)
			if sample.Error {
				if err == nil {
					t.Fatal("invalid import accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(doc.Value, sample.Expected) {
				t.Fatal("legacy import differs from provider")
			}
		})
	}
	if _, err := LegacyImport(make([]byte, MaxLegacyImportBytes+1)); err == nil {
		t.Fatal("oversized legacy file accepted")
	}
}
