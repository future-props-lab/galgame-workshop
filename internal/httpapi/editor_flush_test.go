package httpapi

import "testing"

func TestEditorFlushKeepsCurrentStorySavesAndFencesNewWork(t *testing.T) {
	for _, route := range []struct {
		method, path string
		allowed      bool
	}{
		{"PATCH", "/v1/galgame-workshop/projects/p", true},
		{"PUT", "/v1/galgame-workshop/projects/p/story", true},
		{"POST", "/v1/galgame-workshop/projects/p/story/operations", true},
		{"PATCH", "/v1/galgame-workshop/projects/p/story/dialogue", true},
		{"PATCH", "/v1/galgame-workshop/projects/p/story/stage-expression", true},
		{"PATCH", "/v1/galgame-workshop/projects/p/story/edits", true},
		{"POST", "/v1/galgame-workshop/projects", false},
		{"DELETE", "/v1/galgame-workshop/projects/p", false},
		{"POST", "/v1/galgame-workshop/projects/p/video-exports", false},
		{"PATCH", "/v1/galgame-workshop/projects/p/story/unknown", false},
	} {
		if got := EditorFlush(route.method, route.path); got != route.allowed {
			t.Fatalf("%s %s: %v", route.method, route.path, got)
		}
	}
}
