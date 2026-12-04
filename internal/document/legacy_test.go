package document

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestProviderLegacyStoryMigrationOraclesAreDetachedAndDeterministic(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-legacy.json")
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
	if len(fixture.Cases) != 59 {
		t.Fatal("incomplete migration oracle", len(fixture.Cases))
	}
	for index, sample := range fixture.Cases {
		before, err := json.Marshal(sample.Input)
		if err != nil {
			t.Fatal(err)
		}
		value, err := migrateLegacy(sample.Input)
		if sample.Error {
			if err == nil {
				t.Fatalf("case %d %s accepted invalid legacy structure", index, sample.Name)
			}
			continue
		}
		if err != nil {
			t.Fatalf("case %d %s: %v", index, sample.Name, err)
		}
		// Decode generated numeric defaults in the same JSON number domain.
		normalized, err := detached(value)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(normalized, sample.Expected) {
			got, _ := json.Marshal(normalized)
			want, _ := json.Marshal(sample.Expected)
			t.Fatalf("case %d %s\ngot %s\nwant %s", index, sample.Name, got, want)
		}
		after, _ := json.Marshal(sample.Input)
		if !bytes.Equal(before, after) {
			t.Fatalf("case %d changed caller's input", index)
		}
		again, err := migrateLegacy(sample.Input)
		if err != nil {
			t.Fatal(err)
		}
		repeated, _ := json.Marshal(again)
		original, _ := json.Marshal(value)
		if !bytes.Equal(repeated, original) {
			t.Fatal("migration generated unstable IDs")
		}
	}
}
