package httpapi

import "strings"

// EditorFlush permits existing-document saves while new work remains fenced.
func EditorFlush(method, path string) bool {
	const prefix = "/v1/galgame-workshop/projects/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if parts[0] == "" {
		return false
	}
	if len(parts) == 1 && method == "PATCH" {
		return true
	}

	if len(parts) == 2 && parts[1] == "story" && method == "PUT" {
		return true
	}
	if len(parts) == 3 && parts[1] == "story" && parts[2] == "operations" && method == "POST" {
		return true
	}
	return len(parts) == 3 && parts[1] == "story" && method == "PATCH" && (parts[2] == "dialogue" || parts[2] == "stage-expression" || parts[2] == "edits")
}
