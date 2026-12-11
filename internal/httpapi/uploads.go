package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type intakeFile struct {
	Name   string
	Member assets.UploadMember
}
type uploadBodyReader struct {
	ctx    context.Context
	source io.Reader
}

func (r uploadBodyReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(b)
}
func collectUploads(ctx context.Context, w http.ResponseWriter, r *http.Request, staging string, maximum int64, batch bool) (string, []intakeFile, string, error) {
	if staging == "" {
		return "", nil, "", fault.New(503, "upload_unavailable", "素材上传暂存目录尚未配置")
	}
	canonical, err := privatefile.CheckRoot(staging)
	if err != nil {
		return "", nil, "", err
	}
	if maximum < 1 || maximum > (math.MaxInt64-(2<<20))/500 {
		return "", nil, "", fault.New(503, "upload_unavailable", "素材大小配置无效")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maximum*500+(2<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		return "", nil, "", fault.New(422, "validation_error", "需要素材上传表单")
	}
	dir, err := os.MkdirTemp(canonical, "galgame-upload-")
	if err != nil {
		return "", nil, "", err
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(dir)
		}
	}()
	if err := privatefile.JSON(filepath.Join(dir, "owner.json"), map[string]any{"schema_version": 1, "purpose": "galgame-upload-input"}); err != nil {
		return "", nil, "", err
	}
	files := []intakeFile{}
	category := ""
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, "", fault.New(422, "invalid_file_content", "素材上传流不完整")
		}
		field := part.FormName()
		expected := "upload"
		if batch {
			expected = "uploads"
		}
		if field == "category" {
			raw, err := io.ReadAll(io.LimitReader(part, 129))
			if err != nil || len(raw) > 128 {
				return "", nil, "", fault.New(422, "validation_error", "素材类别无效")
			}
			part.Close()
			category = string(raw)
			continue
		}
		if field != expected {
			n, err := io.Copy(io.Discard, uploadBodyReader{ctx, io.LimitReader(part, (1<<20)+1)})
			if err != nil || n > 1<<20 {
				return "", nil, "", fault.New(422, "validation_error", "额外表单字段无效或超过大小限制")
			}
			part.Close()
			continue
		}
		if len(files) >= 500 || !batch && len(files) >= 1 {
			return "", nil, "", fault.New(422, "invalid_upload_count", "每次请选择 1 到 500 个文件")
		}
		file, err := os.CreateTemp(dir, "member-")
		if err != nil {
			part.Close()
			return "", nil, "", err
		}
		if err := file.Chmod(0600); err != nil {
			file.Close()
			part.Close()
			return "", nil, "", err
		}
		hash := sha256.New()
		n, copyError := io.CopyBuffer(io.MultiWriter(file, hash), uploadBodyReader{ctx, io.LimitReader(part, maximum+1)}, make([]byte, 128<<10))
		closeError := file.Close()
		if copyError != nil {
			return "", nil, "", copyError
		}
		if closeError != nil {
			return "", nil, "", closeError
		}
		if n > maximum {
			return "", nil, "", fault.New(413, "file_too_large", "文件超过上传大小限制")
		}
		if n == 0 {
			return "", nil, "", fault.New(422, "invalid_file_content", "文件内容与声明的类型不匹配")
		}
		part.Close()
		_, parameters, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		filename := parameters["filename"]
		if filename == "" {
			filename = "asset"
		}
		if len(filename) > 4096 {
			return "", nil, "", fault.New(422, "validation_error", "素材文件名超过传输限制")
		}
		contentType := part.Header.Get("Content-Type")
		if len(contentType) > 1024 {
			return "", nil, "", fault.New(422, "validation_error", "素材类型描述超过传输限制")
		}
		if contentType == "" {
			contentType = mime.TypeByExtension(strings.ToLower(filepath.Ext(filename)))
			if value, _, err := mime.ParseMediaType(contentType); err == nil {
				contentType = value
			}
			if contentType == "" {
				contentType = "application/octet-stream"
			}
		}
		files = append(files, intakeFile{Name: filepath.Base(file.Name()), Member: assets.UploadMember{Filename: filename, MIME: contentType, Bytes: n, SHA: hex.EncodeToString(hash.Sum(nil))}})
	}
	if len(files) == 0 {
		return "", nil, "", fault.New(422, "invalid_upload_count", "每次请选择 1 到 500 个文件")
	}
	if category == "" {
		if batch {
			return "", nil, "", fault.New(422, "validation_error", "批量上传需要素材类别")
		}
		category = "other"
		extension := strings.ToLower(filepath.Ext(files[0].Member.Filename))
		if extension == ".mp4" || extension == ".webm" || extension == ".mov" {
			category = "video"
		} else if extension == ".ttf" || extension == ".otf" || extension == ".woff" || extension == ".woff2" {
			category = "font"
		}
	}
	success = true
	return dir, files, category, nil
}
func (a Projects) installUploads(mux *http.ServeMux) {
	for _, route := range []struct {
		path  string
		batch bool
	}{{"/v1/galgame-workshop/projects/{project}/assets", false}, {"/v1/galgame-workshop/projects/{project}/assets/batch", true}} {
		mux.HandleFunc("POST "+route.path, handle(func(w http.ResponseWriter, r *http.Request) error {
			p, err := principal(r, true)
			if err != nil {
				return err
			}
			project := r.PathValue("project")
			if _, err := a.Store.Project(r.Context(), p.OwnerID, project); err != nil {
				return err
			}
			maximum := a.MaxUploadBytes
			if maximum == 0 {
				maximum = 200 << 20
			}
			dir, files, category, err := collectUploads(r.Context(), w, r, a.Staging, maximum, route.batch)
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			members := make([]assets.UploadMember, len(files))
			for i, file := range files {
				members[i] = file.Member
			}
			mode := "single"
			if route.batch {
				mode = "batch"
			}
			pending, err := a.Store.ReserveUpload(r.Context(), p.OwnerID, project, category, mode, members, p.Refresh)
			if err != nil {
				return err
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				return err
			}
			defer root.Close()
			receipt, err := a.Store.UploadFiles(r.Context(), pending, func(ctx context.Context, index int) (*os.File, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return root.Open(files[index].Name)
			}, maximum, a.Tools, p.Refresh)
			if err != nil {
				var public *fault.Error
				if errors.As(err, &public) && public.Status >= 400 && public.Status < 500 {
					cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = a.Store.RejectUpload(cleanup, p.OwnerID, pending.ID)
				}
				return err
			}
			items, err := a.Store.SettleUpload(r.Context(), p.OwnerID, pending.ID, receipt)
			if err != nil {
				return fault.New(503, "upload_unconfirmed", "素材已保存，项目元数据仍待确认")
			}
			value := any(map[string]any{"items": items, "importItems": pending.Plans})
			model := "GalgameAssetBatchUploadOut"
			if !route.batch {
				value = items[0]
				model = "GalgameProjectAssetOut"
			}
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			raw, err = contracts.Project(model, raw)
			if err != nil {
				return err
			}
			jsonio.Write(w, 200, json.RawMessage(raw))
			return nil
		}))
	}
}

// RecoverInputSpoolsExclusive removes only marked Go upload inputs and snapshot
// exports under the app's private staging directory, never project originals.
func RecoverInputSpoolsExclusive(staging string) error {
	canonical, err := privatefile.CheckRoot(staging)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(canonical)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		purpose := ""
		if strings.HasPrefix(entry.Name(), "galgame-upload-") {
			purpose = "galgame-upload-input"
		} else if strings.HasPrefix(entry.Name(), "galgame-snapshot-export-") {
			purpose = "galgame-snapshot-export"
		} else if strings.HasPrefix(entry.Name(), "galgame-snapshot-import-") {
			purpose = "galgame-snapshot-import"
		} else if strings.HasPrefix(entry.Name(), "galgame-render-") {
			purpose = "galgame-render"
		}
		if !entry.IsDir() || purpose == "" {
			continue
		}
		path := filepath.Join(canonical, entry.Name())
		if _, err := privatefile.CheckRoot(path); err != nil {
			return err
		}
		raw, err := privatefile.Read(filepath.Join(path, "owner.json"), 4096)
		if err != nil {
			continue
		}
		var marker struct {
			Version int    `json:"schema_version"`
			Purpose string `json:"purpose"`
		}
		if json.Unmarshal(raw, &marker) != nil || marker.Version != 1 || marker.Purpose != purpose {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}
