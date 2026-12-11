package assetmeta

import (
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"os"
	"reflect"
	"testing"
)

func TestProviderAssetEditAndPathRules(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-edits.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string
			Row      Existing
			Body     Edit
			Expected []string
			Error    string
		}
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 175 {
		t.Fatal("incomplete asset edit corpus", len(corpus.Cases))
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			name, category, path, err := sample.Body.Values(sample.Row)
			if sample.Error != "" {
				var problem *fault.Error
				if !errors.As(err, &problem) || problem.Code != sample.Error {
					t.Fatalf("want %s got %v", sample.Error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual([]string{name, category, path}, sample.Expected) {
				t.Fatalf("edit differs: %q", []string{name, category, path})
			}
		})
	}
}
