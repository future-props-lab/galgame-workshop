// Package transcription coordinates Galgame-owned jobs through public Core
// identity, resource and task APIs. It never calls a model provider directly.
package transcription

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

type Core interface {
	dispatch.Core
	apphost.Authority
}
type Runner struct {
	Business *storage.Store
	Dispatch *dispatch.Store
	Core     Core
}

func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = r.ProcessOnce(ctx)
		}
	}
}
func (r *Runner) ProcessOnce(ctx context.Context) error {
	candidates, err := r.Business.ASRSelections(ctx)
	if err != nil {
		return err
	}
	selected := []storage.ASRSelection{}
	counts := map[string]int{}
	for _, row := range candidates {
		limit := max(1, min(8, row.Concurrency))
		if counts[row.Project] >= limit {
			continue
		}
		selected = append(selected, row)
		counts[row.Project]++
		if len(selected) == 4 {
			break
		}
	}
	var group sync.WaitGroup
	var mu sync.Mutex
	var result error
	for _, row := range selected {
		group.Go(func() {
			if err := r.Process(ctx, row.Owner, row.ID); err != nil {
				mu.Lock()
				result = errors.Join(result, err)
				mu.Unlock()
			}
		})
	}
	group.Wait()
	return result
}
func absent(err error) bool {
	var problem *fault.Error
	return errors.As(err, &problem) && problem.Status == 404
}
func (r *Runner) Process(ctx context.Context, owner, id string) (resultErr error) {
	defer func() {
		if resultErr == nil || ctx.Err() != nil {
			return
		}
		message := "识别结果尚待核对，未重复提交原任务"
		var problem *fault.Error
		if errors.As(resultErr, &problem) && (problem.Status == 401 || problem.Status == 403) {
			message = "任务授权已结束，请重新连接后核对原任务"
		}
		note, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = r.Business.NoteASR(note, owner, id, message)
	}()
	work, err := r.Business.ClaimASR(ctx, owner, id)
	if err != nil {
		return err
	}
	runner := dispatch.Runner{Store: r.Dispatch, Core: r.Core}
	record, err := r.Dispatch.Get(ctx, owner, id)
	if err == nil && record.Status == "completed" {
		var result storage.ASRResult
		if json.Unmarshal(record.Envelope.Value, &result) != nil {
			return fault.New(503, "asr_result_unreadable", "已接收识别结果不可读，未重新提交")
		}
		if err := work.Intent.Authorization.Refresh(ctx, r.Core, work.Credential); err != nil {
			return err
		}
		return r.Business.SettleASR(ctx, work, result)
	}
	if err != nil && !absent(err) {
		return err
	}
	if err := work.Intent.Authorization.Refresh(ctx, r.Core, work.Credential); err != nil {
		return err
	}
	var content []byte
	var permit *dispatch.IssuePermit
	if absent(err) {
		file, input, readErr := r.Business.ASROriginal(ctx, work)
		if readErr != nil {
			return r.failBeforeIssue(ctx, work, readErr)
		}
		content, readErr = io.ReadAll(io.LimitReader(file, work.ByteLimit+1))
		closeErr := file.Close()
		if readErr != nil {
			return r.failBeforeIssue(ctx, work, readErr)
		}
		if closeErr != nil {
			return closeErr
		}
		if int64(len(content)) != input.Bytes {
			return r.failBeforeIssue(ctx, work, fault.New(409, "asr_input_changed", "识别原件长度已变化"))
		}
		sum := sha256.Sum256(content)
		input.SHA = hex.EncodeToString(sum[:])
		envelope := dispatch.Envelope{Input: dispatch.Input{SHA256: input.SHA, Bytes: input.Bytes, Name: input.Name, MIME: input.MIME}, Request: protocol.Execution{ApplicationID: r.Core.ApplicationID(), RequestID: id, SessionID: storage.ASRSession(work.Project), Kind: "model", Capability: "speech_recognition", ConnectionID: work.Intent.Model.ConnectionID, Model: work.Intent.Model.Model, Parameters: map[string]any{"language": work.Task.Language}}}
		raw, err := jsonio.PythonJSONCompact(envelope)
		if err != nil {
			return err
		}
		fingerprint := sha256.Sum256(raw)
		record, permit, err = r.Business.RememberASRInput(ctx, r.Dispatch, work, input, envelope, hex.EncodeToString(fingerprint[:]))
		if err != nil {
			return err
		}
	}
	if record.Status == "prepared" || record.Status == "uploading" || record.Status == "sending" {
		if err := work.Intent.Authorization.Refresh(ctx, r.Core, work.Credential); err != nil {
			return err
		}
		if permit != nil {
			record, err = runner.StartOwned(ctx, work.Credential, permit, content)
		} else {
			record, err = runner.Reconcile(ctx, work.Credential, owner, id)
		}
		if err != nil {
			return err
		}
	}
	if record.Status != "bound" || record.TaskID == "" {
		return fault.New(503, "asr_result_unconfirmed", "识别调用结果尚未确认，不重新提交")
	}
	task, err := r.Core.Task(ctx, work.Credential, record.TaskID)
	if err != nil {
		return err
	}
	if err := boundTask(record, task); err != nil {
		return err
	}
	result, known, err := Result(task)
	if err != nil {
		return err
	}
	if !known {
		return nil
	}
	// Preserve a received outcome before its business projection. A failing
	// transcript transaction cannot make us lose or rerun this Core result.
	if _, err := runner.Complete(ctx, owner, id, result); err != nil {
		return err
	}
	if err := work.Intent.Authorization.Refresh(ctx, r.Core, work.Credential); err != nil {
		return err
	}
	return r.Business.SettleASR(ctx, work, result)
}

func boundTask(record dispatch.Record, task protocol.Task) error {
	if task.ID == "" || task.ID != record.TaskID {
		return fault.New(503, "asr_result_unconfirmed", "Core 识别任务范围不符，未使用此结果")
	}
	actual := task.Request
	if err := actual.Normalize(); err != nil {
		return err
	}
	wanted := record.Envelope.Request
	if err := wanted.Normalize(); err != nil {
		return err
	}
	a, err := jsonio.PythonJSONCompact(actual)
	if err != nil {
		return err
	}
	b, err := jsonio.PythonJSONCompact(wanted)
	if err != nil {
		return err
	}
	if !bytes.Equal(a, b) {
		return fault.New(503, "asr_result_unconfirmed", "Core 识别请求与原记录不符，未使用此结果")
	}
	return nil
}

func (r *Runner) failBeforeIssue(ctx context.Context, work storage.ASRWork, err error) error {
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status >= 500 {
		return err
	}
	// This method is reached only before a first upload/submission, or from a
	// durable prepared phase proving no Core task has been issued.
	message := problem.Detail
	return r.Business.SettleASR(ctx, work, storage.ASRResult{Status: "failed", Segments: []protocol.TranscriptSegment{}, Error: &message})
}

func Result(task protocol.Task) (storage.ASRResult, bool, error) {
	var out storage.ASRResult
	if task.Outcome != nil && task.Outcome.Status == "interrupted" || task.Outcome == nil && (task.Status == "interrupted" || task.Status == "cancelled") {
		return out, false, fault.New(503, "asr_result_unconfirmed", "Core 识别结果尚待核对，未重新提交")
	}
	if task.Outcome == nil {
		return out, false, nil
	}
	if task.Outcome.Status != "completed" && task.Outcome.Status != "failed" {
		return out, false, nil
	}
	if task.Outcome.Status == "completed" {
		var payload struct {
			Text     *string                      `json:"text"`
			Segments []protocol.TranscriptSegment `json:"segments"`
		}
		if json.Unmarshal(task.Outcome.Result, &payload) != nil || payload.Text == nil {
			return out, false, fault.New(503, "asr_result_unreadable", "已接收识别结果不可读，未重新提交")
		}
		out = storage.ASRResult{Status: "completed", Text: payload.Text, Segments: payload.Segments}
		if task.Status == "cancelled" {
			message := "Core 任务已取消，已返回的识别结果保留在任务记录"
			out.Status = "failed"
			out.Error = &message
		}
	} else {
		message := "语音识别未完成"
		if task.Outcome.Error != nil {
			message = task.Outcome.Error.Message
		}
		out = storage.ASRResult{Status: "failed", Segments: []protocol.TranscriptSegment{}, Error: &message}
	}
	if out.Segments == nil {
		out.Segments = []protocol.TranscriptSegment{}
	}
	return out, true, nil
}
