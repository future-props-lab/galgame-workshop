package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/snapshot"
	"github.com/google/uuid"
)

type SnapshotWarning struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}
type SnapshotImport struct {
	Project  Project           `json:"project"`
	Warnings []SnapshotWarning `json:"warnings"`
}
type snapshotImportMetadata struct {
	ID         string          `json:"asset_id"`
	Category   string          `json:"category"`
	Path       string          `json:"virtual_path"`
	Policy     string          `json:"packaging_policy"`
	SHA        *string         `json:"checksum_sha256"`
	Width      *int64          `json:"width"`
	Height     *int64          `json:"height"`
	Duration   *int64          `json:"duration_ms"`
	Transcript *string         `json:"transcript"`
	Language   *string         `json:"transcript_language"`
	Status     string          `json:"transcript_status"`
	Source     *string         `json:"transcript_source"`
	Revision   int64           `json:"transcript_revision"`
	Segments   json.RawMessage `json:"transcript_segments"`
}
type snapshotImportSettings struct {
	Model       *string `json:"asr_model_id"`
	Language    string  `json:"default_language"`
	Concurrency int     `json:"concurrency"`
}
type snapshotImportResult struct {
	Public   SnapshotImport           `json:"public"`
	Document json.RawMessage          `json:"document"`
	Assets   []snapshotImportMetadata `json:"assets"`
	Settings snapshotImportSettings   `json:"settings"`
}
type snapshotImportBatch struct {
	Key          assets.ArchiveKey
	Owner, State string
	Manifest     sql.NullString
	Result       json.RawMessage
}

func snapshotPending() error {
	return fault.New(503, "snapshot_import_pending", "项目工程包尚待结算，未创建不完整项目")
}
func readSnapshotBatch(ctx context.Context, q query, owner, id string) (snapshotImportBatch, error) {
	var b snapshotImportBatch
	var result sql.NullString
	err := q.QueryRowContext(ctx, "SELECT owner_user_id,batch_id,source_sha256,manifest_sha256,result,state FROM galgame_snapshot_import_batches WHERE owner_user_id=? AND batch_id=?", owner, id).Scan(&b.Owner, &b.Key.BatchID, &b.Key.SourceSHA, &b.Manifest, &result, &b.State)
	if result.Valid {
		b.Result = json.RawMessage(result.String)
	}
	return b, err
}
func (s *Store) reserveSnapshot(ctx context.Context, owner, digest string) (snapshotImportBatch, bool, error) {
	var out snapshotImportBatch
	previous := false
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, "SELECT batch_id FROM galgame_snapshot_import_batches WHERE owner_user_id=? AND source_sha256=? AND state IN ('staging','commit') ORDER BY updated_at,batch_id LIMIT 1", owner, digest).Scan(&id)
		if err == nil {
			var e error
			out, e = readSnapshotBatch(ctx, tx, owner, id)
			previous = true
			return e
		}
		if err != sql.ErrNoRows {
			return err
		}
		out = snapshotImportBatch{Owner: owner, Key: assets.ArchiveKey{BatchID: strings.ReplaceAll(uuid.NewString(), "-", ""), SourceSHA: digest}, State: "staging"}
		_, err = tx.ExecContext(ctx, "INSERT INTO galgame_snapshot_import_batches(owner_user_id,batch_id,source_sha256,state,updated_at) VALUES(?,?,?,'staging',?)", owner, out.Key.BatchID, digest, now())
		return err
	})
	return out, previous, err
}

// ImportSnapshot records a source decision before originals are published, then
// creates the whole business project in a single transaction after publication.
// The caller owns the isolated staging directory for this import.
func (s *Store) ImportSnapshot(ctx context.Context, owner, digest string, archive *projectarchive.Archive, staging string, resolve func(context.Context, any) (*string, error), authorize func(context.Context) error) (out SnapshotImport, err error) {
	if owner == "" || archive == nil || staging == "" || resolve == nil || authorize == nil || !validSnapshotSHA(digest) {
		return out, fault.New(422, "invalid_project_snapshot", "项目快照导入范围无效")
	}
	values, err := snapshot.Validate(archive.Project, archive.Manifest)
	if err != nil {
		return out, err
	}
	if err := authorize(ctx); err != nil {
		return out, err
	}
	batch, previous, err := s.reserveSnapshot(ctx, owner, digest)
	if err != nil {
		return out, err
	}
	if previous {
		if batch.State == "staging" {
			return out, snapshotPending()
		}
		return s.deliverSnapshot(ctx, owner, batch.Key.BatchID)
	}
	committing := false
	defer func() {
		if err == nil || committing {
			return
		}
		// Only a known pre-decision failure may release staged originals. A
		// failed SQL COMMIT remains for read-only recovery of the durable state.
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, e := s.db.ExecContext(cleanup, "UPDATE galgame_snapshot_import_batches SET state='abort',updated_at=? WHERE owner_user_id=? AND batch_id=? AND state='staging'", now(), owner, batch.Key.BatchID); e == nil {
			_, _ = s.deliverSnapshot(cleanup, owner, batch.Key.BatchID)
		}
	}()
	model, err := resolve(ctx, values.ModelReference)
	if err != nil {
		return out, err
	}
	identities := map[string]string{}
	required := map[string]bool{}
	for _, id := range fileIDs(document.Document{Value: values.Document}) {
		required[id] = true
	}
	manifest := assets.GalgameArchiveManifest{ProjectID: snapshotProjectID(batch.Key.BatchID), Files: []assets.ArchiveFileKey{}, StoryOrdinals: []int{}}
	result := snapshotImportResult{Assets: []snapshotImportMetadata{}, Settings: snapshotImportSettings{Model: model, Language: values.Language, Concurrency: values.Concurrency}}
	for ordinal, record := range values.Assets {
		source := record["id"].(string)
		member, ok := archive.Asset(source)
		if !ok {
			return out, fault.New(422, "invalid_project_snapshot", "项目快照缺少素材")
		}
		mime, valid := record["mime_type"].(string)
		if !valid {
			return out, fault.New(422, "invalid_project_snapshot", "项目快照素材类型描述无效")
		}
		d := assets.SnapshotArchiveDescription{ArchiveDescription: assets.ArchiveDescription{Filename: record["original_filename"].(string), MIME: mime, Bytes: member.Bytes, SHA: member.SHA}, DisplayName: record["display_name"].(string)}
		file, e := archive.StageAsset(ctx, staging, source)
		if e != nil {
			return out, e
		}
		staged, e := s.files.StageGalgameArchive(ctx, owner, batch.Key, ordinal, d, file, authorize)
		projectarchive.Discard(file)
		if e != nil {
			return out, e
		}
		if staged.Kind != record["media_kind"] || staged.ByteSize != member.Bytes || staged.OriginalFilename != d.Filename || staged.DisplayName != d.DisplayName {
			return out, fault.New(422, "invalid_project_snapshot", "项目快照素材类型或名称不符")
		}
		identities[source] = staged.ID
		fp, e := d.Fingerprint()
		if e != nil {
			return out, e
		}
		manifest.Files = append(manifest.Files, assets.ArchiveFileKey{Ordinal: ordinal, DescriptorSHA: fp})
		if required[source] {
			manifest.StoryOrdinals = append(manifest.StoryOrdinals, ordinal)
		}
		raw, e := json.Marshal(record)
		if e != nil {
			return out, e
		}
		var metadata snapshotImportMetadata
		if json.Unmarshal(raw, &metadata) != nil {
			return out, snapshotPending()
		}
		metadata.ID = staged.ID
		result.Assets = append(result.Assets, metadata)
	}
	doc, err := values.WithFiles(identities)
	if err != nil {
		return out, err
	}
	result.Document, err = doc.JSON()
	if err != nil {
		return out, err
	}
	if _, err := s.files.SealGalgameArchive(ctx, owner, batch.Key, manifest); err != nil {
		return out, err
	}
	fp, err := manifest.Fingerprint()
	if err != nil {
		return out, err
	}
	stamp := timestamp(now())
	result.Public = SnapshotImport{Project: Project{ID: manifest.ProjectID, Title: values.Title, Status: values.Status, CreatedAt: stamp, UpdatedAt: stamp}, Warnings: []SnapshotWarning{}}
	if snapshot.HasModelHint(values.ModelReference) && model == nil {
		result.Public.Warnings = append(result.Public.Warnings, SnapshotWarning{Code: "model_binding_unavailable", Field: "asset_settings.model_id", Message: "原语音识别模型在当前账号中不可用，请重新选择。"})
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return out, err
	}
	if err := authorize(ctx); err != nil {
		return out, err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		// The writer may have waited behind another transaction. Recheck before
		// recording the durable decision that recovery must finish unconditionally.
		if err := authorize(ctx); err != nil {
			return err
		}
		written, e := tx.ExecContext(ctx, "UPDATE galgame_snapshot_import_batches SET state='commit',manifest_sha256=?,result=?,updated_at=? WHERE owner_user_id=? AND batch_id=? AND source_sha256=? AND state='staging'", fp, string(raw), now(), owner, batch.Key.BatchID, digest)
		if e != nil {
			return e
		}
		n, e := written.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return snapshotPending()
		}
		return nil
	})
	var uncertain *sqlite.CommitError
	if errors.As(err, &uncertain) {
		committing = true
		return out, snapshotPending()
	}
	if err != nil {
		return out, err
	}
	committing = true
	return s.deliverSnapshot(ctx, owner, batch.Key.BatchID)
}
func validSnapshotSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
func snapshotProjectID(batch string) string {
	id, err := uuid.Parse(batch)
	if err != nil {
		return ""
	}
	return id.String()
}

func (s *Store) deliverSnapshot(ctx context.Context, owner, id string) (SnapshotImport, error) {
	batch, err := readSnapshotBatch(ctx, s.db, owner, id)
	if err != nil {
		return SnapshotImport{}, err
	}
	if batch.State == "discarded" {
		return SnapshotImport{}, nil
	}
	if batch.State != "abort" && batch.State != "commit" && batch.State != "published" {
		return SnapshotImport{}, snapshotPending()
	}
	var result snapshotImportResult
	if batch.State != "abort" {
		if !batch.Manifest.Valid || !validSnapshotSHA(batch.Manifest.String) || json.Unmarshal(batch.Result, &result) != nil || result.Public.Project.ID != snapshotProjectID(id) || result.Public.Project.Revision != 0 || result.Public.Project.IsOfficial || result.Public.Project.Title == "" || result.Assets == nil || result.Public.Warnings == nil {
			return SnapshotImport{}, snapshotPending()
		}
		if _, err := document.Normalize(result.Document); err != nil {
			return SnapshotImport{}, snapshotPending()
		}
		if result.Settings.Concurrency < 1 || result.Settings.Concurrency > 8 || result.Settings.Language != "auto" && result.Settings.Language != "zh" && result.Settings.Language != "ja" {
			return SnapshotImport{}, snapshotPending()
		}
	}
	if batch.State == "published" {
		return result.Public, nil
	}
	if batch.State == "commit" {
		if err := s.validateSnapshotDecision(ctx, batch, result); err != nil {
			return SnapshotImport{}, snapshotPending()
		}
	}
	if _, err := s.files.SettleGalgameArchive(ctx, owner, batch.Key, batch.State == "commit", batch.Manifest.String); err != nil {
		return SnapshotImport{}, snapshotPending()
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		current, e := readSnapshotBatch(ctx, tx, owner, id)
		if e != nil {
			return e
		}
		if current.State == "published" || current.State == "discarded" {
			return nil
		}
		if current.State != batch.State || string(current.Result) != string(batch.Result) || current.Manifest != batch.Manifest {
			return snapshotPending()
		}
		if batch.State == "abort" {
			_, e := tx.ExecContext(ctx, "UPDATE galgame_snapshot_import_batches SET state='discarded',updated_at=? WHERE owner_user_id=? AND batch_id=?", now(), owner, id)
			return e
		}
		p := result.Public.Project
		stamp := now()
		if p.Status != "draft" && p.Status != "completed" {
			return snapshotPending()
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO galgame_workshop_projects(id,owner_user_id,title,status,revision,is_official,created_at,updated_at) VALUES(?,?,?,?,0,0,?,?)", p.ID, owner, p.Title, p.Status, p.CreatedAt, p.UpdatedAt); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO galgame_story_documents(project_id,document,revision,updated_at) VALUES(?,?,0,?)", p.ID, string(result.Document), stamp); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "INSERT INTO galgame_asset_settings(project_id,asr_model_id,default_language,concurrency,revision,updated_at) VALUES(?,?,?,?,0,?)", p.ID, result.Settings.Model, result.Settings.Language, result.Settings.Concurrency, stamp); e != nil {
			return e
		}
		seen := map[string]bool{}
		for _, m := range result.Assets {
			if m.ID == "" || seen[m.ID] || !json.Valid(m.Segments) {
				return snapshotPending()
			}
			seen[m.ID] = true
			if _, e := tx.ExecContext(ctx, "INSERT INTO galgame_asset_metadata(asset_id,project_id,category,virtual_path,packaging_policy,checksum_sha256,width,height,duration_ms,transcript,transcript_language,transcript_status,transcript_source,transcript_revision,transcript_segments,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", m.ID, p.ID, m.Category, m.Path, m.Policy, m.SHA, m.Width, m.Height, m.Duration, m.Transcript, m.Language, m.Status, m.Source, m.Revision, string(m.Segments), stamp); e != nil {
				return e
			}
		}
		doc, e := document.Normalize(result.Document)
		if e != nil {
			return e
		}
		if e := syncFiles(ctx, tx, p.ID, fileIDs(doc)); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "UPDATE galgame_snapshot_import_batches SET state='published',updated_at=? WHERE owner_user_id=? AND batch_id=?", stamp, owner, id)
		return e
	})
	if err != nil {
		return SnapshotImport{}, snapshotPending()
	}
	return result.Public, nil
}

func (s *Store) validateSnapshotDecision(ctx context.Context, batch snapshotImportBatch, result snapshotImportResult) error {
	view, err := s.files.InspectGalgameArchive(ctx, batch.Owner, batch.Key, batch.Manifest.String)
	if err != nil {
		return err
	}
	if view.Manifest.ProjectID != result.Public.Project.ID || len(view.Files) != len(result.Assets) {
		return snapshotPending()
	}
	metadata := map[string]snapshotImportMetadata{}
	for _, m := range result.Assets {
		if _, exists := metadata[m.ID]; exists {
			return snapshotPending()
		}
		metadata[m.ID] = m
	}
	records := []any{}
	manifest := projectarchive.Manifest{Assets: []projectarchive.Asset{}}
	expectedStory := map[string]bool{}
	for _, ordinal := range view.Manifest.StoryOrdinals {
		expectedStory[view.Files[ordinal].ID] = true
	}
	for _, file := range view.Files {
		m, exists := metadata[file.ID]
		if !exists {
			return snapshotPending()
		}
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		var record map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if decoder.Decode(&record) != nil {
			return snapshotPending()
		}
		record["id"], record["original_filename"], record["display_name"] = file.ID, file.OriginalFilename, file.DisplayName
		record["media_kind"], record["mime_type"], record["byte_size"] = file.Kind, file.MIMEType, file.ByteSize
		records = append(records, record)
		manifest.Assets = append(manifest.Assets, projectarchive.Asset{ID: file.ID, Bytes: file.ByteSize})
	}
	value := map[string]any{"schema_version": 1, "project": map[string]any{"title": result.Public.Project.Title, "status": result.Public.Project.Status}, "story": result.Document, "assets": records, "asset_settings": map[string]any{"default_language": result.Settings.Language, "concurrency": result.Settings.Concurrency}}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	values, err := snapshot.Validate(raw, manifest)
	if err != nil {
		return err
	}
	ids := fileIDs(document.Document{Value: values.Document})
	if len(ids) != len(expectedStory) {
		return snapshotPending()
	}
	for _, id := range ids {
		if !expectedStory[id] {
			return snapshotPending()
		}
	}
	return nil
}

// RecoverSnapshotsExclusive runs under the app lifecycle lock. Only source
// staging rows become known aborts; a durable commit is always completed.
func (s *Store) RecoverSnapshotsExclusive(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE galgame_snapshot_import_batches SET state='abort',updated_at=? WHERE state='staging'", now()); err != nil {
		return err
	}
	return s.ResumeSnapshots(ctx)
}
func (s *Store) ResumeSnapshots(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "SELECT owner_user_id,batch_id FROM galgame_snapshot_import_batches WHERE state IN ('commit','abort') ORDER BY updated_at,batch_id LIMIT 50")
	if err != nil {
		return err
	}
	var pending [][2]string
	for rows.Next() {
		var value [2]string
		if err := rows.Scan(&value[0], &value[1]); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, value)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var first error
	for _, item := range pending {
		if _, err := s.deliverSnapshot(ctx, item[0], item[1]); err != nil {
			if first == nil {
				first = err
			}
			_, _ = s.db.ExecContext(ctx, "UPDATE galgame_snapshot_import_batches SET updated_at=? WHERE owner_user_id=? AND batch_id=? AND state IN ('commit','abort')", now(), item[0], item[1])
		}
	}
	return first
}
func (s *Store) RunSnapshots(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.ResumeSnapshots(ctx)
		}
	}
}
