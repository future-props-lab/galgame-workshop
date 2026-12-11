package storage

import (
	"context"
	"database/sql"
	"math"
	"regexp"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

type TranscriptEdit struct {
	Expected int64   `json:"expectedRevision"`
	Text     string  `json:"text"`
	Language *string `json:"language"`
}
type Transcript struct {
	AssetID  string  `json:"assetId"`
	Text     string  `json:"transcript"`
	Language *string `json:"language"`
	Source   string  `json:"source"`
	Revision int64   `json:"revision"`
}

var originalID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// PatchTranscript owns only the project transcript. The original's revision,
// story and retained snapshots are independent and are never changed here.
func (s *Store) PatchTranscript(ctx context.Context, owner, projectID, assetID string, body TranscriptEdit) (Transcript, error) {
	var out Transcript
	if body.Expected < 0 || body.Expected == math.MaxInt64 || !utf8.ValidString(body.Text) || utf8.RuneCountInString(body.Text) > 20000 {
		return out, fault.New(422, "validation_error", "转录正文或版本无效")
	}
	if body.Language != nil && *body.Language != "auto" && *body.Language != "zh" && *body.Language != "ja" {
		return out, fault.New(422, "validation_error", "转录语言无效")
	}
	// Resolve known upload receipts before editing, so delayed projection cannot
	// overwrite this edit or make a received original appear unregistered.
	if err := s.resumeProjectUploads(ctx, owner, projectID); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return out, err
	}
	missing := func() error { return fault.New(404, "not_found", "语音素材不存在") }
	if !originalID.MatchString(assetID) {
		return out, missing()
	}
	originals, err := s.files.StoryCatalog(ctx, owner, projectID, "")
	if err != nil {
		return out, err
	}
	found := false
	for _, a := range originals {
		if a.ID == assetID && a.Kind == "audio" {
			found = true
			break
		}
	}
	if !found {
		return out, missing()
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		var revision int64
		var oldText, language sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT transcript_revision,transcript,transcript_language FROM galgame_asset_metadata WHERE project_id=? AND asset_id=?", projectID, assetID).Scan(&revision, &oldText, &language)
		if err == sql.ErrNoRows {
			return missing()
		}
		if err != nil {
			return err
		}
		if revision != body.Expected {
			var old any
			if oldText.Valid {
				old = oldText.String
			}
			return fault.Revision(body.Expected, revision, map[string]any{"assetId": assetID, "transcript": old})
		}
		if body.Language != nil {
			language = sql.NullString{String: *body.Language, Valid: true}
		}
		out = Transcript{AssetID: assetID, Text: textutil.Trim(body.Text), Source: "manual", Revision: revision + 1}
		if language.Valid {
			out.Language = &language.String
		}
		result, err := tx.ExecContext(ctx, "UPDATE galgame_asset_metadata SET transcript=?,transcript_language=?,transcript_status='ready',transcript_source='manual',transcript_revision=?,transcript_segments='[]',updated_at=? WHERE project_id=? AND asset_id=? AND transcript_revision=?", out.Text, out.Language, out.Revision, now(), projectID, assetID, revision)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fault.New(409, "revision_conflict", "转录版本已变更")
		}
		return nil
	})
	if err != nil {
		return Transcript{}, err
	}
	return out, nil
}
