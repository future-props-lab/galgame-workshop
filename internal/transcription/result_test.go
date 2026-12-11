package transcription

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"testing"
)

func TestASRResultDistinguishesReceivedOutputFromCancellationAndUnknownAttempt(t *testing.T) {
	if _, known, err := Result(protocol.Task{Status: "running"}); known || err != nil {
		t.Fatal("running task became a terminal outcome", err)
	}
	partial := protocol.Task{Status: "interrupted", Outcome: &protocol.TaskOutcome{Status: "interrupted", Result: json.RawMessage(`{"text":"retained partial"}`), Error: &protocol.TaskError{Code: "remote_unconfirmed", Message: "Check original"}}}
	if _, known, err := Result(partial); known || err == nil {
		t.Fatal("uncertain attempt became a failed retryable job")
	}
	received := protocol.Task{Status: "cancelled", Outcome: &protocol.TaskOutcome{Status: "completed", Result: json.RawMessage(`{"text":"Received before cancellation","segments":[]}`)}}
	result, known, err := Result(received)
	if err != nil || !known || result.Status != "failed" || result.Text == nil || *result.Text != "Received before cancellation" || result.Error == nil {
		t.Fatal("cancelled task discarded known received output", err)
	}
	failed := protocol.Task{Status: "failed", Outcome: &protocol.TaskOutcome{Status: "failed", Error: &protocol.TaskError{Code: "provider_rejected", Message: "Known rejection"}}}
	if result, known, err := Result(failed); err != nil || !known || result.Status != "failed" || result.Error == nil || *result.Error != "Known rejection" {
		t.Fatal("known rejection remained ambiguous", err)
	}
	malformed := protocol.Task{Status: "completed", Outcome: &protocol.TaskOutcome{Status: "completed", Result: json.RawMessage(`{"missing":"text"}`)}}
	if _, known, err := Result(malformed); known || err == nil {
		t.Fatal("unreadable known result was silently replaced")
	}
}
