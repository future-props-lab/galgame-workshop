package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/google/uuid"
)

func documentAssets(doc document.Document) []document.Object {
	out := []document.Object{}
	for _, value := range doc.Value["assets"].([]any) {
		out = append(out, value.(map[string]any))
	}
	return out
}
func fileIDs(doc document.Document) []string {
	out := []string{}
	for _, a := range documentAssets(doc) {
		out = append(out, a["fileId"].(string))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Historical protection is a superset of current metadata. Keep the two
// slices independent even when appending and sorting fits in the input capacity.
func (s *Store) retained(ctx context.Context, id string, current []string) ([]string, error) {
	ids := slices.Clone(current)
	rows, err := s.db.QueryContext(ctx, "SELECT document FROM galgame_story_snapshots WHERE project_id=? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		old, err := document.Normalize(json.RawMessage(raw))
		if err != nil {
			return nil, fault.New(422, "invalid_story_document", "历史快照格式无效，不能忽略其素材引用")
		}
		ids = append(ids, fileIDs(old)...)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
func validateMedia(doc document.Document, metadata []assets.Description) error {
	index := map[string]assets.Description{}
	for _, a := range metadata {
		index[a.ID] = a
	}
	mime := map[string][]string{"image": {"image/jpeg", "image/png", "image/webp", "image/avif"}, "audio": {"audio/mpeg", "audio/wav", "audio/x-wav", "audio/mp4", "audio/x-m4a", "audio/ogg"}, "video": {"video/mp4", "video/webm", "video/quicktime"}}
	for _, a := range documentAssets(doc) {
		m, ok := index[a["fileId"].(string)]
		kind := a["type"].(string)
		if !ok {
			return fault.New(422, "invalid_story_document", "故事素材引用的文件不存在")
		}
		if m.Kind != kind || !slices.Contains(mime[kind], m.MIMEType) {
			message := map[string]string{"image": "故事图片素材必须引用静态图片", "audio": "故事声音素材必须引用支持的音频文件", "video": "故事视频素材必须引用 MP4、WebM 或 MOV"}[kind]
			return fault.New(422, "invalid_story_document", message)
		}
	}
	return nil
}
func syncFiles(ctx context.Context, tx *sql.Tx, id string, ids []string) error {
	rows, err := tx.QueryContext(ctx, "SELECT asset_id FROM galgame_project_asset_references WHERE project_id=?", id)
	if err != nil {
		return err
	}
	old := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		old[key] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for key := range old {
		if !slices.Contains(ids, key) {
			if _, err := tx.ExecContext(ctx, "DELETE FROM galgame_project_asset_references WHERE project_id=? AND asset_id=?", id, key); err != nil {
				return err
			}
		}
	}
	for _, key := range ids {
		if !old[key] {
			if _, err := tx.ExecContext(ctx, "INSERT INTO galgame_project_asset_references(id,project_id,asset_id,created_at) VALUES(?,?,?,?)", uuid.NewString(), id, key, now()); err != nil {
				return err
			}
		}
	}
	return nil
}
