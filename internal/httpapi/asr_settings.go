package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"net/http"
)

type ModelCatalog interface {
	ModelOptions(context.Context, string) (protocol.ModelOptions, error)
}

func (a Projects) modelReady(token string) storage.ASRModelReady {
	return func(ctx context.Context, id string) (bool, error) {
		if a.Models == nil {
			return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型目录暂不可用")
		}
		options, err := a.Models.ModelOptions(ctx, token)
		if err != nil {
			var problem *fault.Error
			if errors.As(err, &problem) && (problem.Status == 401 || problem.Status == 403) {
				return false, problem
			}
			return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型目录暂不可用")
		}
		for _, model := range options.Transcription.Items {
			if model.ID == id && model.ProviderKind == "openai" {
				return true, nil
			}
		}
		return false, nil
	}
}
func (a Projects) installASRSettings(mux *http.ServeMux) {
	const base = "/v1/galgame-workshop/projects/{project}/assets/asr"
	mux.HandleFunc("POST "+base+"/transcriptions", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body storage.ASRCreate
		if err := input(w, r, "GalgameTranscriptionCreateIn", &body); err != nil {
			return err
		}
		var plan *storage.ASRModelPlan
		settings, err := a.Store.ASRSettings(r.Context(), p.OwnerID, r.PathValue("project"), func(ctx context.Context, id string) (bool, error) {
			if a.Models == nil {
				return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型目录暂不可用")
			}
			options, err := a.Models.ModelOptions(ctx, p.Token)
			if err != nil {
				return false, err
			}
			for _, entry := range options.Transcription.Items {
				if entry.ID != id || entry.ProviderKind != "openai" {
					continue
				}
				for _, model := range options.Models {
					if model.ID == id && model.ProviderID == entry.ProviderID && model.Model == entry.Slug && model.ConnectionID != "" {
						maximum := min(entry.MaxInputBytes, options.Transcription.MaxInputBytes)
						if maximum < 1 || maximum > 100<<20 {
							return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型容量声明无效")
						}
						plan = &storage.ASRModelPlan{ModelID: id, ProviderID: entry.ProviderID, ProviderName: entry.ProviderName, ConnectionID: model.ConnectionID, Model: entry.Slug, ByteLimit: maximum}
						return true, nil
					}
				}
				return false, fault.New(503, "asr_catalog_unavailable", "语音识别模型目录暂不可用")
			}
			return false, nil
		})
		if err != nil {
			return err
		}
		if !settings.Ready || plan == nil {
			return fault.New(422, "asr_model_unavailable", "语音识别模型尚未就绪")
		}
		plan.SettingsRevision, plan.Language = settings.Revision, settings.Language
		proof, err := p.JobAuthorization()
		if err != nil {
			return err
		}
		out, err := a.Store.EnqueueASR(r.Context(), p.OwnerID, r.PathValue("project"), body, *plan, proof, p.Token, p.Refresh)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(map[string]any{"items": out})
		if err != nil {
			return err
		}
		raw, err = contracts.Project("GalgameTranscriptionTaskListOut", raw)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, json.RawMessage(raw))
		return nil
	}))
	mux.HandleFunc("GET "+base+"/settings", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.ASRSettings(r.Context(), p.OwnerID, r.PathValue("project"), a.modelReady(p.Token))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("PATCH "+base+"/settings", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		var body storage.ASRSettingsPatch
		if err := input(w, r, "GalgameAsrSettingsPatchIn", &body); err != nil {
			return err
		}
		out, err := a.Store.PatchASRSettings(r.Context(), p.OwnerID, r.PathValue("project"), body, a.modelReady(p.Token), p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/transcriptions", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		out, err := a.Store.ASRHistory(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		raw, err := json.Marshal(map[string]any{"items": out})
		if err != nil {
			return err
		}
		raw, err = contracts.Project("GalgameTranscriptionTaskListOut", raw)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, json.RawMessage(raw))
		return nil
	}))
}
