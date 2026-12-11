package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
)

func TestSnapshotExportsOwnedOriginalAndTranscriptWithoutHistoryOrCredentials(t *testing.T) {
	s, db, adb := fixture(t)
	ctx := context.Background()
	p := mustCreate(t, s)
	body := `{"generated":"合成"}`
	member, open := signedInput(t, "Generated.json", body)
	pending, err := s.ReserveUpload(ctx, "owner", p.ID, "other", "single", []assets.UploadMember{member}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.UploadFiles(ctx, pending, open, 200<<20, mediatools.Tools{}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SettleUpload(ctx, "owner", pending.ID, receipt); err != nil {
		t.Fatal(err)
	}
	id := receipt[0].ID
	if _, err := db.Exec("UPDATE galgame_asset_metadata SET transcript='Retained manual',transcript_source='manual',transcript_status='ready',transcript_revision=7 WHERE asset_id=?", id); err != nil {
		t.Fatal(err)
	}
	capture, err := s.CaptureSnapshot(ctx, "owner", p.ID)
	if err != nil || len(capture.Sources) != 1 {
		t.Fatal(err)
	}
	record := capture.Values["assets"].([]any)[0].(map[string]any)
	if record["transcript_revision"] != int64(7) || *record["transcript"].(*string) != "Retained manual" || record["id"] != id {
		t.Fatal("metadata omitted")
	}
	if _, err := s.CaptureSnapshot(ctx, "other", p.ID); err == nil {
		t.Fatal("foreign archive exported")
	}
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "snapshot.zip"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	raw, _ := json.Marshal(capture.Values)
	if _, err := projectarchive.Export(ctx, file, "galgame-workshop", capture.Provenance, raw, capture.Sources, projectarchive.DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	info, _ := file.Stat()
	archive, err := projectarchive.Open(ctx, file, info.Size(), "galgame-workshop", projectarchive.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	var actual bytes.Buffer
	if err := archive.Copy(ctx, id, &actual); err != nil || actual.String() != body {
		t.Fatal("original mismatch", err)
	}
	if bytes.Contains(archive.Project, []byte("storage_key")) || bytes.Contains(archive.Project, []byte("assertion_id")) {
		t.Fatal("private state leaked")
	}
	if _, err := adb.Exec("UPDATE visual_assets SET revision=revision+1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if f, err := capture.Sources[0].Open(ctx); err == nil {
		f.Close()
		t.Fatal("changed original exported")
	}
	if _, err := adb.Exec("UPDATE visual_assets SET galgame_project_id='other-project' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if f, err := capture.Sources[0].Open(ctx); err == nil {
		f.Close()
		t.Fatal("moved original exported")
	}
}
