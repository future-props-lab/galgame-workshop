package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

func (j *Jobs) WorkDirectory(job LocalJob) (string, error) {
	dir, err := j.folder(job.Owner, job.ID, true)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.Mkdir("work", 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "work"), nil
}

// The pixel worker records its terminal acknowledgement before stdout. This
// recovers that exact output when the Go reader exits between those two steps.
func (j *Jobs) recoverEngineResult(ctx context.Context, job LocalJob) (bool, error) {
	dir, err := j.folder(job.Owner, job.ID, false)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	work := filepath.Join(dir, "work")
	if _, err := os.Lstat(work); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if _, err := privatefile.CheckRoot(work); err != nil {
		return false, err
	}
	raw, err := privatefile.Read(filepath.Join(work, "engine-result.json"), 64<<10)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var packet engineMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&packet) != nil || decoder.Decode(new(any)) != io.EOF || packet.Schema != 1 || packet.Request == "" || packet.Receipt == nil || *packet.Receipt != (EngineReceipt{Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding}) {
		return false, renderUnavailable()
	}
	if packet.Type == "error" || packet.Type == "cancelled" {
		status, message := "failed", "本地渲染未能完成"
		if packet.Type == "cancelled" {
			status, message = "cancelled", "本地渲染已停止"
		}
		_, err := j.Record(ctx, job, RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: status, Error: &message})
		return err == nil, err
	}
	output := packet.Output
	if packet.Type != "result" || output == nil || output.Name != "output.mp4" || output.MIME != "video/mp4" || output.Bytes < 1 || output.Bytes > 8<<30 || !validOutputSHA(output.SHA) || output.Width < 1 || output.Height < 1 || output.Duration < 0 {
		return false, renderUnavailable()
	}
	var payload string
	if err := j.db.QueryRowContext(ctx, "SELECT payload FROM galgame_export_jobs WHERE owner_user_id=? AND id=?", job.Owner, job.ID).Scan(&payload); err != nil {
		return false, err
	}
	var input struct {
		Filename string `json:"filename"`
	}
	if json.Unmarshal([]byte(payload), &input) != nil || input.Filename == "" {
		return false, renderUnavailable()
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return false, err
	}
	defer root.Close()
	file, err := root.OpenFile("output.mp4", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != output.Bytes {
		return false, renderUnavailable()
	}
	hash := sha256.New()
	if _, err := io.CopyBuffer(hash, renderContextReader{ctx, file}, make([]byte, 128<<10)); err != nil {
		return false, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != output.SHA {
		return false, renderUnavailable()
	}
	artifact := &Artifact{File: file, Bytes: output.Bytes, SHA: output.SHA, MIME: output.MIME, Width: output.Width, Height: output.Height, Duration: output.Duration, directory: work, persistent: true}
	_, err = j.Seal(ctx, job, artifact, input.Filename)
	return err == nil, err
}
