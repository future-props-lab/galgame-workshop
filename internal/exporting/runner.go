// Package exporting coordinates owned local video work and exact publication.
// Pixel execution never controls accounts, business state or retry decisions.
package exporting

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

type Renderer interface {
	Render(context.Context, string, video.RenderRequest, func(int) error) (*video.Artifact, error)
}
type Runner struct {
	Business  *storage.Store
	Jobs      *video.Jobs
	Renderer  Renderer
	Authority apphost.Authority
	Tools     mediatools.Tools
}

func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = r.ProcessOnce(ctx)
		}
	}
}
func (r *Runner) ProcessOnce(ctx context.Context) error {
	rows, err := r.Business.VideoSelections(ctx)
	if err != nil {
		return err
	}
	var group sync.WaitGroup
	var mu sync.Mutex
	var result error
	for _, row := range rows {
		group.Go(func() {
			if err := r.Process(ctx, row.Owner, row.ID); err != nil {
				mu.Lock()
				result = errors.Join(result, err)
				mu.Unlock()
			}
		})
	}
	group.Wait()
	return result
}
func absent(err error) bool {
	var public *fault.Error
	return errors.As(err, &public) && public.Status == 404
}
func (r *Runner) Process(ctx context.Context, owner, id string) (resultErr error) {
	defer func() {
		if resultErr == nil || ctx.Err() != nil {
			return
		}
		message := "导出结果尚待核对，未重复执行原任务"
		var public *fault.Error
		if errors.As(resultErr, &public) && (public.Status == 401 || public.Status == 403) {
			message = "导出任务授权已结束，请重新连接后核对原任务"
		}
		note, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = r.Business.NoteVideo(note, owner, id, message)
	}()
	work, err := r.Business.ClaimVideo(ctx, owner, id)
	if err != nil {
		return err
	}
	binding, err := work.Binding()
	if err != nil {
		return err
	}
	authorize := func(ctx context.Context) error {
		return work.Intent.Authorization.Refresh(ctx, r.Authority, work.Token)
	}
	job, err := r.Jobs.Reconcile(ctx, owner, id)
	if absent(err) {
		if slices.Contains([]string{"completed", "failed", "cancelled"}, work.Task.Status) {
			return r.Business.ForgetVideo(ctx, owner, id)
		}
		if err := authorize(ctx); err != nil {
			return err
		}
		payload, marshalError := json.Marshal(map[string]any{"plan": work.Intent.Plan, "originals": work.Intent.Originals, "filename": work.Intent.Filename})
		if marshalError != nil {
			return marshalError
		}
		job, err = r.Jobs.Admit(ctx, owner, id, work.Task.Project, binding, payload)
	}
	if err != nil {
		return err
	}
	if job.Binding != binding || job.Project != work.Task.Project {
		return fault.New(503, "render_job_conflict", "视频执行结果与冻结任务不符")
	}
	if slices.Contains([]string{"completed", "failed", "cancelled"}, work.Task.Status) {
		if job.Outcome == nil {
			return fault.New(503, "render_outcome_pending", "本地视频结果尚待核对")
		}
		if err := r.Jobs.Release(ctx, job); err != nil {
			return err
		}
		return r.Business.ForgetVideo(ctx, owner, id)
	}
	if job.Outcome == nil {
		if job.Status != "queued" {
			return fault.New(503, "render_outcome_pending", "本地视频结果尚待核对，未重复启动")
		}
		current, err := r.Business.RefreshVideoWork(ctx, owner, id)
		if err != nil {
			return err
		}
		work = current
		if work.Task.Cancel {
			message := "视频导出已取消"
			job, err = r.Jobs.Record(ctx, job, video.RenderOutcome{Schema: 1, Owner: owner, ID: id, Project: job.Project, Binding: binding, Status: "cancelled", Error: &message})
			if err != nil {
				return err
			}
		} else {
			if err := authorize(ctx); err != nil {
				return err
			}
			inputs, err := r.Business.VideoInputs(ctx, work)
			if err != nil {
				var public *fault.Error
				if errors.As(err, &public) && (public.Status == 404 || public.Status == 409 || public.Status == 422) {
					message := "冻结视频原件不可用，请重新预览后导出"
					failed, e := r.Jobs.Record(ctx, job, video.RenderOutcome{Schema: 1, Owner: owner, ID: id, Project: job.Project, Binding: binding, Status: "failed", Error: &message})
					if e != nil {
						return e
					}
					if e := r.Business.FinishVideo(ctx, owner, id, "failed", &message); e != nil {
						return e
					}
					if e := r.Jobs.Release(ctx, failed); e != nil {
						return e
					}
					return r.Business.ForgetVideo(ctx, owner, id)
				}
				return err
			}
			job, err = r.Jobs.Claim(ctx, job)
			if err != nil {
				return err
			}
			directory, err := r.Jobs.WorkDirectory(job)
			if err != nil {
				return err
			}
			request := work.Intent.Plan
			request.Inputs = inputs
			request.Directory = directory
			request.Receipt = &video.EngineReceipt{Owner: owner, ID: id, Project: job.Project, Binding: binding}
			renderContext, cancelRender := context.WithCancel(ctx)
			watchDone := make(chan struct{})
			watchFinished := make(chan struct{})
			go func() {
				defer close(watchFinished)
				ticker := time.NewTicker(300 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-watchDone:
						return
					case <-renderContext.Done():
						return
					case <-ticker.C:
						current, err := r.Business.RefreshVideoWork(renderContext, owner, id)
						if err != nil || current.Task.Cancel {
							cancelRender()
							return
						}
					}
				}
			}()
			artifact, renderError := r.Renderer.Render(renderContext, "render", request, func(progress int) error {
				if err := authorize(renderContext); err != nil {
					cancelRender()
					return err
				}
				return r.Business.VideoProgress(renderContext, owner, id, "rendering", min(90, max(3, progress)), work.Task.Total*int64(progress)/100)
			})
			close(watchDone)
			<-watchFinished
			cancelRender()
			settle, finish := context.WithTimeout(context.Background(), 2*time.Minute)
			if renderError != nil {
				// The engine may have completed its acknowledgement just before
				// cancellation or a reader failure. Recover that result first.
				reconciled, e := r.Jobs.Reconcile(settle, owner, id)
				if e == nil && reconciled.Outcome != nil {
					job = reconciled
				} else if e != nil {
					finish()
					return e
				} else {
					current, e := r.Business.RefreshVideoWork(settle, owner, id)
					if e != nil {
						finish()
						return e
					}
					status, message := "failed", "本地视频渲染未能完成"
					if current.Task.Cancel {
						status, message = "cancelled", "视频导出已取消"
					} else if ctx.Err() != nil {
						status, message = "interrupted", "本地渲染在收到结果前中断，请重新发起导出"
					}
					job, err = r.Jobs.Record(settle, job, video.RenderOutcome{Schema: 1, Owner: owner, ID: id, Project: job.Project, Binding: binding, Status: status, Error: &message})
					if err != nil {
						finish()
						return err
					}
				}
			} else {
				job, err = r.Jobs.Seal(settle, job, artifact, work.Intent.Filename)
				artifact.Close()
				if err != nil {
					finish()
					return err
				}
			}
			finish()
		}
	}
	if job.Outcome == nil {
		return fault.New(503, "render_outcome_pending", "本地视频结果尚待核对")
	}
	if job.Outcome.Status != "completed" {
		current, err := r.Business.RefreshVideoWork(ctx, owner, id)
		if err != nil {
			return err
		}
		status := "failed"
		if current.Task.Cancel {
			status = "cancelled"
		}
		if err := r.Business.FinishVideo(ctx, owner, id, status, job.Outcome.Error); err != nil {
			return err
		}
		if err := r.Jobs.Release(ctx, job); err != nil {
			return err
		}
		return r.Business.ForgetVideo(ctx, owner, id)
	}
	if err := authorize(ctx); err != nil {
		return err
	}
	if work.Media == nil {
		started, err := r.Business.BeginVideoRegistration(ctx, owner, id, *job.Outcome.Media)
		if err != nil {
			return err
		}
		if !started {
			message := "视频导出已取消"
			if err := r.Business.FinishVideo(ctx, owner, id, "cancelled", &message); err != nil {
				return err
			}
			if err := r.Jobs.Release(ctx, job); err != nil {
				return err
			}
			return r.Business.ForgetVideo(ctx, owner, id)
		}
	}
	work, err = r.Business.RefreshVideoWork(ctx, owner, id)
	if err != nil {
		return err
	}
	pending, err := r.Business.ReserveVideoOutput(ctx, work, authorize)
	if err != nil {
		return err
	}
	receipt, err := r.Business.VideoUploadReceipt(ctx, work, pending)
	if err != nil {
		return err
	}
	if receipt == nil {
		// This component's immutable upload ID and descriptor make a local
		// original publication idempotent. It does not issue model requests.
		receipt, err = r.Business.UploadFiles(ctx, pending, func(ctx context.Context, _ int) (*os.File, error) { return r.Jobs.OpenOutput(ctx, job) }, 8<<30, r.Tools, authorize)
		if err != nil {
			return err
		}
	}
	if _, err := r.Business.SettleUpload(ctx, owner, pending.ID, receipt); err != nil {
		return err
	}
	if err := authorize(ctx); err != nil {
		return err
	}
	if err := r.Business.CompleteVideo(ctx, owner, id, receipt[0].ID, *job.Outcome.Media); err != nil {
		return err
	}
	if err := r.Jobs.Release(ctx, job); err != nil {
		return err
	}
	return r.Business.ForgetVideo(ctx, owner, id)
}
