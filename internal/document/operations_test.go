package document

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func TestProviderEntityOperationAndFingerprintOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-operations.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name        string          `json:"name"`
			Document    Object          `json:"document"`
			Batch       json.RawMessage `json:"batch"`
			Expected    Object          `json:"expected"`
			Fingerprint string          `json:"fingerprint"`
			Error       bool            `json:"error"`
			Code        string          `json:"error_code"`
			Status      int             `json:"http_status"`
		} `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) != 23 {
		t.Fatal("incomplete operation oracles", len(fixture.Cases))
	}
	for index, sample := range fixture.Cases {
		current, err := Normalize(sample.Document)
		if err != nil {
			t.Fatal("invalid fixture document", err)
		}
		before, _ := current.JSON()
		batch, err := ParseBatch(sample.Batch)
		if err != nil {
			t.Errorf("case %d parse %s: %v", index, sample.Name, err)
			continue
		}
		if fingerprint, err := batch.Fingerprint(); err != nil || fingerprint != sample.Fingerprint {
			t.Errorf("case %d fingerprint %s: %s %v", index, sample.Name, fingerprint, err)
		}
		changed, err := current.Apply(batch)
		if sample.Error {
			if err == nil {
				t.Errorf("case %d %s accepted invalid operation", index, sample.Name)
			} else if sample.Code != "" {
				var problem *fault.Error
				if !errors.As(err, &problem) || problem.Code != sample.Code || problem.Status != sample.Status {
					t.Errorf("case %d %s error contract: %v", index, sample.Name, err)
				}
			}
		} else if err != nil {
			t.Errorf("case %d %s: %v", index, sample.Name, err)
		} else if !reflect.DeepEqual(changed.Value, sample.Expected) {
			got, _ := changed.JSON()
			want, _ := json.Marshal(sample.Expected)
			t.Errorf("case %d %s\ngot %s\nwant %s", index, sample.Name, got, want)
		}
		after, _ := current.JSON()
		if !bytes.Equal(before, after) {
			t.Errorf("case %d mutated original", index)
		}
	}
}
