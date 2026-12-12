package video

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

const nativeRenderPath = "go-galgame-render-v1:"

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
			return matchOutcome(value, outcome)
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
	return j.record(ctx, job, outcome, nil)
}

func (j *Jobs) record(ctx context.Context, job LocalJob, outcome RenderOutcome, artifact *Artifact) (LocalJob, error) {
	if err := validateRenderOutcome(outcome, job); err != nil {
		return job, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	current, err := j.Get(ctx, job.Owner, job.ID)
	if err == nil {
		if current.Project != job.Project || current.Binding != job.Binding {
			return job, renderUnavailable()
		}
		if current.Outcome != nil {
			if err := matchOutcome(*current.Outcome, outcome); err != nil {
				return job, err
			}
			if current.Released {
				return current, nil
			}
		}
	} else {
		// A database outage must not discard a known engine acknowledgement.
		var public *fault.Error
		if errors.As(err, &public) {
			return job, err
		}
	}
	dir, err := j.folder(job.Owner, job.ID, true)
	if err != nil {
		return job, err
	}
	if artifact == nil && outcome.Media != nil && current.Outcome == nil {
		if err := verifySealedMovie(ctx, dir, *outcome.Media); err != nil {
			return job, err
		}
	}
	if err := writeRenderOutcome(ctx, dir, job, outcome, artifact); err != nil {
		return job, err
	}
	if err := j.apply(ctx, job, outcome); err != nil {
		return job, err
	}
	return j.Get(ctx, job.Owner, job.ID)
}

func (j *Jobs) Seal(ctx context.Context, job LocalJob, artifact *Artifact, filename string) (LocalJob, error) {
	if artifact == nil || artifact.File == nil {
		return job, renderUnavailable()
	}
	outcome := RenderOutcome{Schema: 1, Owner: job.Owner, ID: job.ID, Project: job.Project, Binding: job.Binding, Status: "completed", Media: &SealedMedia{
		Filename: filename, MIME: artifact.MIME, Bytes: artifact.Bytes, SHA: artifact.SHA, Width: artifact.Width, Height: artifact.Height, Duration: artifact.Duration,
	}}
	return j.record(ctx, job, outcome, artifact)
}

func (j *Jobs) OpenOutput(ctx context.Context, job LocalJob) (*os.File, error) {
	if job.Outcome == nil || job.Outcome.Status != "completed" || job.Outcome.Media == nil || job.Released {
		return nil, renderUnavailable()
	}
	dir, err := j.folder(job.Owner, job.ID, false)
	if err != nil {
		return nil, err
	}
	return openSealedMovie(ctx, dir, *job.Outcome.Media)
}

// Only a pending SQL projection needs the staged movie rechecked. A missing
// receipt is for the caller to interpret, never a reason to render again.
func (j *Jobs) projectReceipt(ctx context.Context, job LocalJob) (bool, error) {
	dir, err := j.folder(job.Owner, job.ID, false)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	receipt, err := readRenderOutcome(dir, job)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if receipt.Media != nil && job.Outcome == nil {
		if err := verifySealedMovie(ctx, dir, *receipt.Media); err != nil {
			return false, err
		}
	}
	if err := j.apply(ctx, job, *receipt); err != nil {
		return false, err
	}
	return true, nil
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
		if projected, err := j.projectReceipt(ctx, job); err != nil {
			return err
		} else if projected {
			continue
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
	projected, err := j.projectReceipt(ctx, job)
	if err != nil {
		return job, err
	}
	if !projected {
		recovered, err := j.recoverEngineResult(ctx, job)
		if err != nil || !recovered {
			return job, err
		}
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
	if err := matchOutcome(*current.Outcome, *job.Outcome); err != nil {
		return renderUnavailable()
	}
	if _, err := j.db.ExecContext(ctx, "UPDATE galgame_export_jobs SET released=1,assertion='',input_assertion='',payload='{}' WHERE owner_user_id=? AND id=? AND request_path=? AND fingerprint=? AND media IS NOT NULL", job.Owner, job.ID, nativeRenderPath+job.ID, job.Binding); err != nil {
		return err
	}
	return j.releaseFiles(job)
}
