package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderRouteReportOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-reports.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string      `json:"name"`
			Document Object      `json:"document"`
			Expected RouteReport `json:"expected"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) < 52 {
		t.Fatal("incomplete diagnostic corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			doc, err := Normalize(sample.Document)
			if err != nil {
				t.Fatal(err)
			}
			report := doc.RouteReport("generated-project", 43)
			if !reflect.DeepEqual(report, sample.Expected) {
				a, _ := json.Marshal(report)
				b, _ := json.Marshal(sample.Expected)
				t.Fatalf("got %s\nwant %s", a, b)
			}
		})
	}
}
