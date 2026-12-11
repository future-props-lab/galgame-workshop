package video

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

const nativeRenderPath = "go-galgame-render-v1:"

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
type LocalJob struct {
	Owner, ID, Project, Binding, Status, Phase string
	Progress                                   int
	Released                                   bool
	Outcome                                    *RenderOutcome
}
type Jobs struct {
	db   *sql.DB
	root string
	mu   sync.Mutex
}

func NewJobs(db *sql.DB, root string) (*Jobs, error) {
	if db == nil {
		return nil, renderUnavailable()
	}
	if _, err := privatefile.CheckRoot(root); err != nil {
		return nil, err
	}
	if _, err := db.Exec("SELECT 1 FROM galgame_export_jobs LIMIT 0"); err != nil {
		return nil, err
	}
	return &Jobs{db: db, root: root}, nil
}
func jobTime() string {
	return time.Now().UTC().Truncate(time.Microsecond).Format("2006-01-02 15:04:05.000000")
}
func jobScope(owner, id, project, binding string) bool {
	a, e := uuid.Parse(id)
	p, pe := uuid.Parse(project)
	return owner != "" && owner != "." && owner != ".." && !strings.ContainsAny(owner, "/\\\x00") && e == nil && a.String() == id && pe == nil && p.String() == project && validOutputSHA(binding)
}
func (j *Jobs) folder(owner, id string, create bool) (string, error) {
	if owner == "" || owner == "." || owner == ".." || strings.ContainsAny(owner, "/\\\x00") {
		return "", renderUnavailable()
	}
	u, err := uuid.Parse(id)
	if err != nil || u.String() != id {
		return "", renderUnavailable()
	}
	relative := filepath.Join("native-galgame-output", owner, id)
	root, err := os.OpenRoot(j.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if create {
		if err := root.MkdirAll(relative, 0700); err != nil {
			return "", err
		}
	}
	path := filepath.Join(j.root, relative)
	if _, err := os.Lstat(path); err != nil {
		return "", err
	}
	if _, err := privatefile.CheckRoot(path); err != nil {
		return "", err
	}
	return path, nil
}
func (j *Jobs) Get(ctx context.Context, owner, id string) (LocalJob, error) {
	var job LocalJob
	var path string
	var media sql.NullString
	err := j.db.QueryRowContext(ctx, "SELECT owner_user_id,id,project_id,request_path,fingerprint,status,phase,progress,released,media FROM galgame_export_jobs WHERE owner_user_id=? AND id=?", owner, id).Scan(&job.Owner, &job.ID, &job.Project, &path, &job.Binding, &job.Status, &job.Phase, &job.Progress, &job.Released, &media)
	if err == sql.ErrNoRows {
		return job, fault.New(404, "not_found", "本地视频渲染任务不存在")
	}
	if err != nil {
		return job, err
	}
	if path != nativeRenderPath+id || !jobScope(owner, id, job.Project, job.Binding) {
		return job, fault.New(503, "render_job_scope_unverified", "遗留渲染任务范围尚待核对，未重新执行")
	}
	if media.Valid {
		var outcome RenderOutcome
		if json.Unmarshal([]byte(media.String), &outcome) != nil || validateRenderOutcome(outcome, job) != nil {
			return job, renderUnavailable()
		}
		job.Outcome = &outcome
	}
	return job, nil
}
func (j *Jobs) Admit(ctx context.Context, owner, id, project, binding string, payload json.RawMessage) (LocalJob, error) {
	if !jobScope(owner, id, project, binding) || !json.Valid(payload) {
		return LocalJob{}, renderUnavailable()
	}
	err := sqlite.Transaction(ctx, j.db, func(tx *sql.Tx) error {
		var existingProject, path, fp string
		err := tx.QueryRowContext(ctx, "SELECT project_id,request_path,fingerprint FROM galgame_export_jobs WHERE owner_user_id=? AND id=?", owner, id).Scan(&existingProject, &path, &fp)
		if err == nil {
			if existingProject != project || path != nativeRenderPath+id || fp != binding {
				return fault.New(409, "render_job_conflict", "本地渲染任务已绑定其他输入")
			}
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO galgame_export_jobs(owner_user_id,id,project_id,request_path,fingerprint,assertion,input_assertion,payload,status,phase,progress,rendered_ms,cancel_requested,released,created_at) VALUES(?,?,?,?,?,'go-render-v1','',?,'queued','queued',0,0,0,0,?)", owner, id, project, nativeRenderPath+id, binding, string(payload), jobTime())
		return err
	})
	if err != nil {
		return LocalJob{}, err
	}
	return j.Get(ctx, owner, id)
}
func (j *Jobs) Claim(ctx context.Context, job LocalJob) (LocalJob, error) {
	result, err := j.db.ExecContext(ctx, "UPDATE galgame_export_jobs SET status='running',phase='rendering' WHERE owner_user_id=? AND id=? AND request_path=? AND fingerprint=? AND status='queued' AND released=0", job.Owner, job.ID, nativeRenderPath+job.ID, job.Binding)
	if err != nil {
		return job, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return job, err
	}
	if count != 1 {
		return job, fault.New(409, "render_job_already_claimed", "本地渲染任务已被领取，未重复启动")
	}
	return j.Get(ctx, job.Owner, job.ID)
}
func validateRenderOutcome(outcome RenderOutcome, job LocalJob) error {
	if outcome.Schema != 1 || outcome.Owner != job.Owner || outcome.ID != job.ID || outcome.Project != job.Project || outcome.Binding != job.Binding {
		return renderUnavailable()
	}
	switch outcome.Status {
	case "completed":
		m := outcome.Media
		if m == nil || outcome.Error != nil || m.Filename == "" || filepath.Base(m.Filename) != m.Filename || strings.ContainsAny(m.Filename, "\\/\x00") || m.MIME != "video/mp4" || m.Bytes < 1 || m.Bytes > 8<<30 || !validOutputSHA(m.SHA) || m.Width < 1 || m.Height < 1 || m.Duration < 0 {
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
func readRenderOutcome(path string) (RenderOutcome, error) {
	var out RenderOutcome
	raw, err := privatefile.Read(path, 128<<10)
	if err != nil {
		return out, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out) != nil || decoder.Decode(new(any)) != io.EOF {
		return out, renderUnavailable()
	}
	return out, nil
}
func (j *Jobs) apply(ctx context.Context, job LocalJob, outcome RenderOutcome) error {
	if err := validateRenderOutcome(outcome, job); err != nil {
		return err
	}
	raw, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	return sqlite.Transaction(ctx, j.db, func(tx *sql.Tx) error {
		var currentPath, binding, status, project string
		var prior sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT request_path,fingerprint,status,media,project_id FROM galgame_export_jobs WHERE owner_user_id=? AND id=?", job.Owner, job.ID).Scan(&currentPath, &binding, &status, &prior, &project); err != nil {
			return err
		}
		if currentPath != nativeRenderPath+job.ID || binding != job.Binding || project != job.Project {
			return renderUnavailable()
		}
		if prior.Valid {
			var value RenderOutcome
			if json.Unmarshal([]byte(prior.String), &value) != nil {
				return renderUnavailable()
			}
			previous, _ := json.Marshal(value)
			if !bytes.Equal(previous, raw) {
				return fault.New(409, "render_outcome_conflict", "本地渲染任务已有不同结果")
			}
			return nil
		}
		if status != "queued" && status != "running" {
			return renderUnavailable()
		}
		progress, rendered := 0, int64(0)
		if outcome.Status == "completed" {
			progress, rendered = 100, outcome.Media.Duration
		}
		_, err := tx.ExecContext(ctx, "UPDATE galgame_export_jobs SET status=?,phase=?,progress=?,rendered_ms=?,media=?,error=?,assertion='',input_assertion='' WHERE owner_user_id=? AND id=?", outcome.Status, outcome.Status, progress, rendered, string(raw), outcome.Error, job.Owner, job.ID)
		return err
	})
}
func (j *Jobs) Record(ctx context.Context, job LocalJob, outcome RenderOutcome) (LocalJob, error) {
	if err := validateRenderOutcome(outcome, job); err != nil {
		return job, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if current, err := j.Get(ctx, job.Owner, job.ID); err == nil {
		if current.Project != job.Project || current.Binding != job.Binding {
			return job, renderUnavailable()
		}
		if current.Outcome != nil {
			a, _ := json.Marshal(current.Outcome)
			b, _ := json.Marshal(outcome)
			if !bytes.Equal(a, b) {
				return job, fault.New(409, "render_outcome_conflict", "本地渲染任务已有不同结果")
			}
		}
	} else {
		var public *fault.Error
		if errors.As(err, &public) {
			return job, err
		}
	}
	dir, err := j.folder(job.Owner, job.ID, true)
	if err != nil {
		return job, err
	}
	path := filepath.Join(dir, "result.json")
	prior, err := readRenderOutcome(path)
	if err == nil {
		a, _ := json.Marshal(prior)
		b, _ := json.Marshal(outcome)
		if !bytes.Equal(a, b) {
			return job, fault.New(409, "render_outcome_conflict", "本地渲染任务已有不同结果")
		}
	} else if !os.IsNotExist(err) {
		return job, err
	} else {
		if err := privatefile.JSON(path, outcome); err != nil {
			return job, err
		}
	}
	if err := j.apply(ctx, job, outcome); err != nil {
		return job, err
	}
	return j.Get(ctx, job.Owner, job.ID)
}
func (j *Jobs) Seal(ctx context.Context, job LocalJob, artifact *Artifact, filename string) (LocalJob, error) {
	if artifact == nil || artifact.MIME != "video/mp4" {
		return job, renderUnavailable()
	}
	dir, err := j.folder(job.Owner, job.ID, true)
	if err != nil {
		return job, err
	}
	target := filepath.Join(dir, "output.mp4")
	if err := ctx.Err(); err != nil {
		return job, err
	}
	info, err := artifact.File.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != artifact.Bytes {
		return job, renderUnavailable()
	}
	// Both private folders belong to this installation's data volume. A hard
	// link atomically preserves the already verified output without requiring
	// another full movie's worth of free space or replacing an older result.
	sourcePath := filepath.Join(artifact.directory, "output.mp4")
	sourceInfo, err := os.Lstat(sourcePath)
	if err != nil || !sourceInfo.Mode().IsRegular() || !os.SameFile(info, sourceInfo) {
		return job, renderUnavailable()
	}
	existing, statError := os.Lstat(target)
	if statError == nil {
		if !existing.Mode().IsRegular() || !os.SameFile(info, existing) {
			return job, fault.New(503, "render_output_unconfirmed", "本地成片已有待核对原件，未覆盖")
		}
	} else if !os.IsNotExist(statError) {
		return job, statError
	} else {
		if err := os.Link(sourcePath, target); err != nil {
			return job, err
		}
	}
	linked, err := os.Lstat(target)
	if err != nil || !linked.Mode().IsRegular() || !os.SameFile(info, linked) {
		_ = os.Remove(target)
		return job, renderUnavailable()
	}
	d, err := os.Open(dir)
	if err != nil {
		return job, err
	}
	err = d.Sync()
	d.Close()
	if err != nil {
		return job, err
	}
	// The immutable acknowledgement survives a later SQL failure. The known
	// renderer output is never recreated by polling the source task again.
	outcome := RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: "completed", Media: &SealedMedia{Filename: filename, MIME: "video/mp4", Bytes: artifact.Bytes, SHA: artifact.SHA, Width: artifact.Width, Height: artifact.Height, Duration: artifact.Duration}}
	return j.Record(ctx, job, outcome)
}
func (j *Jobs) OpenOutput(ctx context.Context, job LocalJob) (*os.File, error) {
	if job.Outcome == nil || job.Outcome.Status != "completed" || job.Outcome.Media == nil || job.Released {
		return nil, renderUnavailable()
	}
	dir, err := j.folder(job.Owner, job.ID, false)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile("output.mp4", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != job.Outcome.Media.Bytes {
		file.Close()
		return nil, renderUnavailable()
	}
	hash := sha256.New()
	if _, err := io.CopyBuffer(hash, renderContextReader{ctx, file}, make([]byte, 128<<10)); err != nil {
		file.Close()
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != job.Outcome.Media.SHA {
		file.Close()
		return nil, renderUnavailable()
	}
	if _, err := file.Seek(0, 0); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
func (j *Jobs) RecoverExclusive(ctx context.Context) error {
	rows, err := j.db.QueryContext(ctx, "SELECT owner_user_id,id FROM galgame_export_jobs WHERE substr(request_path,1,?)=? AND released=0", len(nativeRenderPath), nativeRenderPath)
	if err != nil {
		return err
	}
	var ids [][2]string
	for rows.Next() {
		var row [2]string
		if err := rows.Scan(&row[0], &row[1]); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, row)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		job, err := j.Get(ctx, id[0], id[1])
		if err != nil {
			return err
		}
		dir, err := j.folder(job.Owner, job.ID, false)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			receipt, e := readRenderOutcome(filepath.Join(dir, "result.json"))
			if e == nil {
				if err := j.apply(ctx, job, receipt); err != nil {
					return err
				}
				continue
			}
			if !os.IsNotExist(e) {
				return e
			}
		}
		if job.Outcome != nil {
			if _, err := j.Record(ctx, job, *job.Outcome); err != nil {
				return err
			}
			continue
		}
		if recovered, err := j.recoverEngineResult(ctx, job); err != nil {
			return err
		} else if recovered {
			continue
		}
		if job.Status == "running" {
			message := "本地渲染在收到结果前中断，请重新发起导出"
			outcome := RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: "interrupted", Error: &message}
			if _, err := j.Record(ctx, job, outcome); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reconcile projects only an already recorded acknowledgement. It never
// starts an engine or treats a missing acknowledgement as permission to retry.
func (j *Jobs) Reconcile(ctx context.Context, owner, id string) (LocalJob, error) {
	job, err := j.Get(ctx, owner, id)
	if err != nil {
		return job, err
	}
	if job.Released {
		return job, nil
	}
	dir, err := j.folder(owner, id, false)
	if os.IsNotExist(err) {
		return job, nil
	}
	if err != nil {
		return job, err
	}
	receipt, err := readRenderOutcome(filepath.Join(dir, "result.json"))
	if os.IsNotExist(err) {
		if recovered, e := j.recoverEngineResult(ctx, job); e != nil {
			return job, e
		} else if recovered {
			return j.Get(ctx, owner, id)
		}
		return job, nil
	}
	if err != nil {
		return job, err
	}
	if err := j.apply(ctx, job, receipt); err != nil {
		return job, err
	}
	return j.Get(ctx, owner, id)
}
func (j *Jobs) Release(ctx context.Context, job LocalJob) error {
	if job.Outcome == nil {
		return renderUnavailable()
	}
	current, err := j.Get(ctx, job.Owner, job.ID)
	if err != nil {
		return err
	}
	if current.Project != job.Project || current.Binding != job.Binding || current.Outcome == nil {
		return renderUnavailable()
	}
	a, _ := json.Marshal(current.Outcome)
	b, _ := json.Marshal(job.Outcome)
	if !bytes.Equal(a, b) {
		return renderUnavailable()
	}
	if _, err := j.db.ExecContext(ctx, "UPDATE galgame_export_jobs SET released=1,assertion='',input_assertion='',payload='{}' WHERE owner_user_id=? AND id=? AND request_path=? AND fingerprint=? AND media IS NOT NULL", job.Owner, job.ID, nativeRenderPath+job.ID, job.Binding); err != nil {
		return err
	}
	dir, err := j.folder(job.Owner, job.ID, false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove("output.mp4")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return root.RemoveAll("work")
}
