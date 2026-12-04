package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderPortraitUpgradeOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-portraits.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string           `json:"name"`
			Document Object           `json:"document"`
			Heights  map[string]int64 `json:"heights"`
			Preview  PortraitPreview  `json:"preview"`
			Upgraded Object           `json:"upgraded"`
			Error    bool             `json:"error"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 20 {
		t.Fatal("incomplete portrait corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			doc, err := Normalize(sample.Document)
			if err != nil {
				t.Fatal(err)
			}
			preview := doc.PortraitPreview(12, sample.Heights)
			if !reflect.DeepEqual(preview, sample.Preview) {
				a, _ := json.Marshal(preview)
				b, _ := json.Marshal(sample.Preview)
				t.Fatalf("got %s\nwant %s", a, b)
			}
			updated, err := doc.UpgradePortraits(preview)
			if sample.Error {
				if err == nil {
					t.Fatal("invalid target height accepted")
				}
				return
			}
			if err != nil || !reflect.DeepEqual(updated.Value, sample.Upgraded) {
				t.Fatal("portrait body differs from provider", err)
			}
		})
	}
}
