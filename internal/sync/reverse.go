package sync

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// reverseBatch bounds what one run adds to Nuvio; the rest waits for the next.
const reverseBatch = 20

// ErrReverseNotStarted: there is no starting point yet, so nothing is "new".
var ErrReverseNotStarted = errors.New("sync: ainda não há ponto de partida; ligue REVERSE_MODE no worker")

// Why something watched at SIMKL is not taken to Nuvio.
const (
	skipOld       domain.Reason = "before_start"
	skipTitle     domain.Reason = "title_not_in_profile"
	skipAmbiguous domain.Reason = "ambiguous_title"
	skipOther     domain.Reason = "maps_to_another_item"
)

// ReverseOptions of one run.
type ReverseOptions struct {
	Apply bool
	Only  string // restrict to one key; the position is then not advanced
	Loop  bool   // unattended: may set the starting point, and skips a repeated preview
}

// Addition is an item that is, or would be, added to Nuvio.
type Addition struct {
	Key       string
	SimklID   int64
	WatchedAt time.Time
}

// ReverseReport is the outcome of a run.
type ReverseReport struct {
	Started   bool // only the starting point was set
	Unchanged bool
	Planned   []Addition
	Written   int
	Remaining int
	Skipped   map[domain.Reason]int
}

type addition struct {
	entry *entry
	title string
	want  simkl.Play
}

// Reverse takes to Nuvio what was watched at SIMKL after the starting point and
// is missing from the profile (ADR-0016). It only ever adds absent keys.
func (e *Engine) Reverse(ctx context.Context, opt ReverseOptions) (*ReverseReport, error) {
	if opt.Apply && e.Mode == config.Preview {
		return nil, ErrPreviewOnly
	}
	release, err := e.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	id := e.Binding.ID()
	b, err := e.Store.LoadBinding(ctx, id)
	if err != nil {
		return nil, err
	}
	if e.Mode == config.FutureOnly && !b.HasBaseline {
		return nil, ErrBaselineMissing
	}
	st, err := e.Store.LoadReverse(ctx, id)
	if err != nil {
		return nil, err
	}
	if st.Since == "" && !opt.Loop {
		return nil, ErrReverseNotStarted
	}
	if err := e.Dest.VerifyAccount(ctx); err != nil {
		return nil, err
	}
	// Read before the changes, so that nothing falls between the two.
	last, err := e.Dest.LastActivity(ctx)
	if err != nil {
		return nil, err
	}
	rep := &ReverseReport{Skipped: map[domain.Reason]int{}}
	if st.Since == "" {
		rep.Started = true
		return rep, e.Store.SaveReverse(ctx, id, store.Reverse{Since: last, StartedAt: e.Now()})
	}
	if last == st.Since || (opt.Loop && !opt.Apply && last == e.reversed) {
		rep.Unchanged = true
		return rep, nil
	}
	changes, err := e.Dest.Changes(ctx, st.Since)
	if err != nil {
		return nil, err
	}
	if err := e.verifySource(ctx); err != nil {
		return nil, err
	}
	snap, err := e.readHistory(ctx)
	if err != nil {
		return nil, err
	}
	adds, err := e.missing(ctx, opt, st, changes, snap, rep)
	if err != nil {
		return nil, err
	}
	if adds, err = e.verified(ctx, adds, rep); err != nil {
		return nil, err
	}
	for _, a := range adds {
		rep.Planned = append(rep.Planned, Addition{a.entry.item.Key(), a.want.SimklID, time.UnixMilli(a.entry.item.WatchedAtMS).UTC()})
	}
	if !opt.Apply {
		if opt.Loop {
			e.reversed = last
		}
		return rep, nil
	}
	if len(adds) > 0 {
		if err := e.add(ctx, adds, snap, rep); err != nil {
			return rep, err
		}
	}
	if opt.Only != "" || rep.Remaining > 0 {
		return rep, nil // the same changes are read again
	}
	st.Since = last
	return rep, e.Store.SaveReverse(ctx, id, st)
}

type content struct{ id, typ string }

// missing lists the new watches that the profile lacks, under the content IDs
// the profile already uses. An item it once had and lost is not missing: the
// person unmarked it.
func (e *Engine) missing(ctx context.Context, opt ReverseOptions, st store.Reverse, changes []simkl.Change, snap *nuvio.Snapshot, rep *ReverseReport) ([]*addition, error) {
	known, err := e.Store.Items(ctx, e.Binding.ID())
	if err != nil {
		return nil, err
	}
	plays, err := e.Store.Plays(ctx, e.Binding.ID())
	if err != nil {
		return nil, err
	}
	had := map[string]bool{}
	byID := map[string]map[string]string{} // "imdb:tt1" to content ID to type
	learn := func(external string, c content) {
		if byID[external] == nil {
			byID[external] = map[string]string{}
		}
		byID[external][c.id] = c.typ
	}
	see := func(w domain.WatchedItem) {
		had[w.Key()] = true
		if provider, ext, reason := mapping.ParseID(w.ContentID); reason == "" {
			learn(provider+":"+ext, content{w.ContentID, w.ContentType})
		}
	}
	for _, it := range known {
		see(it.WatchedItem)
	}
	for _, w := range snap.Items {
		see(w)
	}
	for _, p := range plays {
		learn(fmt.Sprintf("simkl:%d", p.SimklID), content{p.ContentID, p.ContentType})
	}

	start := st.StartedAt.Truncate(time.Second) // SIMKL keeps whole seconds
	var out []*addition
	planned := map[string]bool{}
	for _, ch := range changes {
		watches := ch.Episodes
		if ch.Kind == domain.Movie {
			watches = []simkl.WatchedEpisode{{At: ch.WatchedAt}}
		}
		var fresh []simkl.WatchedEpisode
		for _, w := range watches {
			if w.At.Before(start) || w.At.After(e.Now().Add(time.Hour)) {
				if !w.At.IsZero() {
					rep.Skipped[skipOld]++
				}
				continue
			}
			fresh = append(fresh, w)
		}
		if len(fresh) == 0 {
			continue
		}
		matches := map[string]string{}
		for id, typ := range byID[fmt.Sprintf("simkl:%d", ch.SimklID)] {
			matches[id] = typ
		}
		for provider, ext := range ch.IDs {
			for id, typ := range byID[provider+":"+ext] {
				matches[id] = typ
			}
		}
		if len(matches) != 1 {
			reason := skipTitle
			if len(matches) > 1 {
				reason = skipAmbiguous
			}
			rep.Skipped[reason] += len(fresh)
			continue
		}
		var c content
		for id, typ := range matches {
			c = content{id, typ}
		}
		var catalog []simkl.AnimeEpisode
		if provider, _, _ := mapping.ParseID(c.id); ch.Kind == domain.Anime && provider != "kitsu" {
			if catalog, err = e.Dest.AnimeEpisodes(ctx, ch.SimklID); err != nil {
				return nil, err
			}
		}
		for _, w := range fresh {
			item, ok := toNuvio(c, ch.Kind, w, catalog)
			if !ok {
				rep.Skipped[domain.ReasonNumberingUnverified]++
				continue
			}
			key := item.Key()
			if had[key] || planned[key] || opt.Only != "" && key != opt.Only {
				continue
			}
			t, reason := mapping.Normalize(item, e.Now())
			if reason != "" {
				rep.Skipped[reason]++
				continue
			}
			planned[key] = true
			want := simkl.Play{SimklID: ch.SimklID, Kind: ch.Kind, Season: w.Season, Episode: w.Episode}
			out = append(out, &addition{&entry{item: store.Item{WatchedItem: item}, target: t}, ch.Title, want})
		}
	}
	return out, nil
}

// toNuvio proposes how the apps number an episode. It is only a proposal:
// verified maps it back and accepts nothing but the same episode.
func toNuvio(c content, kind domain.Kind, w simkl.WatchedEpisode, catalog []simkl.AnimeEpisode) (domain.WatchedItem, bool) {
	item := domain.WatchedItem{ContentID: c.id, ContentType: c.typ, WatchedAtMS: w.At.UnixMilli()}
	if kind == domain.Movie {
		return item, true
	}
	season, episode := w.Season, w.Episode
	if catalog != nil {
		found := false
		for _, ep := range catalog {
			if ep.Number == w.Episode && !ep.Special && ep.TMDB != nil && ep.TVDB != nil && *ep.TMDB == *ep.TVDB {
				season, episode, found = ep.TMDB.Season, ep.TMDB.Episode, true
			}
		}
		if !found {
			return item, false
		}
	}
	item.Season, item.Episode = &season, &episode
	return item, true
}

// verified keeps the additions that the normal sync would send back to exactly
// the item they came from. That is what makes a loop impossible.
func (e *Engine) verified(ctx context.Context, adds []*addition, rep *ReverseReport) ([]*addition, error) {
	if len(adds) == 0 {
		return nil, nil
	}
	p := &pass{Engine: e, rep: &Report{Held: map[domain.Reason]int{}, HeldKeys: map[string]domain.Reason{}}}
	byEntry := map[*entry]*addition{}
	var entries []*entry
	for _, a := range adds {
		byEntry[a.entry] = a
		entries = append(entries, a.entry)
	}
	entries, err := p.resolve(ctx, entries)
	if err != nil {
		return nil, err
	}
	if err := e.keepLease(ctx); err != nil {
		return nil, err
	}
	if entries, err = p.checkEpisodes(ctx, entries); err != nil {
		return nil, err
	}
	rep.Remaining += p.rep.Deferred
	for reason, n := range p.rep.Held {
		rep.Skipped[reason] += n
	}
	var out []*addition
	for _, en := range entries {
		a := byEntry[en]
		got := simkl.Play{SimklID: en.title.SimklID, Kind: en.target.Title.Kind, Season: en.target.Season, Episode: en.target.Episode}
		if got != a.want {
			rep.Skipped[skipOther]++
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].entry.item.WatchedAtMS < out[j].entry.item.WatchedAtMS })
	// Cut only now: refused items must not take the place of good ones forever.
	if len(out) > reverseBatch {
		rep.Remaining += len(out) - reverseBatch
		out = out[:reverseBatch]
	}
	return out, nil
}

// add writes to Nuvio and believes only what Nuvio then shows.
func (e *Engine) add(ctx context.Context, adds []*addition, before *nuvio.Snapshot, rep *ReverseReport) error {
	rows := make([]nuvio.NewWatch, len(adds))
	for i, a := range adds {
		rows[i] = nuvio.NewWatch{WatchedItem: a.entry.item.WatchedItem, Title: a.title}
	}
	if err := e.keepLease(ctx); err != nil {
		return err
	}
	if err := e.verifySource(ctx); err != nil {
		return err
	}
	// The write replaces rows that exist, so nothing may have changed since the
	// history was read. Without a cursor there is no way to know.
	cur, err := e.Source.HistoryCursor(ctx, e.Binding.NuvioProfileIndex)
	if err != nil {
		return err
	}
	if !cur.Valid || cur != before.Cursor {
		return errHistoryMoved
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeDeadline)
	defer cancel()
	if err := e.Source.AddWatched(ctx, e.Binding.NuvioProfileIndex, rows); err != nil {
		return fmt.Errorf("escrita no Nuvio sem confirmação; será conferida antes de repetir: %w", err)
	}
	after, err := e.readHistory(ctx)
	if err != nil {
		return fmt.Errorf("escrita no Nuvio enviada, confirmação pendente: %w", err)
	}
	// Remembered at once: an addition unmarked before the next cycle must not
	// come back.
	if err := e.Store.SaveSnapshot(ctx, e.Binding.ID(), after.Items, after.Cursor.Value, after.Cursor.Valid, false); err != nil {
		return err
	}
	dates := map[string]int64{}
	for _, w := range after.Items {
		dates[w.Key()] = w.WatchedAtMS
	}
	for _, r := range rows {
		if dates[r.Key()] == r.WatchedAtMS {
			rep.Written++
		}
	}
	changed := 0
	for _, w := range before.Items {
		if at, ok := dates[w.Key()]; !ok || at != w.WatchedAtMS {
			changed++
		}
	}
	if changed > 0 { // somebody using the app at that moment, or a different contract
		e.Log.Warn("outros itens do Nuvio mudaram durante a escrita", "binding", e.Binding.Name, "items", changed)
	}
	if rep.Written != len(rows) {
		return fmt.Errorf("sync: o Nuvio confirmou %d de %d itens", rep.Written, len(rows))
	}
	return nil
}
