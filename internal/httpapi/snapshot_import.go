package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/snapshothttp"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

func (a Projects) installSnapshotImport(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/galgame-workshop/projects/snapshot-imports", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		root, err := privatefile.CheckRoot(a.Staging)
		if err != nil {
			return err
		}
		limits := projectarchive.DefaultLimits()
		dir, err := os.MkdirTemp(root, "galgame-snapshot-import-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := privatefile.JSON(filepath.Join(dir, "owner.json"), map[string]any{"schema_version": 1, "purpose": "galgame-snapshot-import"}); err != nil {
			return err
		}
		file, err := os.OpenFile(filepath.Join(dir, "incoming.zip"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		defer file.Close()
		sum := sha256.New()
		form := snapshothttp.Form{MaxFile: limits.Bytes, ExtraBytes: 2 << 20}
		size, err := form.Copy(w, r, io.MultiWriter(file, sum))
		if err != nil {
			return err
		}
		archive, err := projectarchive.Open(r.Context(), file, size, "galgame-workshop", limits)
		if err != nil {
			return err
		}
		resolve := func(ctx context.Context, value any) (*string, error) {
			if value == nil {
				return nil, nil
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return nil, nil
			}
			var reference protocol.ModelReference
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&reference) != nil || reference.Validate() != nil {
				return nil, nil
			}
			models, ok := a.Models.(SnapshotModels)
			if !ok {
				return nil, fault.New(503, "snapshot_models_unavailable", "项目快照模型目录暂不可读")
			}
			return models.ResolveModelReference(ctx, p.Token, reference)
		}
		out, err := a.Store.ImportSnapshot(r.Context(), p.OwnerID, hex.EncodeToString(sum.Sum(nil)), archive, dir, resolve, p.Refresh)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
