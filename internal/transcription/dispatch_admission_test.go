package transcription

import (
	"context"
	"testing"
)

func TestIgnoredASRInputRollsBackDispatchAndNeverIssues(t *testing.T) {
	r, db, _, _, task, core := fixture(t)
	if _, err := db.Exec("CREATE TRIGGER deny_asr_input BEFORE UPDATE OF input ON galgame_asr_dispatches BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := r.Process(context.Background(), "owner", task.ID); err == nil {
		t.Fatal("ignored input update accepted")
	}
	if core.uploads != 0 || core.submits != 0 {
		t.Fatal("input not committed before external effects")
	}
	if _, err := r.Dispatch.Get(context.Background(), "owner", task.ID); err == nil {
		t.Fatal("dispatch survived business rollback")
	}
	if _, err := db.Exec("DROP TRIGGER deny_asr_input"); err != nil {
		t.Fatal(err)
	}
	if err := r.Process(context.Background(), "owner", task.ID); err != nil {
		t.Fatal("known rollback cannot admit", err)
	}
	if core.uploads != 1 || core.submits != 1 {
		t.Fatal("new admission did not execute once")
	}
}

func TestLostASRUploadAfterWorkerReturnDoesNotRecreatePermission(t *testing.T) {
	r, _, _, _, task, core := fixture(t)
	core.unknownUpload = true
	if err := r.Process(context.Background(), "owner", task.ID); err == nil {
		t.Fatal("lost upload ack accepted")
	}
	for range 3 {
		if err := r.Process(context.Background(), "owner", task.ID); err == nil {
			t.Fatal("old row became executable permission")
		}
	}
	if core.uploads != 1 || core.submits != 0 {
		t.Fatal("old upload started a new paid phase")
	}
	record, err := r.Dispatch.Get(context.Background(), "owner", task.ID)
	if err != nil || record.Status != "prepared" || record.Envelope.ResourceID == "" {
		t.Fatal("confirmed upload evidence was lost", record, err)
	}
}
