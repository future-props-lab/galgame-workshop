package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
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
		r.Body = http.MaxBytesReader(w, r.Body, limits.Bytes+(2<<20))
		reader, err := r.MultipartReader()
		if err != nil {
			return fault.New(422, "validation_error", "需要项目工程包文件")
		}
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
		var size int64
		found := false
		sum := sha256.New()
		for {
			part, e := reader.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				var capacity *http.MaxBytesError
				if errors.As(e, &capacity) {
					return fault.New(413, "snapshot_too_large", "项目快照超过大小限制")
				}
				return fault.New(422, "invalid_project_snapshot", "项目工程包上传不完整")
			}
			if part.FormName() != "file" {
				n, e := io.Copy(io.Discard, uploadBodyReader{r.Context(), io.LimitReader(part, (1<<20)+1)})
				part.Close()
				if e != nil {
					return e
				}
				if n > 1<<20 {
					return fault.New(413, "snapshot_too_large", "额外表单字段超过限制")
				}
				continue
			}
			if found {
				part.Close()
				return fault.New(422, "invalid_project_snapshot", "每次仅导入一个项目工程包")
			}
			found = true
			size, e = io.CopyBuffer(io.MultiWriter(file, sum), uploadBodyReader{r.Context(), io.LimitReader(part, limits.Bytes+1)}, make([]byte, 128<<10))
			part.Close()
			if e != nil {
				var capacity *http.MaxBytesError
				if errors.As(e, &capacity) {
					return fault.New(413, "snapshot_too_large", "项目快照超过大小限制")
				}
				return e
			}
			if size > limits.Bytes {
				return fault.New(413, "snapshot_too_large", "项目快照超过大小限制")
			}
		}
		if !found || size == 0 {
			return fault.New(422, "invalid_project_snapshot", "需要项目工程包文件")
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
		open := func(ctx context.Context, id string) (*os.File, func(), error) {
			member, err := os.CreateTemp(dir, "member-")
			if err != nil {
				return nil, nil, err
			}
			cleanup := func() { _ = os.Remove(member.Name()) }
			if err := archive.Copy(ctx, id, member); err != nil {
				member.Close()
				cleanup()
				return nil, nil, err
			}
			if err := member.Sync(); err != nil {
				member.Close()
				cleanup()
				return nil, nil, err
			}
			return member, cleanup, nil
		}
		out, err := a.Store.ImportSnapshot(r.Context(), p.OwnerID, hex.EncodeToString(sum.Sum(nil)), archive, open, resolve, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
