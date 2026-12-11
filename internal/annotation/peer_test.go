package annotation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type testPeer func(context.Context, protocol.PeerGrantRequest, string, io.ReadSeeker, int64) (*http.Response, error)

func (f testPeer) Peer(ctx context.Context, r protocol.PeerGrantRequest, mime string, body io.ReadSeeker, size int64) (*http.Response, error) {
	return f(ctx, r, mime, body, size)
}

func TestSourcePeerReadsAreScopedBoundedAndStrict(t *testing.T) {
	for _, name := range []string{"success", "nested-extra", "wrong-source", "missing-revision", "missing-duration", "missing-speakers", "missing-segments", "null-segments", "extra-top-level", "missing-segment-start", "missing-segment-text", "missing-speaker-id", "invalid-duration", "invalid-digest", "oversize-digest", "trailing-json", "denied", "missing", "changed", "unavailable"} {
		t.Run(name, func(t *testing.T) {
			source := map[string]any{"id": "source", "asset_id": "audio", "duration_ms": 1000, "revision": 0, "speakers": []any{map[string]any{"id": "one"}}, "segments": []any{map[string]any{"id": "seg", "start_ms": 0, "end_ms": 1000, "speaker_ids": []string{"one"}, "text": "中文"}}}
			switch name {
			case "nested-extra":
				source["speakers"].([]any)[0].(map[string]any)["ignored"] = "old-provider-extra"
			case "wrong-source":
				source["id"] = "other"
			case "missing-revision":
				delete(source, "revision")
			case "missing-duration":
				delete(source, "duration_ms")
			case "missing-speakers":
				delete(source, "speakers")
			case "missing-segments":
				delete(source, "segments")
			case "null-segments":
				source["segments"] = nil
			case "extra-top-level":
				source["unexpected"] = true
			case "missing-segment-start":
				delete(source["segments"].([]any)[0].(map[string]any), "start_ms")
			case "missing-segment-text":
				delete(source["segments"].([]any)[0].(map[string]any), "text")
			case "missing-speaker-id":
				delete(source["speakers"].([]any)[0].(map[string]any), "id")
			case "invalid-duration":
				source["duration_ms"] = -1
			}
			calls := 0
			client := Client{Core: testPeer(func(ctx context.Context, request protocol.PeerGrantRequest, mime string, body io.ReadSeeker, size int64) (*http.Response, error) {
				calls++
				if calls > 2 || request.TargetService != "annotation" || request.Actor.UserID != "canonical" || request.Method != "GET" || size != 0 || len(request.Assertions) != 1 || request.Assertions[0].Path != request.Path || request.Assertions[0].Name != "x-fpl-context" {
					t.Fatal("peer scope or read count differs")
				}
				status := 200
				switch name {
				case "denied":
					status = 403
				case "missing":
					status = 404
				case "changed":
					status = 409
				case "unavailable":
					status = 503
				}
				var raw []byte
				if calls == 1 {
					if request.Path != "/_internal/v1/galgame-annotation-source/project/source" || request.Assertions[0].Service != "annotation" {
						t.Fatal("source scope changed")
					}
					raw, _ = json.Marshal(source)
					if name == "trailing-json" {
						raw = append(raw, []byte(` {}`)...)
					}
				} else {
					if request.Path != "/_internal/v1/galgame-annotation-audio/project/source/audio" || request.Assertions[0].Service != "assets" {
						t.Fatal("original scope changed")
					}
					sha := strings.Repeat("a", 64)
					if name == "invalid-digest" {
						sha = "invalid"
					}
					if name == "oversize-digest" {
						sha = strings.Repeat("x", 2048)
					}
					raw, _ = json.Marshal(map[string]string{"sha256": sha})
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
			})}
			value, sha, err := client.Read(context.Background(), protocol.Actor{UserID: "canonical"}, "project", "source")
			if name == "success" || name == "nested-extra" {
				if err != nil || sha != strings.Repeat("a", 64) || value.Revision != 0 || value.Segments[0].Text != "中文" || value.Segments[0].Localized == nil || calls != 2 {
					t.Fatal("source read", err, calls)
				}
				return
			}
			if err == nil || sha != "" || value.ID != "" {
				t.Fatal("malformed or denied source accepted")
			}
		})
	}
}
