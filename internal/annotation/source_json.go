package annotation

import (
	"encoding/json"
	"fmt"
)

// Peer declarations require fields even when zero/empty is a valid value.
// Nested unknown fields follow the source provider's ignore policy.
func requiredFields(raw []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("annotation record must be an object")
	}
	for _, name := range names {
		value, ok := fields[name]
		if !ok || string(value) == "null" {
			return fmt.Errorf("missing annotation field %s", name)
		}
	}
	return nil
}
func (s *Speaker) UnmarshalJSON(raw []byte) error {
	if err := requiredFields(raw, "id"); err != nil {
		return err
	}
	type plain Speaker
	return json.Unmarshal(raw, (*plain)(s))
}
func (s *LocalizedText) UnmarshalJSON(raw []byte) error {
	if err := requiredFields(raw, "language", "text"); err != nil {
		return err
	}
	type plain LocalizedText
	return json.Unmarshal(raw, (*plain)(s))
}
func (s *Segment) UnmarshalJSON(raw []byte) error {
	if err := requiredFields(raw, "id", "start_ms", "end_ms", "speaker_ids", "text"); err != nil {
		return err
	}
	type plain Segment
	value := plain{Localized: []LocalizedText{}}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if value.Start < 0 || value.End < 0 || value.Localized == nil {
		return fmt.Errorf("invalid annotation segment")
	}
	*s = Segment(value)
	return nil
}
