package storage

import (
	"context"
	"os"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func (s *Store) VideoContent(ctx context.Context, owner, projectID, id string) (*os.File, assets.Asset, error) {
	task, err := s.VideoTask(ctx, owner, projectID, id)
	if err != nil {
		return nil, assets.Asset{}, err
	}
	if task.Output == nil {
		return nil, assets.Asset{}, fault.New(404, "not_found", "导出视频尚不可下载")
	}
	file, a, err := s.files.Content(ctx, owner, *task.Output)
	if err != nil {
		return nil, a, err
	}
	if !a.GalgameProjectID.Valid || a.GalgameProjectID.String != projectID || a.ProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.Kind != "video" {
		file.Close()
		return nil, a, fault.New(404, "not_found", "导出视频文件不存在")
	}
	return file, a, nil
}
