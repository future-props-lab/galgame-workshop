package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

func (a Projects) installVideoPreviews(mux *http.ServeMux) {
	a.installVideoTasks(mux)
	for _, frame := range []bool{false, true} {
		path := "POST /v1/galgame-workshop/projects/{project}/video-exports/preview"
		name := "GalgameVideoExportPreviewIn"
		if frame {
			path = "POST /v1/galgame-workshop/projects/{project}/video-exports/frame"
			name = "GalgameVideoExportFrameIn"
		}
		mux.HandleFunc(path, handle(func(w http.ResponseWriter, r *http.Request) error {
			p, err := principal(r, true)
			if err != nil {
				return err
			}
			var body struct {
				video.Options
				Time  int64 `json:"timeMs"`
				Width int   `json:"width"`
			}
			if err := input(w, r, name, &body); err != nil {
				return err
			}
			if err := body.Options.Validate(); err != nil {
				return err
			}
			capture, err := a.Store.CaptureVideo(r.Context(), p.OwnerID, r.PathValue("project"))
			if err != nil {
				return err
			}
			capacity, err := a.Renderer.Capacity(r.Context())
			if err != nil {
				return err
			}
			preview, err := video.BuildPreview(r.Context(), capture.Document.Value, capture.Story.Revision, body.Options, capture.Files, capture.Available, capture.Durations, capacity)
			if err != nil {
				return err
			}
			if !frame {
				if err := p.Refresh(r.Context()); err != nil {
					return err
				}
				jsonio.Write(w, 200, preview)
				return nil
			}
			if !preview.Ready {
				jsonio.Write(w, 422, map[string]any{"detail": map[string]any{"code": "video_export_not_ready", "message": "精确帧预览未通过导出检查", "preview": preview}})
				return nil
			}
			if body.Time > preview.Route.Duration {
				return fault.New(422, "invalid_time", "预览时间超出导出范围")
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			artifact, err := a.Renderer.Render(r.Context(), "frame", capture.RenderRequest(body.Options, preview, body.Time, body.Width), nil)
			if err != nil {
				return err
			}
			defer artifact.Close()
			if err := a.Store.CheckVideoCapture(r.Context(), p.OwnerID, r.PathValue("project"), capture); err != nil {
				return err
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "private, no-store")
			_, err = io.Copy(w, artifact.File)
			return err
		}))
	}
}

func (a Projects) installVideoTasks(mux *http.ServeMux) {
	const base = "/v1/galgame-workshop/projects/{project}/video-exports"
	mux.HandleFunc("GET "+base+"/{task}/download", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		file, asset, err := a.Store.VideoContent(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("task"))
		if err != nil {
			return err
		}
		defer file.Close()
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		w.Header().Set("Content-Type", asset.MIMEType)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": asset.OriginalFilename}))
		w.Header().Set("ETag", fmt.Sprintf(`"%s:%d"`, asset.ID, asset.Revision))
		http.ServeContent(w, r, asset.OriginalFilename, time.Time{}, file)
		return nil
	}))
	mux.HandleFunc("GET "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		tasks, err := a.Store.VideoTasks(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"items": tasks})
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{task}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		task, err := a.Store.VideoTask(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("task"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, task)
		return nil
	}))
	mux.HandleFunc("POST "+base+"/{task}/cancel", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		task, err := a.Store.CancelVideo(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("task"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, task)
		return nil
	}))
	mux.HandleFunc("POST "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body storage.VideoCreate
		if err := input(w, r, "GalgameVideoExportCreateIn", &body); err != nil {
			return err
		}
		if task, exists, err := a.Store.PriorVideo(r.Context(), p.OwnerID, r.PathValue("project"), body); err != nil {
			return err
		} else if exists {
			if !slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
				proof, err := p.JobAuthorization()
				if err != nil {
					return err
				}
				if err := a.Store.ReauthorizeVideo(r.Context(), p.OwnerID, r.PathValue("project"), task.ID, proof, p.Token); err != nil {
					return err
				}
			}
			jsonio.Write(w, 202, task)
			return nil
		}
		capture, err := a.Store.CaptureVideo(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		capacity, err := a.Renderer.Capacity(r.Context())
		if err != nil {
			return err
		}
		preview, err := video.BuildPreview(r.Context(), capture.Document.Value, capture.Story.Revision, body.Options, capture.Files, capture.Available, capture.Durations, capacity)
		if err != nil {
			return err
		}
		if body.Fingerprint != preview.Fingerprint || !preview.Ready {
			status, code, message := 422, "video_export_not_ready", "视频导出预览未通过"
			if body.Fingerprint != preview.Fingerprint {
				status, code, message = 409, "preview_conflict", "导出预览已失效，请重新预览路线"
			}
			jsonio.Write(w, status, map[string]any{"detail": map[string]any{"code": code, "message": message, "preview": preview}})
			return nil
		}
		proof, err := p.JobAuthorization()
		if err != nil {
			return err
		}
		task, err := a.Store.EnqueueVideo(r.Context(), p.OwnerID, r.PathValue("project"), body, capture, preview, proof, p.Token, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 202, task)
		return nil
	}))
}
