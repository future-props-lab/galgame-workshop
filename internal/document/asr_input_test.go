package document

import (
	"encoding/json"
	"testing"
)

func TestASRSettingsInputRetainsModelFieldPresence(t *testing.T) {
	for _, sample := range []struct {
		input   string
		present bool
		model   string
	}{
		{`{"expectedRevision":0,"concurrency":3}`, false, ""},
		{`{"expected_revision":0,"model_id":null}`, true, "null"},
		{`{"expectedRevision":0,"modelId":"generated"}`, true, `"generated"`},
	} {
		raw, err := NormalizeInput("GalgameAsrSettingsPatchIn", json.RawMessage(sample.input))
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		model, present := fields["modelId"]
		if present != sample.present || string(model) != sample.model {
			t.Fatalf("model presence changed: %s", raw)
		}
	}
	if _, err := NormalizeInput("GalgameProjectAssetPatchIn", json.RawMessage(`{"expectedRevision":0}`)); err == nil {
		t.Fatal("empty asset edit passed request validation")
	}
}
