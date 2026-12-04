package assetmeta

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderAssetImportNamingOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Category  string       `json:"category"`
			Filenames []string     `json:"filenames"`
			Existing  []string     `json:"existing"`
			Expected  []ImportPlan `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 180 {
		t.Fatal("incomplete naming corpus")
	}
	for i, sample := range corpus.Cases {
		got, err := Plan(sample.Filenames, sample.Category, sample.Existing)
		if err != nil || !reflect.DeepEqual(got, sample.Expected) {
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(sample.Expected)
			t.Errorf("case %d got %s\nwant %s\nerror %v", i, a, b, err)
		}
	}
}
