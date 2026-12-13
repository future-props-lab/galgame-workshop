package httpapi

import (
	"encoding/json"
	"path"
	"testing"

	"github.com/future-props-lab/galgame-workshop/internal/storage"
)

func (f *projectHTTP) createUploadProject(t *testing.T) string {
	t.Helper()
	const base = "/v1/galgame-workshop/projects"
	created := f.call("POST", base, map[string]string{"title": "Upload"})
	var p storage.Project
	if created.Code != 200 || json.Unmarshal(created.Body.Bytes(), &p) != nil || p.ID == "" {
		t.Fatal("create", created.Code)
	}
	return base + "/" + p.ID
}

func TestFailedUploadReleasesUnusedReservation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		batch bool
		at    int32
	}{
		{"reservation", false, 2},
		{"single before staging", false, 3},
		{"batch before staging", true, 3},
		{"batch after staging", true, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &creationAuthority{}
			f := startProjectHTTP(t, auth, nil)
			project := f.createUploadProject(t)
			target := project + "/assets"
			names, bodies := []string{"A.json"}, []string{"[]"}
			if tc.batch {
				target += "/batch"
				names = append(names, "B.json")
				bodies = append(bodies, "{}")
			}
			auth.calls.Store(0)
			auth.unavailableAt.Store(tc.at)
			w := f.call("POST", target, multipartUpload(t, tc.batch, names, bodies, "other"))
			auth.unavailableAt.Store(0)
			if w.Code != 503 {
				t.Fatalf("upload %d: %s", w.Code, w.Body)
			}
			var state, assertion string
			if err := f.db.QueryRow("SELECT state,assertion FROM galgame_upload_intakes WHERE project_id=?", path.Base(project)).Scan(&state, &assertion); err != nil || state != "rejected" || assertion != "" {
				t.Errorf("unused intake %q, %v", state, err)
			}
			var published int
			if err := f.adb.QueryRow("SELECT count(*) FROM asset_galgame_upload_receipts WHERE project_id=?", path.Base(project)).Scan(&published); err != nil || published != 0 {
				t.Fatal("unexpected publication", published, err)
			}
			if deleted := f.call("DELETE", project+"?expected_revision=0", nil); deleted.Code != 200 {
				t.Errorf("delete %d: %s", deleted.Code, deleted.Body)
			}
		})
	}
}

func TestPublishedUploadWithInvalidOutputRequiresConfirmation(t *testing.T) {
	f := startProjectHTTP(t, &creationAuthority{}, nil)
	project := f.createUploadProject(t)
	// Keep valid JSON that cannot be used as the list required by the response schema.
	if _, err := f.db.Exec("CREATE TRIGGER corrupt_output AFTER INSERT ON galgame_asset_metadata BEGIN UPDATE galgame_asset_metadata SET transcript_segments='{}' WHERE asset_id=NEW.asset_id; END"); err != nil {
		t.Fatal(err)
	}
	response := f.call("POST", project+"/assets/batch", multipartUpload(t, true, []string{"A.json"}, []string{"{}"}, "other"))
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM galgame_upload_intakes WHERE state='settled' AND receipt IS NOT NULL").Scan(&count); err != nil || count != 1 {
		t.Fatal("expected a committed upload", count, err)
	}
	var problem struct{ Code string }
	if response.Code != 503 || json.Unmarshal(response.Body.Bytes(), &problem) != nil || problem.Code != "upload_unconfirmed" {
		t.Fatalf("reported a published batch as an input failure or a success: %d %s", response.Code, response.Body)
	}
}
