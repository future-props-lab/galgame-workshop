package storage

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"testing"
)

func TestASRHistoryIsOwnerScopedAndBoundedWithoutRewritingLegacyRows(t *testing.T) {
	s, db, _ := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	err := sqlite.Transaction(ctx, db, func(tx *sql.Tx) error {
		for i := range 502 {
			owner := "owner"
			if i == 501 {
				owner = "other"
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO galgame_asset_transcription_tasks(id,owner_user_id,project_id,asset_id,provider_name,model_slug,language,force,status,result_text,result_segments,error,revision,created_at) VALUES(?,?,?,'generated-original','Generated provider','generated','auto',0,'completed','Preserved','null',NULL,2,?)", fmt.Sprintf("generated-%03d", i), owner, p.ID, fmt.Sprintf("2026-01-01 00:00:00.%06d", i))
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.ASRHistory(ctx, "owner", p.ID)
	if err != nil || len(rows) != 500 || rows[0].ID != "generated-500" || rows[499].ID != "generated-001" {
		t.Fatal("ASR history order/limit/scope changed", err)
	}
	if rows[0].Text == nil || *rows[0].Text != "Preserved" || string(rows[0].Segments) != "[]" || rows[0].Started != nil || rows[0].Finished != nil || rows[0].Revision != 2 {
		t.Fatal("legacy history projection changed result")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks WHERE result_segments='null'") != 502 {
		t.Fatal("history read rewrote stored JSON")
	}
	if _, err := s.ASRHistory(ctx, "other", p.ID); err == nil {
		t.Fatal("foreign ASR history exposed")
	}
	if err := s.DeleteProject(ctx, "owner", p.ID, 0, context.Context.Err); err == nil {
		t.Fatal("project deletion cascaded through foreign task ownership")
	}
	if _, err := db.Exec("UPDATE galgame_asset_transcription_tasks SET result_segments='{' WHERE id='generated-500'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ASRHistory(ctx, "owner", p.ID); err == nil {
		t.Fatal("unreadable history was silently discarded")
	}
	if count(t, db, "SELECT count(*) FROM galgame_asset_transcription_tasks WHERE result_segments='{' ") != 1 {
		t.Fatal("unreadable historical result changed")
	}
}
