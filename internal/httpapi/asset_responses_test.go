package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

func TestAssetResponsesRequireCurrentAccess(t *testing.T) {
	auth := &creationAuthority{}
	f := startProjectHTTP(t, auth, nil)
	project := f.createUploadProject(t)
	path := project + "/assets"
	uploaded := f.call("POST", path, multipartUpload(t, false, []string{"Sample.json"}, []string{"{}"}, "other"))
	var item storage.CatalogAsset
	if uploaded.Code != 200 || json.Unmarshal(uploaded.Body.Bytes(), &item) != nil || item.ID == "" {
		t.Fatal("upload", uploaded.Code)
	}
	file := "/" + item.ID
	for _, route := range []struct {
		name, method, suffix string
		body                 any
		status               int
		unavailableAt        int32
	}{
		{"list", "GET", "", nil, 200, 2},
		{"overview", "GET", "/overview", nil, 200, 2},
		{"preview", "POST", "/import-preview", map[string]any{"category": "other", "filenames": []string{"Sample.json"}}, 200, 2},
		{"settings", "GET", "/asr/settings", nil, 200, 2},
		{"settings conflict", "PATCH", "/asr/settings", map[string]any{"expectedRevision": 5, "defaultLanguage": "ja"}, 409, 4},
		{"transcriptions", "GET", "/asr/transcriptions", nil, 200, 2},
		{"rename conflict", "PATCH", file, map[string]any{"expectedRevision": 5, "displayName": "Renamed"}, 409, 3},
		{"delete conflict", "DELETE", file + "?expected_revision=5", nil, 409, 3},
	} {
		t.Run(route.name, func(t *testing.T) {
			valid := f.call(route.method, path+route.suffix, route.body)
			if valid.Code != route.status || route.status == 409 && !strings.Contains(valid.Body.String(), "\"current\"") {
				t.Fatalf("control %d: %s", valid.Code, valid.Body)
			}
			auth.calls.Store(0)
			auth.unavailableAt.Store(route.unavailableAt)
			denied := f.call(route.method, path+route.suffix, route.body)
			auth.unavailableAt.Store(0)
			if denied.Code != 503 || strings.Contains(denied.Body.String(), "Sample") || strings.Contains(denied.Body.String(), "\"current\"") {
				t.Fatalf("unsafe response %d", denied.Code)
			}
		})
	}
}

func TestAssetEditFailureBeforeCommitLeavesOriginalIntact(t *testing.T) {
	auth := &creationAuthority{}
	f := startProjectHTTP(t, auth, nil)
	project := f.createUploadProject(t)
	path := project + "/assets"
	for _, method := range []string{"PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			uploaded := f.call("POST", path, multipartUpload(t, false, []string{method + ".json"}, []string{"{}"}, "other"))
			var item storage.CatalogAsset
			if uploaded.Code != 200 || json.Unmarshal(uploaded.Body.Bytes(), &item) != nil || item.ID == "" {
				t.Fatal("upload", uploaded.Code)
			}
			url := path + "/" + item.ID
			var body any = map[string]any{"expectedRevision": 0, "displayName": "Updated"}
			if method == "DELETE" {
				url += "?expected_revision=0"
				body = nil
			}
			for _, stage := range []int32{3, 4} {
				auth.calls.Store(0)
				auth.unavailableAt.Store(stage)
				result := f.call(method, url, body)
				auth.unavailableAt.Store(0)
				var originals, pins int
				if err := f.adb.QueryRow("SELECT (SELECT count(*) FROM visual_assets WHERE id=? AND revision=0), (SELECT count(*) FROM asset_prepared_pins)", item.ID).Scan(&originals, &pins); err != nil {
					t.Fatal(err)
				}
				if result.Code != 503 || originals != 1 || pins != 0 {
					t.Fatalf("check %d: response %d, originals %d, prepared %d", stage, result.Code, originals, pins)
				}
			}
			auth.calls.Store(0)
			auth.unavailableAt.Store(5)
			success := f.call(method, url, body)
			auth.unavailableAt.Store(0)
			if success.Code != 200 {
				t.Fatalf("confirmed edit %d: %s", success.Code, success.Body)
			}
		})
	}
}

func TestASRSettingsCommitRequiresCurrentSession(t *testing.T) {
	auth := &creationAuthority{}
	f := startProjectHTTP(t, auth, nil)
	path := f.createUploadProject(t) + "/assets/asr/settings"
	patch := map[string]any{"expectedRevision": 0, "defaultLanguage": "ja"}
	for _, at := range []int32{3, 4} {
		auth.calls.Store(0)
		auth.unavailableAt.Store(at)
		result := f.call("PATCH", path, patch)
		auth.unavailableAt.Store(0)
		read := f.call("GET", path, nil)
		var settings storage.ASRSettings
		if json.Unmarshal(read.Body.Bytes(), &settings) != nil || result.Code != 503 || read.Code != 200 || settings.Revision != 0 || settings.Language != "auto" {
			t.Fatalf("check %d: PATCH %d GET %d %+v", at, result.Code, read.Code, settings)
		}
	}
	auth.calls.Store(0)
	auth.unavailableAt.Store(5)
	result := f.call("PATCH", path, patch)
	var settings storage.ASRSettings
	if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &settings) != nil || settings.Revision != 1 || settings.Language != "ja" {
		t.Fatalf("commit %d: %s", result.Code, result.Body)
	}
}
