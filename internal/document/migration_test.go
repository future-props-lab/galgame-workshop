package document

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestStoredFormatInventoryMatchesProvider(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-story-migrations.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string
			Input    json.RawMessage
			State    string
			Document json.RawMessage
		}
	}
	if json.Unmarshal(raw, &corpus) != nil || len(corpus.Cases) < 80 {
		t.Fatal("invalid stored-format corpus")
	}
	for _, row := range corpus.Cases {
		t.Run(row.Name, func(t *testing.T) {
			state, doc := InspectMigration(row.Input)
			if state != row.State {
				t.Fatal("classification differs", state, row.State)
			}
			if state == "invalid" {
				return
			}
			gotRaw, _ := doc.JSON()
			var got, want any
			json.Unmarshal(gotRaw, &got)
			json.Unmarshal(row.Document, &want)
			if !reflect.DeepEqual(got, want) {
				t.Fatal("normalized stored document differs")
			}
		})
	}
}
