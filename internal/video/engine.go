package video

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/engine"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/google/uuid"
)

type Input struct {
	ID    string
	Bytes int64
	Open  func(context.Context) (*os.File, error)
}
type RenderRequest struct {
	Document          Object           `json:"document"`
	Payload           map[string]any   `json:"payload"`
	Durations         map[string]int64 `json:"durations"`
	FragmentDurations []int64          `json:"fragment_durations_ms"`
	Total             int64            `json:"total_ms"`
	Time              int64            `json:"time_ms"`
	Width             int              `json:"width"`
	Inputs            []Input          `json:"-"`
	Directory         string           `json:"-"`
	Receipt           *EngineReceipt   `json:"receipt,omitempty"`
}
type EngineReceipt struct {
	Owner   string `json:"owner"`
	ID      string `json:"id"`
	Project string `json:"project_id"`
	Binding string `json:"binding"`
}
type renderInput struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	SHA   string `json:"sha256"`
}
type renderOutput struct {
	Name     string `json:"name"`
	Bytes    int64  `json:"bytes"`
	SHA      string `json:"sha256"`
	MIME     string `json:"mime_type"`
	Width    int64  `json:"width"`
	Height   int64  `json:"height"`
	Duration int64  `json:"duration_ms"`
}
type engineMessage struct {
	Schema   int            `json:"schema_version"`
	Request  string         `json:"request_id"`
	Type     string         `json:"type"`
	Progress int            `json:"progress"`
	Code     string         `json:"code"`
	Capacity *Capacity      `json:"capacity"`
	Output   *renderOutput  `json:"output"`
	Receipt  *EngineReceipt `json:"receipt"`
}
type Artifact struct {
	File                    *os.File
	Bytes                   int64
	SHA, MIME               string
	Width, Height, Duration int64
	directory               string
	persistent              bool
}

func (a *Artifact) Close() error {
	if a == nil {
		return nil
	}
	err := a.File.Close()
	var remove error
	if !a.persistent {
		remove = os.RemoveAll(a.directory)
	}
	if err != nil {
		return err
	}
	return remove
}

type Renderer struct {
	Python, Script, Staging string
	Programs                []string
	slots                   chan struct{}
}

func NewRenderer(python, script, staging string, programs ...string) *Renderer {
	return &Renderer{Python: python, Script: script, Staging: staging, Programs: programs, slots: make(chan struct{}, 2)}
}
func renderUnavailable() error {
	return fault.New(503, "render_engine_unavailable", "Galgame 专用渲染引擎暂不可用")
}
func renderFailed() error {
	return fault.New(422, "video_render_failed", "Galgame 画面或视频未能生成，请保留原工程")
}
func (r *Renderer) begin(ctx context.Context, purpose string) (string, func(), error) {
	if r == nil || !filepath.IsAbs(r.Python) || !filepath.IsAbs(r.Script) {
		return "", nil, renderUnavailable()
	}
	if _, err := privatefile.CheckRoot(r.Staging); err != nil {
		return "", nil, renderUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	select {
	case r.slots <- struct{}{}:
	default:
		return "", nil, fault.New(429, "render_busy", "Galgame 渲染繁忙，请稍后重试")
	}
	dir, err := os.MkdirTemp(r.Staging, "galgame-render-")
	if err != nil {
		<-r.slots
		return "", nil, err
	}
	release := func() { <-r.slots }
	if err := privatefile.JSON(filepath.Join(dir, "owner.json"), map[string]any{"schema_version": 1, "purpose": "galgame-render", "operation": purpose}); err != nil {
		os.RemoveAll(dir)
		release()
		return "", nil, err
	}
	return dir, release, nil
}
func (r *Renderer) call(ctx context.Context, dir, operation string, request any, consume func(engineMessage) error) (engineMessage, error) {
	var terminal engineMessage
	id := uuid.NewString()
	raw, err := json.Marshal(request)
	if err != nil {
		return terminal, err
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return terminal, renderUnavailable()
	}
	body["schema_version"] = json.RawMessage("1")
	body["request_id"], _ = json.Marshal(id)
	body["operation"], _ = json.Marshal(operation)
	paths := []string{}
	for _, program := range r.Programs {
		if filepath.IsAbs(program) {
			paths = append(paths, filepath.Dir(program))
		}
	}
	paths = append(paths, "/usr/bin", "/bin")
	paths = slices.Compact(paths)
	worker, err := engine.New(engine.Options{Executable: r.Python, Arguments: []string{"-I", "-B", r.Script}, Directory: dir, Environment: []string{"PATH=" + strings.Join(paths, ":"), "LANG=en_US.UTF-8", "TMPDIR=" + dir}, MaxRequestBytes: 16 << 20, MaxResponseBytes: 64 << 10, IdleTimeout: time.Minute})
	if err != nil {
		return terminal, renderUnavailable()
	}
	defer worker.Close()
	err = worker.Exchange(ctx, body, func(raw json.RawMessage) (bool, error) {
		var message engineMessage
		if json.Unmarshal(raw, &message) != nil || message.Schema != 1 || message.Request != id {
			return true, renderUnavailable()
		}
		switch message.Type {
		case "progress":
			if message.Progress < 0 || message.Progress > 100 {
				return true, renderUnavailable()
			}
			if consume != nil {
				if err := consume(message); err != nil {
					return true, err
				}
			}
			return false, nil
		case "result":
			terminal = message
			return true, nil
		case "cancelled":
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			return true, renderFailed()
		case "error":
			return true, renderFailed()
		default:
			return true, renderUnavailable()
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			return terminal, ctx.Err()
		}
		var known *fault.Error
		if errors.As(err, &known) {
			return terminal, known
		}
		return terminal, renderUnavailable()
	}
	return terminal, nil
}
func (r *Renderer) Capacity(ctx context.Context) (Capacity, error) {
	dir, release, err := r.begin(ctx, "capacity")
	if err != nil {
		return Capacity{}, err
	}
	defer release()
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	message, err := r.call(ctx, dir, "capacity", map[string]any{}, nil)
	if err != nil {
		return Capacity{}, err
	}
	if message.Capacity == nil || message.Output != nil || message.Capacity.Free < 0 {
		return Capacity{}, renderUnavailable()
	}
	return *message.Capacity, nil
}

func (r *Renderer) beginJob(ctx context.Context, directory string, receipt *EngineReceipt) (string, func(), error) {
	if r == nil || !filepath.IsAbs(r.Python) || !filepath.IsAbs(r.Script) || receipt == nil || !jobScope(receipt.Owner, receipt.ID, receipt.Project, receipt.Binding) {
		return "", nil, renderUnavailable()
	}
	if _, err := privatefile.CheckRoot(directory); err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", nil, err
	}
	if len(entries) != 0 {
		return "", nil, fault.New(503, "render_work_unconfirmed", "本地渲染工作目录已有待核对内容，未重新执行")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	select {
	case r.slots <- struct{}{}:
	default:
		return "", nil, fault.New(429, "render_busy", "Galgame 渲染繁忙，请稍后重试")
	}
	release := func() { <-r.slots }
	if err := privatefile.JSON(filepath.Join(directory, "owner.json"), map[string]any{"schema_version": 1, "purpose": "galgame-render-job", "receipt": receipt}); err != nil {
		release()
		return "", nil, err
	}
	return directory, release, nil
}

type renderContextReader struct {
	context.Context
	io.Reader
}

func (r renderContextReader) Read(p []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
func (r *Renderer) Render(ctx context.Context, operation string, request RenderRequest, progress func(int) error) (out *Artifact, err error) {
	if operation != "frame" && operation != "render" {
		return nil, renderUnavailable()
	}
	timeout := 24 * time.Hour
	if operation == "frame" {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if len(request.Inputs) > 10000 {
		return nil, fault.New(413, "render_input_too_large", "渲染原件数量超过限制")
	}
	var dir string
	var release func()
	if request.Directory != "" {
		dir, release, err = r.beginJob(ctx, request.Directory, request.Receipt)
	} else {
		dir, release, err = r.begin(ctx, operation)
	}
	if err != nil {
		return nil, err
	}
	defer release()
	keep := false
	defer func() {
		if !keep && request.Directory == "" {
			os.RemoveAll(dir)
		}
	}()
	assets := map[string]renderInput{}
	var total int64
	for index, input := range request.Inputs {
		if input.ID == "" || assets[input.ID].Name != "" || input.Bytes < 1 || input.Bytes > (8<<30)-total || input.Open == nil {
			return nil, fault.New(422, "render_input_invalid", "渲染原件范围或大小无效")
		}
		total += input.Bytes
		name := fmt.Sprintf("source-%06d", index)
		source, e := input.Open(ctx)
		if e != nil {
			return nil, e
		}
		target, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			source.Close()
			return nil, e
		}
		info, e := source.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() != input.Bytes {
			source.Close()
			target.Close()
			return nil, fault.New(409, "render_source_changed", "渲染原件已变化")
		}
		hash := sha256.New()
		n, copyError := io.CopyBuffer(io.MultiWriter(target, hash), renderContextReader{ctx, io.NewSectionReader(source, 0, input.Bytes)}, make([]byte, 128<<10))
		source.Close()
		syncError := target.Sync()
		closeError := target.Close()
		if copyError != nil {
			return nil, copyError
		}
		if syncError != nil {
			return nil, syncError
		}
		if closeError != nil {
			return nil, closeError
		}
		if n != input.Bytes {
			return nil, fault.New(409, "render_source_changed", "渲染原件已变化")
		}
		assets[input.ID] = renderInput{Name: name, Bytes: input.Bytes, SHA: hex.EncodeToString(hash.Sum(nil))}
	}
	// Inputs are private copied paths; the engine never receives source storage
	// paths or a capability for opening further business originals.
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&body) != nil {
		return nil, renderUnavailable()
	}
	body["assets"] = assets
	message, err := r.call(ctx, dir, operation, body, func(message engineMessage) error {
		if progress != nil {
			return progress(message.Progress)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	output := message.Output
	if request.Directory != "" && (message.Receipt == nil || request.Receipt == nil || *message.Receipt != *request.Receipt) {
		return nil, renderUnavailable()
	}
	name, mime, maximum := "frame.png", "image/png", int64(16<<20)
	if operation == "render" {
		name, mime, maximum = "output.mp4", "video/mp4", 8<<30
	}
	if output == nil || output.Name != name || output.MIME != mime || output.Bytes < 1 || output.Bytes > maximum || !validOutputSHA(output.SHA) {
		return nil, renderUnavailable()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, renderUnavailable()
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != output.Bytes {
		file.Close()
		return nil, renderUnavailable()
	}
	hash := sha256.New()
	_, err = io.CopyBuffer(hash, renderContextReader{ctx, file}, make([]byte, 128<<10))
	if err != nil {
		file.Close()
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != output.SHA {
		file.Close()
		return nil, renderUnavailable()
	}
	if _, err := file.Seek(0, 0); err != nil {
		file.Close()
		return nil, err
	}
	if operation == "frame" {
		config, err := png.DecodeConfig(file)
		if err != nil || config.Width != request.Width || config.Height != int(math.RoundToEven(float64(request.Width)*9/16)) {
			file.Close()
			return nil, renderUnavailable()
		}
		output.Width, output.Height = int64(config.Width), int64(config.Height)
		if _, err := file.Seek(0, 0); err != nil {
			file.Close()
			return nil, err
		}
	}
	keep = true
	return &Artifact{File: file, Bytes: output.Bytes, SHA: output.SHA, MIME: output.MIME, Width: output.Width, Height: output.Height, Duration: output.Duration, directory: dir, persistent: request.Directory != ""}, nil
}
func validOutputSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			if r < 'a' || r > 'f' {
				return false
			}
		}
	}
	return true
}
