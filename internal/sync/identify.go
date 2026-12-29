package sync

import (
	"context"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// Identify finds what a playback event refers to, under the same checks the
// history goes through. A reason means it is not certain enough to be sent.
// It writes nothing at SIMKL. Not safe for concurrent use with a cycle.
func (e *Engine) Identify(ctx context.Context, contentType, videoID string) (simkl.Play, domain.Reason, error) {
	w := mapping.ParseVideo(contentType, videoID)
	w.WatchedAtMS = e.Now().UnixMilli()
	t, reason := mapping.Normalize(w, e.Now())
	if reason != "" {
		return simkl.Play{}, reason, nil
	}
	it := store.Item{WatchedItem: w}
	p := &pass{Engine: e, rep: &Report{Held: map[domain.Reason]int{}, HeldKeys: map[string]domain.Reason{}}}
	entries, err := p.resolve(ctx, []*entry{{item: it, target: t}})
	if err == nil {
		entries, err = p.checkEpisodes(ctx, entries)
	}
	if err != nil {
		return simkl.Play{}, "", err
	}
	if len(entries) == 0 {
		return simkl.Play{}, p.rep.HeldKeys[it.Key()], nil
	}
	en := entries[0]
	return simkl.Play{SimklID: en.title.SimklID, Kind: en.target.Title.Kind, Season: en.target.Season, Episode: en.target.Episode}, "", nil
}
