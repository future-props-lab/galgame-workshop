package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderDialogueAndStageEditOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-edits.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name, Model string
			Document    Object          `json:"document"`
			Body        json.RawMessage `json:"body"`
			Expected    Object          `json:"expected"`
			Fingerprint string          `json:"fingerprint"`
			Error       bool            `json:"error"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) != 20 {
		t.Fatal("incomplete edit oracles", len(fixture.Cases))
	}
	for index, sample := range fixture.Cases {
		current, err := Normalize(sample.Document)
		if err != nil {
			t.Fatal(err)
		}
		before, _ := current.JSON()
		command, parseErr := ParseEdits(sample.Model, sample.Body)
		if parseErr != nil {
			if !sample.Error {
				t.Errorf("case %d %s: %v", index, sample.Name, parseErr)
			}
			continue
		}
		if sample.Fingerprint != "" {
			if fingerprint, err := command.Fingerprint(); err != nil || fingerprint != sample.Fingerprint {
				t.Errorf("case %d %s fingerprint: %s %v", index, sample.Name, fingerprint, err)
			}
		}
		result, err := current.Edit(command)
		if sample.Error {
			if err == nil {
				t.Errorf("case %d %s accepted invalid edit", index, sample.Name)
			}
		} else if err != nil {
			t.Errorf("case %d %s: %v", index, sample.Name, err)
		} else if !reflect.DeepEqual(result.Value, sample.Expected) {
			got, _ := result.JSON()
			want, _ := json.Marshal(sample.Expected)
			t.Errorf("case %d %s\ngot %s\nwant %s", index, sample.Name, got, want)
		}
		after, _ := current.JSON()
		if !bytes.Equal(before, after) {
			t.Errorf("case %d changed original", index)
		}
	}
}
