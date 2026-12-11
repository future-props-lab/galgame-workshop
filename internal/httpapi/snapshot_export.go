package httpapi

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

type SnapshotModels interface {
	ModelReference(context.Context, string, string) (*protocol.ModelReference, error)
	ResolveModelReference(context.Context, string, protocol.ModelReference) (*string, error)
}

func (a Projects) installSnapshotExport(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/galgame-workshop/projects/{project}/snapshot", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		capture, err := a.Store.CaptureSnapshot(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		if capture.ModelID != nil {
			models, ok := a.Models.(SnapshotModels)
			if !ok {
				return fault.New(503, "snapshot_models_unavailable", "项目快照模型目录暂不可读")
			}
			reference, err := models.ModelReference(r.Context(), p.Token, *capture.ModelID)
			if err != nil {
				return err
			}
			capture.Values["asset_settings"].(map[string]any)["model_reference"] = reference
		}
		if a.Staging == "" {
			return fault.New(503, "snapshot_staging_unavailable", "项目快照暂存目录不可用")
		}
		root, err := filepath.EvalSymlinks(a.Staging)
		if err != nil || root != a.Staging {
			return fault.New(503, "snapshot_staging_unavailable", "项目快照暂存目录不可用")
		}
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return fault.New(503, "snapshot_staging_unavailable", "项目快照暂存目录不可用")
		}
		dir, err := os.MkdirTemp(root, "galgame-snapshot-export-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := privatefile.JSON(filepath.Join(dir, "owner.json"), map[string]any{"schema_version": 1, "purpose": "galgame-snapshot-export"}); err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(dir, "snapshot.zip"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		defer file.Close()
		project, err := json.Marshal(capture.Values)
		if err != nil {
			return err
		}
		if _, err := projectarchive.Export(r.Context(), file, "galgame-workshop", capture.Provenance, project, capture.Sources, projectarchive.DefaultLimits()); err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		if _, err := file.Seek(0, 0); err != nil {
			return err
		}
		info, err = file.Stat()
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": projectarchive.DownloadName(capture.Title, "galgame-workshop")}))
		http.ServeContent(w, r, "snapshot.zip", info.ModTime(), file)
		return nil
	}))
}
