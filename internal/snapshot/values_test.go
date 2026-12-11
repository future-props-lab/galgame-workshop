package snapshot

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
)

func TestPortableValuesMatchFrozenProvider(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-values.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string
			Payload  json.RawMessage
			Declared []string
			Expected json.RawMessage
			Invalid  bool
		}
	}
	if json.Unmarshal(raw, &corpus) != nil || len(corpus.Cases) != 78 {
		t.Fatal("invalid corpus")
	}
	for _, row := range corpus.Cases {
		t.Run(row.Name, func(t *testing.T) {
			manifest := projectarchive.Manifest{Assets: []projectarchive.Asset{}}
			for _, id := range row.Declared {
				manifest.Assets = append(manifest.Assets, projectarchive.Asset{ID: id, Bytes: 12})
			}
			actual, err := Validate(row.Payload, manifest)
			if row.Invalid {
				if err == nil {
					t.Fatal("source-invalid snapshot accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			actualRaw, _ := json.Marshal(actual)
			var want, got any
			decode(row.Expected, &want)
			decode(actualRaw, &got)
			// Python admits True as a concurrency of one; SQLite persists it as
			// the integer 1. Go keeps that durable representation explicitly.
			if expected := want.(map[string]any); expected["concurrency"] == true {
				expected["concurrency"] = json.Number("1")
			}
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("snapshot values differ\nactual %s\nexpected %s", actualRaw, row.Expected)
			}
		})
	}
}

func TestImportRemapsDetachedStoryAndRejectsIncompleteFiles(t *testing.T) {
	raw, _ := os.ReadFile("testdata/python-values.json")
	var corpus struct {
		Cases []struct{ Payload json.RawMessage }
	}
	json.Unmarshal(raw, &corpus)
	var payload map[string]any
	decode(corpus.Cases[0].Payload, &payload)
	story := payload["story"].(map[string]any)
	story["assets"] = []any{map[string]any{"id": "sound", "type": "audio", "role": "voiceLine", "label": "Generated", "fileId": "generated", "status": "ready"}}
	input, _ := json.Marshal(payload)
	values, err := Validate(input, projectarchive.Manifest{Assets: []projectarchive.Asset{{ID: "generated", Bytes: 12}}})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(values.Document)
	if _, err := values.WithFiles(nil); err == nil {
		t.Fatal("missing original accepted")
	}
	doc, err := values.WithFiles(map[string]string{"generated": "new-original"})
	if err != nil {
		t.Fatal(err)
	}
	result, _ := doc.JSON()
	after, _ := json.Marshal(values.Document)
	if !bytes.Equal(before, after) || !bytes.Contains(result, []byte(`"fileId":"new-original"`)) {
		t.Fatal("remap mutated input or failed")
	}
	payload["assets"].([]any)[0].(map[string]any)["byte_size"] = json.Number("13")
	input, _ = json.Marshal(payload)
	if _, err := Validate(input, projectarchive.Manifest{Assets: []projectarchive.Asset{{ID: "generated", Bytes: 12}}}); err == nil {
		t.Fatal("asset length disagreed with envelope")
	}
}
