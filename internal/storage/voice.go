package storage

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/galgame-workshop/internal/document"
	"sort"
)

func (s *Store) MatchVoices(ctx context.Context, owner, id string, options document.VoiceOptions) (document.VoiceMatches, error) {
	var out document.VoiceMatches
	if err := s.resumeProjectUploads(ctx, owner, id); err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, doc, err := load(ctx, s.db, owner, id)
	if err != nil {
		return out, err
	}
	if current.Revision != options.Expected {
		return out, fault.Revision(options.Expected, current.Revision, current)
	}
	originals, err := s.files.StoryCatalog(ctx, owner, id, "")
	if err != nil {
		return out, err
	}
	metadata, err := s.catalogMetadata(ctx, id)
	if err != nil {
		return out, err
	}
	requested := map[string]bool{}
	if options.AssetIDs != nil {
		for _, key := range *options.AssetIDs {
			requested[key] = true
		}
	}
	voices := []document.Voice{}
	for _, a := range originals {
		m, ok := metadata[a.ID]
		if !ok || m.Category != "voice" || m.TranscriptStatus != "ready" || (options.AssetIDs != nil && !requested[a.ID]) {
			continue
		}
		text := ""
		if m.Transcript != nil {
			text = *m.Transcript
		}
		voices = append(voices, document.Voice{ID: a.ID, Name: a.DisplayName, Transcript: text})
	}
	sort.SliceStable(voices, func(i, j int) bool { return voices[i].Name < voices[j].Name })
	candidate, out, err := doc.MatchVoices(ctx, voices, options)
	if err != nil {
		return out, err
	}
	saved, err := s.save(ctx, owner, id, options.Expected, candidate, nil, "")
	if err != nil {
		return document.VoiceMatches{}, err
	}
	out.Revision = saved.Revision
	return out, nil
}
