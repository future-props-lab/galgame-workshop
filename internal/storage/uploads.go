package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/galgame-workshop/internal/assetmeta"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/google/uuid"
)

const uploadAuthority = "local-go-upload-v1"
const uploadPrefix = "/_internal/v1/galgame-project-uploads/"

type PendingUpload struct {
	ID, Owner, Project, Category, Mode, Fingerprint string
	Members                                         []assets.UploadMember
	Plans                                           []assetmeta.ImportPlan
	State                                           string
	localInput                                      bool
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
	err := q.QueryRowContext(ctx, "SELECT id,owner_user_id,project_id,category,manifest,planned,target_path,state,assertion=? AND receipt IS NULL FROM galgame_upload_intakes WHERE owner_user_id=? AND id=?", uploadAuthority, owner, id).Scan(&out.ID, &out.Owner, &out.Project, &out.Category, &manifest, &plans, &target, &out.State, &out.localInput)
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

func requireUploadWrite(result sql.Result, err error) error {
	return sqlite.RequireOne(result, err, fault.New(503, "upload_unconfirmed", "素材上传状态未能确认"))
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
		paths, err := uploadPaths(ctx, tx, owner, projectID)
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
		err = requireUploadWrite(tx.ExecContext(ctx, "INSERT INTO galgame_upload_intakes(id,owner_user_id,project_id,target_path,assertion,category,planned,manifest,state,checked_at,receipt) VALUES(?,?,?,?,'',?,?,?,'reserved',?,NULL)", id, owner, projectID, target, category, string(planned), string(manifest), now()))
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
		s.finishFailedUpload(out)
		return PendingUpload{}, err
	}
	if err := requireUploadWrite(s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='pending',assertion=?,checked_at=? WHERE owner_user_id=? AND id=? AND state='reserved'", uploadAuthority, now(), owner, out.ID)); err != nil {
		s.finishFailedUpload(out)
		return PendingUpload{}, err
	}
	out.State = "pending"
	out.localInput = true
	return out, nil
}

type AssetImport struct {
	Category string
	Batch    bool
	Members  []assets.UploadMember
	Open     func(context.Context, int) (*os.File, error)
	Maximum  int64
	Tools    mediatools.Tools
}

// ImportAssets owns one fresh reservation for the lifetime of this call.
// Generated video can span calls and retains its separate recovery policy.
func (s *Store) ImportAssets(ctx context.Context, owner, project string, input AssetImport, active func(context.Context) error) ([]CatalogAsset, []assetmeta.ImportPlan, error) {
	mode := "single"
	if input.Batch {
		mode = "batch"
	}
	pending, err := s.ReserveUpload(ctx, owner, project, input.Category, mode, input.Members, active)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := s.UploadFiles(ctx, pending, input.Open, input.Maximum, input.Tools, active)
	if err != nil {
		// A commit with no acknowledgement must remain available for lookup.
		var uncertain *sqlite.CommitError
		if !errors.As(err, &uncertain) {
			s.finishFailedUpload(pending)
		}
		return nil, nil, err
	}
	items, err := s.SettleUpload(ctx, owner, pending.ID, receipt)
	if err != nil {
		return nil, nil, fault.New(503, "upload_unconfirmed", "素材已保存，项目元数据仍待确认")
	}
	return items, pending.Plans, nil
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
