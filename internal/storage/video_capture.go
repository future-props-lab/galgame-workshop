package storage

import (
	"context"
	"errors"
	"os"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

type VideoCapture struct {
	Story     Story
	Document  document.Document
	Files     []video.File
	Available map[string]bool
	Durations map[string]int64
	Originals []assets.Asset
	Inputs    []video.Input
}

func (s *Store) CaptureVideo(ctx context.Context, owner, id string) (VideoCapture, error) {
	var out VideoCapture
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return out, err
	}
	story, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return out, err
	}
	used := map[string]bool{}
	for _, id := range fileIDs(doc) {
		used[id] = true
	}
	files, err := s.files.StoryFiles(ctx, owner, id, fileIDs(doc))
	if err != nil {
		return out, err
	}
	metadata, err := s.catalogMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	pending, err := s.unsettledOriginals(ctx, owner, id)
	if err != nil {
		return out, err
	}
	out = VideoCapture{Story: story, Document: doc, Files: []video.File{}, Available: map[string]bool{}, Durations: map[string]int64{}, Originals: []assets.Asset{}, Inputs: []video.Input{}}
	for _, file := range files {
		if !used[file.ID] {
			continue
		}
		if pending[file.ID] {
			return out, fault.New(503, "upload_unconfirmed", "视频原件上传仍待核对")
		}
		out.Files = append(out.Files, video.File{ID: file.ID, Revision: file.Revision, Bytes: file.ByteSize, Updated: file.UpdatedAt})
		out.Originals = append(out.Originals, file)
		if m, exists := metadata[file.ID]; exists && m.Duration != nil {
			out.Durations[file.ID] = *m.Duration
		}
		original, err := s.snapshotOriginal(ctx, owner, id, file)
		if err == nil {
			out.Available[file.ID] = true
			original.Close()
		} else {
			var public *fault.Error
			if !os.IsNotExist(err) && !(errors.As(err, &public) && (public.Code == "asset_integrity" || public.Code == "not_found" || public.Code == "snapshot_source_missing")) {
				return out, err
			}
		}
		out.Inputs = append(out.Inputs, video.Input{ID: file.ID, Bytes: file.ByteSize, Open: func(ctx context.Context) (*os.File, error) { return s.snapshotOriginal(ctx, owner, id, file) }})
	}
	return out, nil
}

func (s *Store) CheckVideoCapture(ctx context.Context, owner, projectID string, capture VideoCapture) error {
	story, _, err := load(ctx, s.db, owner, projectID)
	if err != nil {
		return err
	}
	if story.Revision != capture.Story.Revision {
		return fault.New(409, "preview_conflict", "导出预览已失效，请重新预览路线")
	}
	for _, file := range capture.Originals {
		original, err := s.snapshotOriginal(ctx, owner, projectID, file)
		if err != nil {
			return fault.New(409, "preview_conflict", "导出预览已失效，请重新预览路线")
		}
		original.Close()
	}
	return nil
}
func (c VideoCapture) RenderRequest(options video.Options, preview video.Preview, time int64, width int) video.RenderRequest {
	raw := map[string]any{"expectedStoryRevision": options.Expected, "locale": options.Locale, "preset": options.Preset, "scope": options.Scope, "fragmentIds": options.Fragments, "clipRange": options.Clip, "branchSelections": options.Selections, "captureFrame": options.Capture, "resolvedFragmentIds": preview.Route.Fragments}
	durations := map[string]int64{}
	for _, value := range c.Document.Value["assets"].([]any) {
		a := value.(map[string]any)
		if d, exists := c.Durations[a["fileId"].(string)]; exists {
			durations[a["id"].(string)] = d
		}
	}
	return video.RenderRequest{Document: c.Document.Value, Payload: raw, Durations: durations, FragmentDurations: preview.Route.Durations, Total: preview.Route.Duration, Time: time, Width: width, Inputs: c.Inputs}
}
