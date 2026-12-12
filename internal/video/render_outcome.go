package video

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

type SealedMedia struct {
	Filename string `json:"filename"`
	MIME     string `json:"mime_type"`
	Bytes    int64  `json:"byte_size"`
	SHA      string `json:"content_sha256"`
	Width    int64  `json:"width"`
	Height   int64  `json:"height"`
	Duration int64  `json:"duration_ms"`
}
type RenderOutcome struct {
	Schema  int          `json:"schema_version"`
	Owner   string       `json:"owner"`
	ID      string       `json:"id"`
	Project string       `json:"project_id"`
	Binding string       `json:"binding"`
	Status  string       `json:"status"`
	Media   *SealedMedia `json:"media"`
	Error   *string      `json:"error"`
}

func validateRenderOutcome(outcome RenderOutcome, job LocalJob) error {
	if outcome.Schema != 1 || outcome.Owner != job.Owner || outcome.ID != job.ID || outcome.Project != job.Project || outcome.Binding != job.Binding {
		return renderUnavailable()
	}
	switch outcome.Status {
	case "completed":
		m := outcome.Media
		if m == nil || outcome.Error != nil ||
			m.Filename == "" || m.Filename == "." || m.Filename == ".." ||
			filepath.Base(m.Filename) != m.Filename || strings.ContainsAny(m.Filename, "\\/\x00") ||
			m.MIME != "video/mp4" || m.Bytes < 1 || m.Bytes > 8<<30 || !validOutputSHA(m.SHA) ||
			m.Width < 1 || m.Height < 1 || m.Duration < 0 {
			return renderUnavailable()
		}
	case "failed", "interrupted", "cancelled":
		if outcome.Media != nil || outcome.Error == nil || *outcome.Error == "" {
			return renderUnavailable()
		}
	default:
		return renderUnavailable()
	}
	return nil
}

// A missing receipt and a malformed one have different recovery semantics.
func readRenderOutcome(dir string, job LocalJob) (*RenderOutcome, error) {
	path := filepath.Join(dir, "result.json")
	var out RenderOutcome
	raw, err := privatefile.Read(path, 128<<10)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, renderUnavailable()
	}
	if err := validateRenderOutcome(out, job); err != nil {
		return nil, err
	}
	return &out, nil
}

func matchOutcome(prior, next RenderOutcome) error {
	a, err := json.Marshal(prior)
	if err != nil {
		return err
	}
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if !bytes.Equal(a, b) {
		return fault.New(409, "render_outcome_conflict", "本地渲染任务已有不同结果")
	}
	return nil
}

// The caller holds the job lock across the receipt check and SQL projection.
func writeRenderOutcome(ctx context.Context, dir string, job LocalJob, outcome RenderOutcome, artifact *Artifact) error {
	prior, err := readRenderOutcome(dir, job)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Check a previous acknowledgement before touching the movie: SQL might
	// still be pending and the earlier outcome may not even be a success.
	if prior != nil {
		if err := matchOutcome(*prior, outcome); err != nil {
			return err
		}
	}
	if artifact != nil {
		if err := sealArtifact(ctx, dir, artifact); err != nil {
			return err
		}
	}
	if prior != nil {
		return nil
	}
	return privatefile.JSON(filepath.Join(dir, "result.json"), outcome)
}
