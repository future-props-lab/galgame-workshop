package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/google/uuid"
	"io"
	"os"
	"strings"
	"time"
)

const uploadAuthority = "local-go-upload-v1"
const uploadPrefix = "/_internal/v1/galgame-project-uploads/"

type PendingUpload struct {
	ID, Owner, Project, Category, Mode, Fingerprint string
	Members                                         []assets.UploadMember
	Plans                                           []assetmeta.ImportPlan
	State                                           string
}
type intakePlan struct {
	Original string   `json:"original_name"`
	Final    string   `json:"final_name"`
	Path     string   `json:"virtual_path"`
	Reasons  []string `json:"reasons"`
}

func decodePlans(raw string) ([]assetmeta.ImportPlan, error) {
	wrapped, err := json.Marshal(map[string]any{"items": json.RawMessage(raw)})
	if err != nil {
		return nil, err
	}
	normalized, err := contracts.Normalize("GalgameAssetImportPreviewOut", wrapped)
	if err != nil {
		return nil, err
	}
	var out struct {
		Items []assetmeta.ImportPlan `json:"items"`
	}
	err = json.Unmarshal(normalized, &out)
	return out.Items, err
}
func loadUpload(ctx context.Context, q query, owner, id string) (PendingUpload, error) {
	var out PendingUpload
	var manifest, plans, target string
	err := q.QueryRowContext(ctx, "SELECT id,owner_user_id,project_id,category,manifest,planned,target_path,state FROM galgame_upload_intakes WHERE owner_user_id=? AND id=?", owner, id).Scan(&out.ID, &out.Owner, &out.Project, &out.Category, &manifest, &plans, &target, &out.State)
	if err == sql.ErrNoRows {
		return out, fault.New(404, "not_found", "素材上传预留不存在")
	}
	if err != nil {
		return out, err
	}
	var body struct {
		Files []assets.UploadMember `json:"files"`
	}
	decoder := json.NewDecoder(strings.NewReader(manifest))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF {
		return out, fault.New(503, "upload_unconfirmed", "素材上传描述不可读")
	}
	_, fp, err := assets.GalgameManifest(body.Files)
	if err != nil {
		return out, err
	}
	out.Fingerprint = fp
	out.Members = body.Files
	out.Plans, err = decodePlans(plans)
	if err != nil || len(out.Plans) != len(out.Members) {
		return out, fault.New(503, "upload_unconfirmed", "素材命名预留不可读")
	}
	for _, mode := range []string{"single", "batch", "annotation", "export"} {
		if target == uploadPrefix+out.Project+"/"+out.ID+"/"+mode+"/"+fp {
			out.Mode = mode
		}
	}
	if out.Mode == "" {
		return out, fault.New(503, "upload_unconfirmed", "素材上传描述与原目标不匹配")
	}
	for i, m := range out.Members {
		if out.Plans[i].Final != m.Filename {
			return out, fault.New(503, "upload_unconfirmed", "素材上传描述与命名预留不匹配")
		}
	}
	return out, nil
}
func (s *Store) ReserveUpload(ctx context.Context, owner, projectID, category, mode string, members []assets.UploadMember, active func(context.Context) error) (PendingUpload, error) {
	return s.reserveUpload(ctx, owner, projectID, category, mode, members, active, nil)
}
func (s *Store) reserveUpload(ctx context.Context, owner, projectID, category, mode string, members []assets.UploadMember, active func(context.Context) error, attach func(*sql.Tx, PendingUpload) error) (PendingUpload, error) {
	if active == nil {
		return PendingUpload{}, fault.New(503, "upload_access_unavailable", "素材上传缺少当前账号授权")
	}
	if mode != "single" && mode != "batch" && mode != "annotation" && mode != "export" {
		return PendingUpload{}, fault.New(422, "validation_error", "素材上传模式无效")
	}
	s.mu.Lock()
	var out PendingUpload
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := project(ctx, tx, owner, projectID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT virtual_path FROM galgame_asset_metadata WHERE project_id=?", projectID)
		if err != nil {
			return err
		}
		paths := []string{}
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				rows.Close()
				return err
			}
			paths = append(paths, path)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, "SELECT planned FROM galgame_upload_intakes WHERE owner_user_id=? AND project_id=? AND state IN ('reserved','pending')", owner, projectID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return err
			}
			plans, err := decodePlans(raw)
			if err != nil {
				rows.Close()
				return fault.New(503, "upload_unconfirmed", "已有素材命名预留不可读")
			}
			for _, plan := range plans {
				paths = append(paths, plan.Path)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		names := make([]string, len(members))
		for i, m := range members {
			names[i] = m.Filename
		}
		plans, err := assetmeta.Plan(names, category, paths)
		if err != nil {
			return err
		}
		if mode == "annotation" || mode == "export" {
			directory := "voice"
			if mode == "export" {
				directory = "exports"
			}
			used := map[string]bool{}
			for _, path := range paths {
				used[textutil.Fold(path)] = true
			}
			for i, name := range names {
				virtual := directory + "/" + name
				if used[textutil.Fold(virtual)] {
					return fault.New(503, "generated_asset_path_pending", "生成文件名称暂不可用")
				}
				used[textutil.Fold(virtual)] = true
				plans[i] = assetmeta.ImportPlan{Original: name, Final: name, Path: virtual, Reasons: []string{}}
			}
		}
		originals := make([]assets.UploadMember, len(members))
		privatePlans := make([]intakePlan, len(plans))
		for i, m := range members {
			m.Filename = plans[i].Final
			originals[i] = m
			privatePlans[i] = intakePlan{plans[i].Original, plans[i].Final, plans[i].Path, plans[i].Reasons}
		}
		manifest, fp, err := assets.GalgameManifest(originals)
		if err != nil {
			return err
		}
		planned, err := json.Marshal(privatePlans)
		if err != nil {
			return err
		}
		id := strings.ReplaceAll(uuid.NewString(), "-", "")
		out = PendingUpload{ID: id, Owner: owner, Project: projectID, Category: category, Mode: mode, Fingerprint: fp, Members: originals, Plans: plans, State: "reserved"}
		target := uploadPrefix + projectID + "/" + id + "/" + mode + "/" + fp
		_, err = tx.ExecContext(ctx, "INSERT INTO galgame_upload_intakes(id,owner_user_id,project_id,target_path,assertion,category,planned,manifest,state,checked_at,receipt) VALUES(?,?,?,?,'',?,?,?,'reserved',?,NULL)", id, owner, projectID, target, category, string(planned), string(manifest), now())
		if err == nil && attach != nil {
			return attach(tx, out)
		}
		return err
	})
	s.mu.Unlock()
	if err != nil {
		return PendingUpload{}, err
	}
	if err := active(ctx); err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.RejectUpload(cleanup, owner, out.ID)
		return PendingUpload{}, err
	}
	result, err := s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='pending',assertion=?,checked_at=? WHERE owner_user_id=? AND id=? AND state='reserved'", uploadAuthority, now(), owner, out.ID)
	if err != nil {
		return PendingUpload{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return PendingUpload{}, err
	}
	if count != 1 {
		return PendingUpload{}, fault.New(503, "upload_unconfirmed", "素材上传预留已失效")
	}
	out.State = "pending"
	return out, nil
}
func (s *Store) RejectUpload(ctx context.Context, owner, id string) error {
	p, err := loadUpload(ctx, s.db, owner, id)
	if err != nil {
		return err
	}
	if p.State == "pending" {
		receipt, err := s.files.FindGalgameUpload(ctx, p.Owner, p.Project, p.ID, p.Fingerprint)
		if err == nil && receipt != nil {
			_, err = s.SettleUpload(ctx, owner, id, receipt)
			return err
		}
		if err != nil {
			problem, ok := err.(*fault.Error)
			if !ok || problem.Status != 410 {
				return err
			}
		}
	}
	_, err = s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='rejected',assertion='',checked_at=? WHERE owner_user_id=? AND id=? AND state IN ('reserved','pending')", now(), owner, id)
	return err
}
func (s *Store) UploadFiles(ctx context.Context, p PendingUpload, open func(context.Context, int) (*os.File, error), maximum int64, tools mediatools.Tools, active func(context.Context) error) ([]assets.GalgameFile, error) {
	stored, err := loadUpload(ctx, s.db, p.Owner, p.ID)
	if err != nil {
		return nil, err
	}
	if stored.Project != p.Project || stored.Fingerprint != p.Fingerprint || stored.State != "pending" {
		return nil, fault.New(409, "upload_outcome_conflict", "素材上传预留已变化或已经结束")
	}
	return s.files.UploadGalgame(ctx, assets.GalgameUploadRequest{Owner: stored.Owner, Project: stored.Project, Request: stored.ID, Members: stored.Members, Maximum: maximum, Tools: tools, Authorize: active, Open: open})
}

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
		if err := checkReceipt(p, receipt); err != nil {
			return err
		}
		stamp := now()
		for i, row := range receipt {
			var existing string
			err := tx.QueryRowContext(ctx, "SELECT project_id FROM galgame_asset_metadata WHERE asset_id=?", row.ID).Scan(&existing)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil && existing != p.Project {
				return fault.New(409, "asset_metadata_scope", "素材元数据不属于当前项目")
			}
			if p.State == "settled" && err == sql.ErrNoRows {
				return fault.New(410, "upload_result_erased", "此上传所属素材已删除，不重新创建元数据")
			}
			if p.State == "pending" {
				status := "ready"
				if row.Kind == "audio" {
					status = "pending"
				}
				probe := row.Inspection
				_, err = tx.ExecContext(ctx, "INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms,transcript_status,transcript_revision,transcript_segments,updated_at) VALUES(?,?,?,?,'auto',?,?,?,?,?,0,'[]',?) ON CONFLICT(asset_id) DO UPDATE SET category=excluded.category,virtual_path=excluded.virtual_path,checksum_sha256=excluded.checksum_sha256,width=excluded.width,height=excluded.height,duration_ms=excluded.duration_ms,updated_at=excluded.updated_at", row.ID, p.Project, p.Category, p.Plans[i].Path, probe.SHA, probe.Width, probe.Height, probe.Duration, status, stamp)
				if err != nil {
					return err
				}
			}
		}
		body, err := json.Marshal(map[string]any{"items": receipt})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='settled',assertion='',receipt=?,checked_at=? WHERE owner_user_id=? AND id=? AND state IN ('pending','settled')", string(body), stamp, owner, id); err != nil {
			return err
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
			view := catalogAsset(a)
			var sha sql.NullString
			var width, height, duration sql.NullInt64
			var transcript, language, source sql.NullString
			var segments string
			if err := tx.QueryRowContext(ctx, "SELECT category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms,transcript,transcript_language,transcript_status,transcript_source,transcript_revision,transcript_segments FROM galgame_asset_metadata WHERE asset_id=? AND project_id=?", row.ID, p.Project).Scan(&view.Category, &view.Path, &view.Policy, &sha, &width, &height, &duration, &transcript, &language, &view.TranscriptStatus, &source, &view.TranscriptRevision, &segments); err != nil {
				return err
			}
			if sha.Valid {
				view.SHA = &sha.String
			}
			if width.Valid {
				view.Width = &width.Int64
			}
			if height.Valid {
				view.Height = &height.Int64
			}
			if duration.Valid {
				view.Duration = &duration.Int64
			}
			if transcript.Valid {
				view.Transcript = &transcript.String
			}
			if language.Valid {
				view.Language = &language.String
			}
			if source.Valid {
				view.TranscriptSource = &source.String
			}
			if segments == "null" {
				segments = "[]"
			}
			if !json.Valid([]byte(segments)) {
				return fault.New(503, "upload_unconfirmed", "素材转录元数据不可读")
			}
			view.Segments = json.RawMessage(bytes.Clone([]byte(segments)))
			out = append(out, view)
		}
		return nil
	})
	return out, err
}
func (s *Store) ResumeUploads(ctx context.Context) error {
	return s.resumeUploads(ctx, "", nil)
}
func (s *Store) resumeProjectUploads(ctx context.Context, owner, projectID string) error {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return err
	}
	if err := s.resumeUploads(ctx, " AND owner_user_id=? AND project_id=?", []any{owner, projectID}); err != nil {
		return fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
	}
	return nil
}

// A receiver can publish after the initial reconciliation and before a second
// request acquires the business gate. Such files must not be renamed or scanned
// until their reserved category/path is projected exactly once.
func (s *Store) unsettledOriginals(ctx context.Context, owner, projectID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM galgame_upload_intakes WHERE owner_user_id=? AND project_id=? AND state='pending'", owner, projectID)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range keys {
		p, err := loadUpload(ctx, s.db, owner, id)
		if err != nil {
			return nil, err
		}
		if p.State != "pending" {
			continue
		}
		receipt, err := s.files.FindGalgameUpload(ctx, owner, projectID, id, p.Fingerprint)
		if problem, ok := err.(*fault.Error); ok && problem.Status == 410 {
			continue
		}
		if err != nil {
			return nil, fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
		}
		for _, a := range receipt {
			out[a.ID] = true
		}
	}
	return out, nil
}
func (s *Store) resumeUploads(ctx context.Context, scope string, args []any) error {
	limit := ""
	if scope == "" {
		limit = " LIMIT 20"
	}
	rows, err := s.db.QueryContext(ctx, "SELECT owner_user_id,id FROM galgame_upload_intakes WHERE state='pending'"+scope+" ORDER BY checked_at,id"+limit, args...)
	if err != nil {
		return err
	}
	keys := [][2]string{}
	for rows.Next() {
		var key [2]string
		if err := rows.Scan(&key[0], &key[1]); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var result error
	for _, key := range keys {
		p, err := loadUpload(ctx, s.db, key[0], key[1])
		if err == nil {
			var receipt []assets.GalgameFile
			receipt, err = s.files.FindGalgameUpload(ctx, p.Owner, p.Project, p.ID, p.Fingerprint)
			if err == nil && receipt != nil {
				_, err = s.SettleUpload(ctx, p.Owner, p.ID, receipt)
			} else if problem, ok := err.(*fault.Error); ok && problem.Status == 410 {
				err = s.RejectUpload(ctx, p.Owner, p.ID)
			}
		}
		_, touch := s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET checked_at=? WHERE owner_user_id=? AND id=? AND state='pending'", now(), key[0], key[1])
		if err != nil {
			result = fmt.Errorf("素材上传回执仍待核对: %w", err)
		}
		if touch != nil {
			result = touch
		}
	}
	return result
}

// RecoverUploadsExclusive rejects only reservations known not to have started
// their receiver call. Pending batches are read-only reconciled, never resent.
func (s *Store) RecoverUploadsExclusive(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='rejected',assertion='',checked_at=? WHERE state='reserved'", now()); err != nil {
		return err
	}
	return s.ResumeUploads(ctx)
}
func (s *Store) RunUploads(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.ResumeUploads(ctx)
		}
	}
}
