package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"github.com/future-props-lab/galgame-workshop/internal/packaging"
)

type OverviewItem struct {
	CatalogAsset
	StoryAssetID *string           `json:"story_asset_id"`
	Role         *string           `json:"story_role"`
	Characters   []string          `json:"bound_character_ids"`
	Count        int               `json:"reference_count"`
	References   []document.Object `json:"references"`
	Orphaned     bool              `json:"orphaned"`
	Missing      bool              `json:"missing"`
}
type MissingAsset struct {
	StoryID    string            `json:"story_asset_id"`
	FileID     string            `json:"file_id"`
	Role       string            `json:"story_role"`
	References []document.Object `json:"references"`
	Missing    bool              `json:"missing"`
}
type AssetOverview struct {
	Items        []OverviewItem    `json:"items"`
	Missing      []MissingAsset    `json:"missing_items"`
	Bytes        int64             `json:"totalBytes"`
	Referenced   int               `json:"referencedCount"`
	Orphaned     int               `json:"orphanedCount"`
	PackageBytes int64             `json:"estimatedPackageBytes"`
	Distribution map[string]int    `json:"typeDistribution"`
	Largest      []string          `json:"largestAssetIds"`
	Health       map[string]string `json:"moduleHealth"`
}

var roleCategory = map[string]string{"characterPortrait": "character", "sceneLayer": "scene", "dialogueAvatar": "character", "characterOverlay": "character", "storyCg": "cg", "backgroundMusic": "bgm", "ambientSound": "ambient", "soundEffect": "sfx", "voiceSample": "voice", "voiceLine": "voice", "timelineMaster": "voice", "video": "video"}

func overlayCatalog(a assets.Asset, m CatalogAsset, exists bool) CatalogAsset {
	view := catalogAsset(a)
	if !exists {
		return view
	}
	view.Category, view.Path, view.Policy, view.SHA = m.Category, m.Path, m.Policy, m.SHA
	view.Width, view.Height, view.Duration = m.Width, m.Height, m.Duration
	view.Transcript, view.Language, view.TranscriptStatus, view.TranscriptSource, view.TranscriptRevision, view.Segments = m.Transcript, m.Language, m.TranscriptStatus, m.TranscriptSource, m.TranscriptRevision, m.Segments
	return view
}
func meaningful(refs []document.Object) []document.Object {
	out := []document.Object{}
	for _, r := range refs {
		if r["kind"] != "storyAsset" {
			out = append(out, r)
		}
	}
	return out
}
func buildOverview(doc *document.Document, originals []assets.Asset, metadata map[string]CatalogAsset, packageBytes int64) AssetOverview {
	out := AssetOverview{Items: []OverviewItem{}, Missing: []MissingAsset{}, Distribution: map[string]int{}, Largest: []string{}, Health: map[string]string{}, PackageBytes: packageBytes}
	storyByFile := map[string]document.Object{}
	refs := map[string][]document.Object{}
	if doc != nil {
		for _, a := range documentAssets(*doc) {
			storyByFile[a["fileId"].(string)] = a
		}
		refs = doc.AssetReferences()
	}
	rowIDs := map[string]bool{}
	for _, a := range originals {
		m, has := metadata[a.ID]
		view := overlayCatalog(a, m, has)
		story := storyByFile[a.ID]
		locations := meaningful(refs[a.ID])
		item := OverviewItem{CatalogAsset: view, Characters: []string{}, References: locations, Count: len(locations), Orphaned: story == nil || len(locations) == 0}
		if story != nil {
			id, role := story["id"].(string), story["role"].(string)
			item.StoryAssetID, item.Role = &id, &role
			if !has {
				if category, ok := roleCategory[role]; ok {
					item.Category = category
				}
			}
		}
		for _, r := range locations {
			if id, ok := r["characterId"].(string); ok {
				item.Characters = append(item.Characters, id)
			}
		}
		slices.Sort(item.Characters)
		item.Characters = slices.Compact(item.Characters)
		rowIDs[a.ID] = true
		out.Bytes += a.ByteSize
		out.Distribution[item.Category]++
		if item.Count > 0 {
			out.Referenced++
		}
		if item.Orphaned {
			out.Orphaned++
		}
		out.Items = append(out.Items, item)
	}
	if doc == nil {
		return out
	}
	for _, a := range documentAssets(*doc) {
		id := a["fileId"].(string)
		if !rowIDs[id] {
			out.Missing = append(out.Missing, MissingAsset{a["id"].(string), id, a["role"].(string), meaningful(refs[id]), true})
		}
	}
	indices := make([]int, len(out.Items))
	for i := range indices {
		indices[i] = i
	}
	sort.SliceStable(indices, func(i, j int) bool { return out.Items[indices[i]].Bytes > out.Items[indices[j]].Bytes })
	for _, i := range indices[:min(5, len(indices))] {
		out.Largest = append(out.Largest, out.Items[i].ID)
	}
	for _, category := range []string{"character", "scene", "cg", "bgm", "sfx", "voice", "video"} {
		health := "ready"
		for _, missing := range out.Missing {
			if roleCategory[missing.Role] == category {
				health = "error"
				break
			}
		}
		out.Health[category] = health
	}
	return out
}

func (s *Store) Overview(ctx context.Context, owner, id string) (AssetOverview, error) {
	var out AssetOverview
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settleFileChanges(ctx, owner, id, ""); err != nil {
		return out, err
	}
	if _, err := project(ctx, s.db, owner, id); err != nil {
		return out, err
	}
	var raw string
	var doc *document.Document
	err := s.db.QueryRowContext(ctx, "SELECT document FROM galgame_story_documents WHERE project_id=?", id).Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return out, err
	}
	if err == nil {
		d, err := document.Normalize(json.RawMessage(raw))
		if err != nil {
			return out, fault.New(422, "invalid_story_document", "已保存的故事文档格式无效，原文未修改")
		}
		doc = &d
	}
	ids := []string{}
	if doc != nil {
		ids = fileIDs(*doc)
	}
	originals, err := s.files.StoryFiles(ctx, owner, id, ids)
	if err != nil {
		return out, err
	}
	sort.SliceStable(originals, func(i, j int) bool {
		a, b := originals[i], originals[j]
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return a.CreatedAt > b.CreatedAt
	})
	metadata, err := s.catalogMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	packageBytes := int64(0)
	if doc != nil {
		files := []packaging.File{}
		for _, a := range originals {
			var m *packaging.Metadata
			if v, ok := metadata[a.ID]; ok {
				m = &packaging.Metadata{Policy: v.Policy, Path: v.Path, Duration: v.Duration}
			}
			exists := false
			f, _, err := s.files.Content(ctx, owner, a.ID)
			if err == nil {
				exists = true
				if err := f.Close(); err != nil {
					return out, err
				}
			} else {
				var public *fault.Error
				if !os.IsNotExist(err) && !(errors.As(err, &public) && (public.Code == "asset_integrity" || public.Code == "not_found")) {
					return out, err
				}
			}
			files = append(files, packaging.File{ID: a.ID, Filename: a.OriginalFilename, DisplayName: a.DisplayName, Kind: a.Kind, Bytes: a.ByteSize, Exists: exists, Metadata: m})
		}
		packageBytes = packaging.Build(*doc, files).Bytes
	}
	return buildOverview(doc, originals, metadata, packageBytes), nil
}
