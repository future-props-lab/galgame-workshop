package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/galgame-workshop/internal/contracts"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/packaging"
	"os"
	"reflect"
	"testing"
)

func TestProviderOverviewAggregationOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-overviews.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			Name     string
			Document document.Object
			Expected json.RawMessage
			Files    []struct {
				File struct {
					packaging.File
					MIME     string `json:"mime_type"`
					Revision int64  `json:"revision"`
					Created  string `json:"created_at"`
					Updated  string `json:"updated_at"`
				}
				Metadata *struct {
					packaging.Metadata
					Category string `json:"category"`
				}
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) != 61 {
		t.Fatal("incomplete overview corpus")
	}
	for _, sample := range corpus.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			var doc *document.Document
			if sample.Document != nil {
				d, err := document.Normalize(sample.Document)
				if err != nil {
					t.Fatal(err)
				}
				doc = &d
			}
			originals := []assets.Asset{}
			metadata := map[string]CatalogAsset{}
			files := []packaging.File{}
			for _, input := range sample.Files {
				f := input.File
				files = append(files, f.File)
				originals = append(originals, assets.Asset{ID: f.ID, OriginalFilename: f.Filename, DisplayName: f.DisplayName, Kind: f.Kind, MIMEType: f.MIME, ByteSize: f.Bytes, Revision: f.Revision, CreatedAt: f.Created, UpdatedAt: f.Updated})
				if m := input.Metadata; m != nil {
					files[len(files)-1].Metadata = &m.Metadata
					metadata[f.ID] = CatalogAsset{Category: m.Category, Path: m.Path, Policy: m.Policy, Duration: m.Duration, TranscriptStatus: "pending", Segments: json.RawMessage("[]")}
				}
			}
			size := int64(0)
			if doc != nil {
				size = packaging.Build(*doc, files).Bytes
			}
			out := buildOverview(doc, originals, metadata, size)
			encoded, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err = contracts.Project("GalgameAssetOverviewOut", encoded)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if json.Unmarshal(encoded, &got) != nil || json.Unmarshal(sample.Expected, &want) != nil {
				t.Fatal("invalid oracle JSON")
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("overview differs from source\ngot %s\nwant %s", encoded, sample.Expected)
			}
		})
	}
}

func TestOverviewKeepsDeclaredLibraryScopeAndRejectsUnreadableStory(t *testing.T) {
	s, db, adb := fixture(t)
	p := mustCreate(t, s)
	ctx := context.Background()
	addFile(t, adb, "declared", "owner")
	addFile(t, adb, "unrelated", "owner")
	if _, err := s.Put(ctx, "owner", p.ID, 0, assetDoc(t, "declared"), context.Context.Err); err != nil {
		t.Fatal(err)
	}
	out, err := s.Overview(ctx, "owner", p.ID)
	if err != nil || len(out.Items) != 1 || out.Items[0].ID != "declared" || !out.Items[0].Orphaned || out.PackageBytes != 0 {
		t.Fatal("unrelated library file entered project overview", err)
	}
	if _, err := s.Overview(ctx, "other", p.ID); err == nil {
		t.Fatal("foreign overview accepted")
	}
	if _, err := db.Exec("UPDATE galgame_story_documents SET document='[' WHERE project_id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Overview(ctx, "owner", p.ID); err == nil {
		t.Fatal("invalid saved story silently ignored")
	}
	var saved string
	if err := db.QueryRow("SELECT document FROM galgame_story_documents WHERE project_id=?", p.ID).Scan(&saved); err != nil || saved != "[" {
		t.Fatal("overview rewrote invalid story", err)
	}
}
