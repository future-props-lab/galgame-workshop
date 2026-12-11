package annotation

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

var sourceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var checksumPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type PeerClient interface {
	Peer(context.Context, protocol.PeerGrantRequest, string, io.ReadSeeker, int64) (*http.Response, error)
}
type Client struct{ Core PeerClient }

func (c Client) get(ctx context.Context, actor protocol.Actor, component, path string) (*http.Response, error) {
	if c.Core == nil {
		return nil, fault.New(503, "annotation_source_unavailable", "标注导入来源暂不可核验")
	}
	response, err := c.Core.Peer(ctx, protocol.PeerGrantRequest{Actor: actor, TargetService: "annotation", Method: "GET", Path: path, Assertions: []protocol.ComponentAssertion{{Name: "x-fpl-context", Service: component, Method: "GET", Path: path}}}, "application/octet-stream", bytes.NewReader(nil), 0)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == 200 {
		return response, nil
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case 401, 403:
		return nil, fault.New(response.StatusCode, "annotation_source_denied", "标注导入授权已失效")
	case 404:
		return nil, fault.New(404, "not_found", "广播剧标注项目或源音频不存在")
	case 409:
		return nil, fault.New(409, "source_audio_changed", "广播剧源音频摘要已变化")
	}
	return nil, fault.New(503, "annotation_source_unavailable", "标注导入来源暂不可核验")
}
func readValue(response *http.Response, limit int64, out any) error {
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return fault.New(503, "annotation_source_unavailable", "标注导入来源暂不可核验")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fault.New(503, "annotation_source_unavailable", "标注导入来源格式不可核验")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return fault.New(503, "annotation_source_unavailable", "标注导入来源格式不可核验")
	}
	return nil
}

// Read uses the source provider's exact read surface; no sibling code or data
// root is discovered. Both calls carry the original live application identity.
func (c Client) Read(ctx context.Context, actor protocol.Actor, project, id string) (Source, string, error) {
	if !sourceID.MatchString(project) || !sourceID.MatchString(id) {
		return Source{}, "", fault.New(404, "not_found", "广播剧标注项目不存在")
	}
	response, err := c.get(ctx, actor, "annotation", "/_internal/v1/galgame-annotation-source/"+project+"/"+id)
	if err != nil {
		return Source{}, "", err
	}
	// Required pointer fields distinguish a missing revision/duration from zero.
	var wire struct {
		ID       string     `json:"id"`
		Asset    string     `json:"asset_id"`
		Duration *int64     `json:"duration_ms"`
		Revision *int64     `json:"revision"`
		Speakers *[]Speaker `json:"speakers"`
		Segments *[]Segment `json:"segments"`
	}
	if err := readValue(response, 32<<20, &wire); err != nil {
		return Source{}, "", err
	}
	if wire.ID != id || !sourceID.MatchString(wire.Asset) || wire.Duration == nil || *wire.Duration < 1 || wire.Revision == nil || *wire.Revision < 0 || wire.Speakers == nil || wire.Segments == nil {
		return Source{}, "", fault.New(503, "annotation_source_unavailable", "标注导入来源范围或版本不可核验")
	}
	source := Source{wire.ID, wire.Asset, *wire.Duration, *wire.Revision, *wire.Speakers, *wire.Segments}
	for _, segment := range source.Segments {
		if segment.Start < 0 || segment.End < 0 || segment.Speakers == nil {
			return Source{}, "", fault.New(503, "annotation_source_unavailable", "标注片段时间或说话人不可核验")
		}
	}
	response, err = c.get(ctx, actor, "assets", "/_internal/v1/galgame-annotation-audio/"+project+"/"+id+"/"+source.Asset)
	if err != nil {
		return Source{}, "", err
	}
	var digest struct {
		SHA string `json:"sha256"`
	}
	if err := readValue(response, 1024, &digest); err != nil {
		return Source{}, "", err
	}
	if !checksumPattern.MatchString(digest.SHA) {
		return Source{}, "", fault.New(503, "annotation_source_unavailable", "源音频摘要不可核验")
	}
	return source, digest.SHA, nil
}
