package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func checkReceipt(p PendingUpload, receipt []assets.GalgameFile) error {
	if len(receipt) != len(p.Members) {
		return fault.New(503, "upload_unconfirmed", "素材上传回执数量不匹配")
	}
	seen := map[string]bool{}
	for i, row := range receipt {
		m := p.Members[i]
		if row.ID == "" || seen[row.ID] || row.Inspection == nil || row.Inspection.SHA != m.SHA || row.ByteSize != m.Bytes || row.OriginalFilename != m.Filename {
			return fault.New(503, "upload_unconfirmed", "素材上传回执与原描述不匹配")
		}
		seen[row.ID] = true
	}
	return nil
}

type uploadReceipt struct {
	Items []assets.GalgameFile `json:"items"`
}

// Match the exact files accepted for this reservation, even if two files have
// the same contents. A replay reads the saved receipt and never rewrites it.
func (s *Store) confirmedFiles(ctx context.Context, tx *sql.Tx, p PendingUpload, reported []assets.GalgameFile) ([]assets.GalgameFile, error) {
	var saved uploadReceipt
	if p.State == "settled" {
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT receipt FROM galgame_upload_intakes WHERE owner_user_id=? AND id=?", p.Owner, p.ID).Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &saved) != nil {
			return nil, fault.New(503, "upload_unconfirmed", "已保存的素材回执不可读")
		}
	} else {
		files, err := s.files.FindGalgameUpload(ctx, p.Owner, p.Project, p.ID, p.Fingerprint)
		if err != nil {
			return nil, err
		}
		saved.Items = files
	}
	if err := checkReceipt(p, saved.Items); err != nil {
		return nil, err
	}
	if err := checkReceipt(p, reported); err != nil {
		return nil, err
	}
	for i, file := range saved.Items {
		if file.ID != reported[i].ID {
			return nil, fault.New(409, "upload_outcome_conflict", "素材编号与原上传回执不一致")
		}
	}
	return saved.Items, nil
}

func (s *Store) SettleUpload(ctx context.Context, owner, id string, receipt []assets.GalgameFile) ([]CatalogAsset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []CatalogAsset
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		p, err := loadUpload(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if p.State != "pending" && p.State != "settled" {
			return fault.New(409, "upload_outcome_conflict", "素材上传结果已经确定")
		}
		if _, err := project(ctx, tx, owner, p.Project); err != nil {
			return err
		}
		receipt, err := s.confirmedFiles(ctx, tx, p, receipt)
		if err != nil {
			return err
		}
		stamp := now()
		for i, row := range receipt {
			exists, err := projectMetadataExists(ctx, tx, p.Project, row.ID)
			if err != nil {
				return err
			}
			if p.State == "settled" {
				if !exists {
					return fault.New(410, "upload_result_erased", "此上传所属素材已删除，不重新创建元数据")
				}
				continue
			}
			location := reservedLocation{category: p.Category, path: p.Plans[i].Path}
			if err := saveInspection(ctx, tx, p.Project, row, stamp, &location); err != nil {
				return err
			}
		}
		if p.State == "pending" {
			body, err := json.Marshal(uploadReceipt{Items: receipt})
			if err != nil {
				return err
			}
			if err := requireUploadWrite(tx.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='settled',assertion='',receipt=?,checked_at=? WHERE owner_user_id=? AND id=? AND state='pending'", string(body), stamp, owner, id)); err != nil {
				return err
			}
		}
		// Build the response from the committed file projection and this transaction's
		// metadata. A repeated settlement never overwrites later transcript edits.
		out = make([]CatalogAsset, 0, len(receipt))
		for _, row := range receipt {
			a, err := s.files.Describe(ctx, owner, row.ID)
			if err != nil {
				return err
			}
			if !a.GalgameProjectID.Valid || a.GalgameProjectID.String != p.Project {
				return fault.New(409, "asset_metadata_scope", "上传回执原件不属于当前项目")
			}
			metadata, err := scanCatalogMetadata(tx.QueryRowContext(ctx, catalogSelection+" AND asset_id=?", p.Project, row.ID))
			if err != nil {
				if problem, ok := err.(*fault.Error); ok && problem.Code == "invalid_asset_metadata" {
					return fault.New(503, "upload_unconfirmed", "素材转录元数据不可读")
				}
				return err
			}
			out = append(out, overlayCatalog(a, metadata, true))
		}
		return nil
	})
	return out, err
}
