package packaging

import (
	"bytes"
	"encoding/json"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"os"
	"reflect"
	"testing"
)

func TestProviderPackageReferencesAndReadinessOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-packages.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name       string                       `json:"name"`
			Document   document.Object              `json:"document"`
			Files      []File                       `json:"files"`
			References map[string][]document.Object `json:"references"`
			Manifest   Manifest                     `json:"manifest"`
			Route      document.RouteReport         `json:"route_report"`
			Readiness  document.RouteReport         `json:"readiness"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 60 {
		t.Fatal("incomplete package corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			doc, err := document.Normalize(sample.Document)
			if err != nil {
				t.Fatal(err)
			}
			refs := doc.AssetReferences()
			if !reflect.DeepEqual(refs, sample.References) {
				a, _ := json.Marshal(refs)
				b, _ := json.Marshal(sample.References)
				t.Fatalf("reference index got %s\nwant %s", a, b)
			}
			manifest := Build(doc, sample.Files)
			if !reflect.DeepEqual(manifest, sample.Manifest) {
				a, _ := json.Marshal(manifest)
				b, _ := json.Marshal(sample.Manifest)
				t.Fatalf("manifest got %s\nwant %s", a, b)
			}
			ready := Complete(sample.Route, doc, sample.Files, manifest)
			if !reflect.DeepEqual(ready, sample.Readiness) {
				a, _ := json.Marshal(ready)
				b, _ := json.Marshal(sample.Readiness)
				t.Fatalf("readiness got %s\nwant %s", a, b)
			}
		})
	}
}
