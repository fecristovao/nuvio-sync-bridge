// Package sync moves finished items from Nuvio to SIMKL.
//
// The rule behind every step: the destination is asked before each write and
// again after it, and only what it confirms is recorded as synced. There is no
// exactly-once guarantee; repeating a cycle is safe instead.
package sync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

var (
	// ErrBaselineMissing blocks future-only: the baseline was never created, or
	// the state was lost. It is never recreated silently.
	ErrBaselineMissing = errors.New("sync: baseline ausente; escritas bloqueadas até criar uma com 'sync --create-baseline'")
	ErrBaselineExists  = errors.New("sync: já existe baseline; use --replace-baseline para descartar as pendências")
	ErrBusy            = errors.New("sync: outra execução está em andamento para esta associação")
	ErrPreviewOnly     = errors.New("sync: SYNC_MODE=preview não permite escrita")
	ErrAnimeReadOnly   = errors.New("sync: a análise de anime não grava")
	ErrItemNotFound    = errors.New("sync: item não encontrado ou já sincronizado")
	errLeaseLost       = errors.New("sync: lease perdido; escrita cancelada")
	// errHistoryMoved: something was marked or unmarked since the snapshot.
	errHistoryMoved = errors.New("sync: o histórico mudou antes da escrita")
)

const (
	leaseTTL      = 2 * time.Minute
	fullRefresh   = 24 * time.Hour // re-read everything even if the cursor did not move
	writeBatch    = 50
	maxRejected   = 3 // refusals, or broken titles, per cycle before suspecting the contract
	writeDeadline = 90 * time.Second
	// newTitles bounds /redirect lookups per cycle, which SIMKL forbids in bulk.
	newTitles = 20

	staticRetry     = 7 * 24 * time.Hour // depends on our rules, not on time
	catalogRetry    = 24 * time.Hour     // the SIMKL catalog may be completed later
	unconfirmedBase = 15 * time.Minute
	titleTTL        = 30 * 24 * time.Hour
)

// Source is the Nuvio side.
type Source interface {
	VerifyProfile(ctx context.Context, account string, index int, id string) error
	HistoryCursor(ctx context.Context, profile int) (nuvio.Cursor, error)
	History(ctx context.Context, profile int) (*nuvio.Snapshot, error)
	AddWatched(ctx context.Context, profile int, items []nuvio.NewWatch) error
}

// Destination is the SIMKL side.
type Destination interface {
	VerifyAccount(ctx context.Context) error
	Resolve(ctx context.Context, ref domain.TitleRef) (domain.Title, error)
	ShowID(ctx context.Context, simklID int64, provider string) (string, error)
	AnimeDetail(ctx context.Context, simklID int64, provider string) (id, format string, err error)
	AnimeEpisodes(ctx context.Context, simklID int64) ([]simkl.AnimeEpisode, error)
	Episodes(ctx context.Context, simklID int64) (map[simkl.EpisodeRef]*simkl.EpisodeRef, error)
	Watched(ctx context.Context, titles []simkl.Lookup) ([]simkl.WatchState, error)
	AddHistory(ctx context.Context, ws []simkl.Watch) error
	LastActivity(ctx context.Context) (string, error)
	Changes(ctx context.Context, since string) ([]simkl.Change, error)
}

// Store keeps the state.
type Store interface {
	LoadBinding(ctx context.Context, id string) (store.Binding, error)
	Items(ctx context.Context, binding string) (map[string]store.Item, error)
	SaveSnapshot(ctx context.Context, binding string, items []domain.WatchedItem, cursor int64, cursorValid, asBaseline bool) error
	MarkSynced(ctx context.Context, binding string, keys []string) error
	SaveHolds(ctx context.Context, binding string, holds []store.Hold) error
	LoadTitle(ctx context.Context, r domain.TitleRef) (domain.Title, bool, error)
	SaveTitle(ctx context.Context, r domain.TitleRef, t domain.Title, expires time.Time) error
	SaveActivity(ctx context.Context, binding string, a store.Activity) error
	LoadReverse(ctx context.Context, binding string) (store.Reverse, error)
	SaveReverse(ctx context.Context, binding string, r store.Reverse) error
	Plays(ctx context.Context, binding string) ([]store.Play, error)
	AcquireLease(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	ReleaseLease(ctx context.Context, name, owner string) error
}

// Engine syncs one binding.
type Engine struct {
	Binding   config.Binding
	Mode      config.Mode
	MaxWrites int
	Source    Source
	Dest      Destination
	Store     Store
	Log       *slog.Logger
	Owner     string // unique per process
	Now       func() time.Time

	ReverseMode config.ReverseMode // what the runner does with changes made at SIMKL

	reversed  string        // last activity a looped reverse preview saw; memory only
	previewed store.Binding // what the last looped preview saw; memory only
}

// Options of one cycle.
type Options struct {
	Apply bool   // false plans without writing or advancing state
	Only  string // restrict to one item key
	Anime bool   // dry run over every Kitsu item, baseline and synced included
	Loop  bool   // unattended: skip a preview when nothing changed at Nuvio
	// Backfill restricts the run to the old items it selects. To write them,
	// Expect must be the number of items the dry run planned.
	Backfill *Filter
	Expect   int
}

// Planned is one item that is, or would be, written.
type Planned struct {
	Key       string
	SimklID   int64
	WatchedAt time.Time
}

// Report is the outcome of a cycle.
type Report struct {
	Unchanged      bool // nothing pending; SIMKL was not called
	Candidates     int
	AlreadyWatched int
	Planned        []Planned
	Written        int
	Deferred       int // left for a later cycle by a per-cycle limit
	Held           map[domain.Reason]int
	HeldKeys       map[string]domain.Reason
	Unresolved     int // titles left for a later run by the limit of lookups
}

// Cycle runs one pass and records how it went.
func (e *Engine) Cycle(ctx context.Context, opt Options) (*Report, error) {
	var act store.Activity
	rep, err := e.cycle(ctx, opt, &act)
	for _, notARun := range []error{ErrPreviewOnly, ErrAnimeReadOnly, ErrFilterRequired, ErrPlanChanged, ErrBusy, ErrItemNotFound, context.Canceled} {
		if errors.Is(err, notARun) {
			return rep, err
		}
	}
	switch {
	case err != nil:
		act.FailureAt, act.Failure = e.Now(), logging.Scrub(err.Error())
	case opt.Apply:
		act.Success = e.Now()
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if saveErr := e.Store.SaveActivity(saveCtx, e.Binding.ID(), act); saveErr != nil {
		e.Log.Warn("situação do ciclo não registrada", "error", saveErr)
	}
	return rep, err
}

func (e *Engine) cycle(ctx context.Context, opt Options, act *store.Activity) (*Report, error) {
	if opt.Apply && opt.Anime {
		return nil, ErrAnimeReadOnly
	}
	if opt.Apply && e.Mode == config.Preview {
		return nil, ErrPreviewOnly
	}
	if opt.Apply && opt.Backfill != nil && opt.Backfill.empty() {
		return nil, ErrFilterRequired
	}
	if opt.Apply {
		release, err := e.lock(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	if err := e.verifySource(ctx); err != nil {
		return nil, err
	}
	loopedPreview := opt.Loop && !opt.Apply
	var seen store.Binding
	if loopedPreview {
		var same bool
		var err error
		if seen, same, err = e.sameAsLastPreview(ctx); err != nil {
			return nil, err
		}
		if same {
			act.NuvioOK = e.Now()
			return &Report{Unchanged: true}, nil
		}
	}
	items, cursor, err := e.candidates(ctx, opt)
	if err != nil {
		return nil, err
	}
	act.NuvioOK = e.Now()
	rep := &Report{Candidates: len(items), Held: map[domain.Reason]int{}, HeldKeys: map[string]domain.Reason{}}
	if len(items) == 0 {
		if opt.Only != "" || opt.Backfill != nil {
			return nil, ErrItemNotFound
		}
		rep.Unchanged = true
		if loopedPreview {
			e.previewed = seen
		}
		return rep, nil
	}
	p := &pass{Engine: e, opt: opt, rep: rep, act: act, cursor: cursor}
	if err := p.run(ctx, items); err != nil {
		return rep, err
	}
	// Remembered only now: a failed or incomplete preview must run again.
	if loopedPreview && p.lookupsLeft == 0 {
		e.previewed = seen
	}
	return rep, nil
}

func (e *Engine) verifySource(ctx context.Context) error {
	return e.Source.VerifyProfile(ctx, e.Binding.NuvioAccountID, e.Binding.NuvioProfileIndex, e.Binding.NuvioProfileUUID)
}

// readHistory reads by index, so the profile behind that index is verified
// again before anyone uses the result.
func (e *Engine) readHistory(ctx context.Context) (*nuvio.Snapshot, error) {
	snap, err := e.Source.History(ctx, e.Binding.NuvioProfileIndex)
	if err != nil {
		return nil, err
	}
	return snap, e.verifySource(ctx)
}

// sameAsLastPreview keeps a looped preview from polling SIMKL, which its rules
// forbid. A backend without a cursor is previewed at most once an hour. The
// returned mark is for the caller to keep once the preview succeeds.
func (e *Engine) sameAsLastPreview(ctx context.Context) (store.Binding, bool, error) {
	cur, err := e.Source.HistoryCursor(ctx, e.Binding.NuvioProfileIndex)
	if err != nil {
		return store.Binding{}, false, err
	}
	last, age := e.previewed, e.Now().Sub(e.previewed.SnapshotAt)
	if cur.Valid == last.CursorValid && cur.Value == last.Cursor && (age < time.Hour || (cur.Valid && age < fullRefresh)) {
		return last, true, nil
	}
	return store.Binding{Cursor: cur.Value, CursorValid: cur.Valid, SnapshotAt: e.Now()}, false, nil
}

// CreateBaseline marks the current history as old, so that only later items
// are written.
func (e *Engine) CreateBaseline(ctx context.Context, replace bool) (int, error) {
	release, err := e.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	b, err := e.Store.LoadBinding(ctx, e.Binding.ID())
	if err != nil {
		return 0, err
	}
	if b.HasBaseline && !replace {
		return 0, ErrBaselineExists
	}
	if err := e.verifySource(ctx); err != nil {
		return 0, err
	}
	snap, err := e.readHistory(ctx)
	if err != nil {
		return 0, err
	}
	if err := e.keepLease(ctx); err != nil {
		return 0, err
	}
	return len(snap.Items), e.Store.SaveSnapshot(ctx, e.Binding.ID(), snap.Items, snap.Cursor.Value, snap.Cursor.Valid, true)
}

func (e *Engine) leaseName() string { return "sync:" + e.Binding.ID() }

func (e *Engine) lock(ctx context.Context) (func(), error) {
	ok, err := e.Store.AcquireLease(ctx, e.leaseName(), e.Owner, leaseTTL)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrBusy
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := e.Store.ReleaseLease(ctx, e.leaseName(), e.Owner); err != nil {
			e.Log.Warn("lease não liberado; vai expirar sozinho", "error", err)
		}
	}, nil
}

// keepLease renews the lock. Called before each slow step and each write.
func (e *Engine) keepLease(ctx context.Context) error {
	ok, err := e.Store.AcquireLease(ctx, e.leaseName(), e.Owner, leaseTTL)
	if err != nil {
		return err
	}
	if !ok {
		return errLeaseLost
	}
	return nil
}

// candidates returns the items this cycle should consider, newest first, and
// the history cursor they were read at.
func (e *Engine) candidates(ctx context.Context, opt Options) ([]store.Item, nuvio.Cursor, error) {
	var at nuvio.Cursor
	id, profile := e.Binding.ID(), e.Binding.NuvioProfileIndex
	b, err := e.Store.LoadBinding(ctx, id)
	if err != nil {
		return nil, at, err
	}
	if (e.Mode == config.FutureOnly || opt.Backfill != nil) && !b.HasBaseline && !opt.Anime {
		return nil, at, ErrBaselineMissing
	}

	var known map[string]store.Item
	if opt.Apply {
		fresh := false
		if b.CursorValid && e.Now().Sub(b.SnapshotAt) < fullRefresh {
			cur, err := e.Source.HistoryCursor(ctx, profile)
			if err != nil {
				return nil, at, err
			}
			fresh, at = cur.Valid && cur.Value == b.Cursor, cur
		}
		if !fresh {
			snap, err := e.readHistory(ctx)
			if err != nil {
				return nil, at, err
			}
			if err := e.keepLease(ctx); err != nil {
				return nil, at, err
			}
			if err := e.Store.SaveSnapshot(ctx, id, snap.Items, snap.Cursor.Value, snap.Cursor.Valid, false); err != nil {
				return nil, at, err
			}
			at = snap.Cursor
		}
		if known, err = e.Store.Items(ctx, id); err != nil {
			return nil, at, err
		}
	} else {
		// A dry run merges in memory and leaves the saved state alone.
		snap, err := e.readHistory(ctx)
		if err != nil {
			return nil, at, err
		}
		saved, err := e.Store.Items(ctx, id)
		if err != nil {
			return nil, at, err
		}
		known = make(map[string]store.Item, len(snap.Items))
		for _, w := range snap.Items {
			known[w.Key()] = store.Item{WatchedItem: w, State: saved[w.Key()].StateWhenSeen(w)}
		}
	}

	var out []store.Item
	for key, it := range known {
		if opt.Anime {
			if isKitsu(it) {
				out = append(out, it)
			}
			continue
		}
		if opt.Backfill != nil {
			if opt.Backfill.match(it, e.Now()) {
				out = append(out, it)
			}
			continue
		}
		if opt.Only != "" {
			// An explicitly named item ignores baseline and schedule.
			if key == opt.Only && it.State != store.Synced && it.State != store.Withdrawn {
				out = append(out, it)
			}
			continue
		}
		wanted := it.State == store.Pending || (it.State == store.Baseline && e.Mode == config.Backfill)
		due := !it.RetryAt.After(e.Now()) || e.heldByOldVersion(it)
		if wanted && (!opt.Apply || due) {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WatchedAtMS != out[j].WatchedAtMS {
			return out[i].WatchedAtMS > out[j].WatchedAtMS
		}
		return out[i].Key() < out[j].Key()
	})
	return out, at, nil
}

func isKitsu(it store.Item) bool {
	provider, _, _ := mapping.ParseID(it.ContentID)
	return provider == "kitsu"
}

// heldByOldVersion finds items that v0.1.0-rc.1 held because it had no support
// for anime. This version never gives them that reason, so each is freed once.
func (e *Engine) heldByOldVersion(it store.Item) bool {
	if it.Reason != domain.ReasonAnime {
		return false
	}
	t, reason := mapping.Normalize(it.WatchedItem, e.Now())
	return reason == "" && (t.Title.Kind == domain.Anime || t.Title.Kind == domain.Episode && t.Title.Provider == "imdb")
}

// pass is the working state of one cycle.
type pass struct {
	*Engine
	opt   Options
	rep   *Report
	holds []store.Hold
	act   *store.Activity

	cursor      nuvio.Cursor // history position the items came from
	rejected    int
	broken      int
	lookupsLeft int // titles left unresolved by the per-cycle limit
}

type entry struct {
	item   store.Item
	target domain.Target
	title  domain.Title
}

func (p *pass) hold(it store.Item, r domain.Reason, after time.Duration) {
	p.rep.Held[r]++
	p.rep.HeldKeys[it.Key()] = r
	p.holds = append(p.holds, store.Hold{Key: it.Key(), Reason: r, RetryAt: p.Now().Add(after)})
}

func (p *pass) run(ctx context.Context, items []store.Item) error {
	err := p.process(ctx, items)
	if !p.opt.Apply {
		return err
	}
	// Holds already decided are worth keeping even when a later step failed.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(err, p.Store.SaveHolds(saveCtx, p.Binding.ID(), p.holds))
}

func (p *pass) process(ctx context.Context, items []store.Item) error {
	var entries []*entry
	for _, it := range items {
		t, reason := mapping.Normalize(it.WatchedItem, p.Now())
		if reason != "" {
			p.hold(it, reason, staticRetry)
			continue
		}
		entries = append(entries, &entry{item: it, target: t})
	}
	if len(entries) == 0 {
		return nil
	}
	manual := p.opt.Anime || p.opt.Backfill != nil // looks at everything selected
	if len(entries) > p.MaxWrites && !manual {
		p.rep.Deferred += len(entries) - p.MaxWrites
		entries = entries[:p.MaxWrites]
	}
	if err := p.Dest.VerifyAccount(ctx); err != nil {
		return err
	}
	entries, err := p.resolve(ctx, entries)
	if err != nil {
		return err
	}
	if entries, err = p.checkEpisodes(ctx, entries); err != nil {
		return err
	}
	missing, err := p.reconcile(ctx, entries, false)
	if err != nil {
		return err
	}
	p.rep.Unresolved = p.lookupsLeft
	missing = p.dropTwins(missing)
	if p.opt.Backfill != nil && len(missing) > p.MaxWrites {
		p.rep.Deferred += len(missing) - p.MaxWrites
		missing = missing[:p.MaxWrites]
	}
	for _, en := range missing {
		p.rep.Planned = append(p.rep.Planned, Planned{Key: en.item.Key(), SimklID: en.title.SimklID, WatchedAt: en.target.WatchedAt})
	}
	if !p.opt.Apply {
		return nil
	}
	if p.opt.Backfill != nil && len(missing) != p.opt.Expect {
		return ErrPlanChanged
	}
	for start := 0; start < len(missing); start += writeBatch {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := p.write(ctx, missing[start:min(start+writeBatch, len(missing))])
		if errors.Is(err, errHistoryMoved) {
			// Not a failure: the next cycle reads the new history first.
			p.rep.Deferred += len(missing) - start
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// dropTwins leaves one item per destination episode. Nuvio may hold the same
// episode under two IDs; the other is found already watched in the next cycle.
func (p *pass) dropTwins(entries []*entry) []*entry {
	type place struct {
		id              int64
		season, episode int
	}
	seen := map[place]bool{}
	var out []*entry
	for _, en := range entries {
		at := place{en.title.SimklID, en.target.Season, en.target.Episode}
		if seen[at] {
			p.rep.Deferred++
			continue
		}
		seen[at] = true
		out = append(out, en)
	}
	return out
}

// titleFault reports whether err concerns one title rather than the service, so
// that the title can be held and the rest go on. Several in one cycle look like
// a contract change instead, and stop it.
func (p *pass) titleFault(err error) bool {
	if !httpx.IsKind(err, httpx.Invalid) && !httpx.IsKind(err, httpx.Contract) {
		return false
	}
	p.broken++
	return p.broken < maxRejected
}

// confirmSource is the last look at Nuvio before a write: same profile, and
// nothing marked or unmarked since the items were read.
func (p *pass) confirmSource(ctx context.Context) error {
	if err := p.verifySource(ctx); err != nil {
		return err
	}
	if !p.cursor.Valid {
		return nil
	}
	cur, err := p.Source.HistoryCursor(ctx, p.Binding.NuvioProfileIndex)
	if err != nil {
		return err
	}
	if cur != p.cursor {
		return errHistoryMoved
	}
	return nil
}

// titles finds SIMKL titles within the per-cycle limit of lookups.
type titles struct {
	*pass
	found    map[domain.TitleRef]domain.Title
	deferred map[domain.TitleRef]bool
	lookups  int
}

// find reports false when the title has to wait for a later cycle.
func (t *titles) find(ctx context.Context, ref domain.TitleRef) (domain.Title, bool, error) {
	if title, ok := t.found[ref]; ok || t.deferred[ref] {
		return title, ok, nil
	}
	title, ok, err := t.Store.LoadTitle(ctx, ref)
	if err != nil {
		return title, false, err
	}
	if !ok {
		if t.lookups >= newTitles {
			t.deferred[ref] = true
			t.lookupsLeft++
			return title, false, nil
		}
		t.lookups++
		title, err = t.lookup(ctx, ref)
		if err != nil && t.titleFault(err) {
			title, err = domain.Title{Catalog: brokenTitle}, nil // not cached
		}
		if err != nil {
			return title, false, err
		}
	}
	t.found[ref] = title
	return title, true, nil
}

// resolve attaches a SIMKL title to each entry, holding what is not certain.
func (p *pass) resolve(ctx context.Context, entries []*entry) ([]*entry, error) {
	ts := &titles{pass: p, found: map[domain.TitleRef]domain.Title{}, deferred: map[domain.TitleRef]bool{}}
	var out []*entry
	for _, en := range entries {
		title, done, err := ts.find(ctx, en.target.Title)
		if err != nil {
			return nil, err
		}
		if done && title.Catalog == "anime" && en.target.Title.Kind == domain.Episode && en.target.Title.Provider == "imdb" {
			// Asked again as anime, which has checks of its own (ADR-0010).
			en.target.Title.Kind = domain.Anime
			if title, done, err = ts.find(ctx, en.target.Title); err != nil {
				return nil, err
			}
		}
		if !done {
			p.rep.Deferred++
			continue
		}
		want := map[domain.Kind]string{domain.Movie: "movies", domain.Episode: "tv", domain.Anime: "anime"}[en.target.Title.Kind]
		switch title.Catalog {
		case want:
			en.title = title
			out = append(out, en)
		case animeFormat:
			p.hold(en.item, domain.ReasonAnimeFormat, staticRetry)
		case "":
			p.hold(en.item, domain.ReasonTitleUnresolved, catalogRetry)
		case "anime":
			p.hold(en.item, domain.ReasonAnime, staticRetry)
		case brokenTitle:
			p.hold(en.item, domain.ReasonCatalogError, catalogRetry)
		case idMismatch:
			p.hold(en.item, domain.ReasonIDMismatch, staticRetry)
		default:
			p.hold(en.item, domain.ReasonTypeMismatch, staticRetry)
		}
	}
	return out, nil
}

const (
	// idMismatch is a cached verdict: SIMKL answered with a show whose own ID is
	// another one, as happens when TMDB splits a revival into a separate show.
	idMismatch = "id_mismatch"
	// animeFormat is a cached verdict: an anime that is not a series.
	animeFormat = "anime_format"
	// brokenTitle marks a title whose lookup failed in this cycle.
	brokenTitle = "broken"
)

func (p *pass) lookup(ctx context.Context, ref domain.TitleRef) (domain.Title, error) {
	title, err := p.Dest.Resolve(ctx, ref)
	if err != nil {
		return title, err
	}
	if title.Catalog == "tv" && (ref.Provider == "tmdb" || ref.Provider == "imdb") {
		own, err := p.Dest.ShowID(ctx, title.SimklID, ref.Provider)
		if err != nil {
			return title, err
		}
		// Episode numbers are compared with TMDB's, so there a missing ID is not
		// enough. TVDB is left out: SIMKL may give a slug instead of the number.
		if own != ref.ID && (own != "" || ref.Provider == "tmdb") {
			title.Catalog = idMismatch
		}
	}
	if title.Catalog == "anime" && ref.Kind == domain.Anime {
		own, format, err := p.Dest.AnimeDetail(ctx, title.SimklID, ref.Provider)
		if err != nil {
			return title, err
		}
		switch {
		case own != ref.ID:
			title.Catalog = idMismatch
		case format != "tv" && format != "ona" && format != "ova":
			title.Catalog = animeFormat
		}
	}
	ttl := titleTTL
	if title.Catalog == "" {
		ttl = catalogRetry
	}
	// The cache is catalog data, not sync progress, so dry runs keep it too.
	return title, p.Store.SaveTitle(ctx, ref, title, p.Now().Add(ttl))
}

// checkEpisodes keeps episodes that exist at SIMKL and have the same number at
// TMDB. Anime has rules of its own, in checkAnime. Nuvio does not say whose numbering it stored, so agreement between the
// two catalogs is the only evidence available.
func (p *pass) checkEpisodes(ctx context.Context, entries []*entry) ([]*entry, error) {
	catalogs := map[int64]map[simkl.EpisodeRef]*simkl.EpisodeRef{}
	animes := map[int64][]simkl.AnimeEpisode{}
	var out []*entry
	for _, en := range entries {
		if en.target.Title.Kind == domain.Movie {
			out = append(out, en)
			continue
		}
		if en.target.Title.Kind == domain.Anime {
			ok, err := p.checkAnime(ctx, en, animes)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, en)
			}
			continue
		}
		cat, ok := catalogs[en.title.SimklID]
		if !ok {
			if p.opt.Apply {
				if err := p.keepLease(ctx); err != nil {
					return nil, err
				}
			}
			var err error
			cat, err = p.Dest.Episodes(ctx, en.title.SimklID)
			if err != nil && !p.titleFault(err) {
				return nil, err
			}
			if err != nil {
				cat = nil
			}
			catalogs[en.title.SimklID] = cat
		}
		ref := simkl.EpisodeRef{Season: en.target.Season, Episode: en.target.Episode}
		tmdb, exists := cat[ref]
		switch {
		case cat == nil:
			p.hold(en.item, domain.ReasonCatalogError, catalogRetry)
		case !exists:
			p.hold(en.item, domain.ReasonEpisodeUnknown, catalogRetry)
		case tmdb == nil:
			p.hold(en.item, domain.ReasonNumberingUnverified, catalogRetry)
		case *tmdb != ref:
			p.hold(en.item, domain.ReasonNumberingDiverges, staticRetry)
		default:
			out = append(out, en)
		}
	}
	return out, nil
}

func (p *pass) checkAnime(ctx context.Context, en *entry, catalogs map[int64][]simkl.AnimeEpisode) (bool, error) {
	cat, ok := catalogs[en.title.SimklID]
	if !ok {
		if p.opt.Apply {
			if err := p.keepLease(ctx); err != nil {
				return false, err
			}
		}
		var err error
		cat, err = p.Dest.AnimeEpisodes(ctx, en.title.SimklID)
		if err != nil && !p.titleFault(err) {
			return false, err
		}
		if err != nil {
			cat = nil
		}
		catalogs[en.title.SimklID] = cat
	}
	if cat == nil {
		p.hold(en.item, domain.ReasonCatalogError, catalogRetry)
		return false, nil
	}
	number, reason := en.target.Episode, domain.Reason("")
	if en.target.Title.Provider == "imdb" {
		number, reason = matchAnime(cat, simkl.EpisodeRef{Season: en.target.Season, Episode: en.target.Episode})
	} else {
		reason = listsAnime(cat, number)
	}
	switch reason {
	case "":
		en.target.Season, en.target.Episode = 1, number // SIMKL's own numbering
		return true, nil
	case domain.ReasonEpisodeUnknown:
		p.hold(en.item, reason, catalogRetry)
	default:
		p.hold(en.item, reason, staticRetry)
	}
	return false, nil
}

// listsAnime says why a flat number is not a regular episode, or "".
func listsAnime(cat []simkl.AnimeEpisode, number int) domain.Reason {
	reason := domain.ReasonEpisodeUnknown
	for _, ep := range cat {
		if ep.Number == number {
			if !ep.Special {
				return ""
			}
			reason = domain.ReasonSpecial
		}
	}
	return reason
}

// matchAnime finds the one regular episode that TMDB and TVDB both number as
// ref. Nuvio does not say whose numbers it stored, so one of them is not enough.
func matchAnime(cat []simkl.AnimeEpisode, ref simkl.EpisodeRef) (int, domain.Reason) {
	number, both, either := 0, 0, false
	for _, ep := range cat {
		if ep.Special {
			continue
		}
		tmdb, tvdb := ep.TMDB != nil && *ep.TMDB == ref, ep.TVDB != nil && *ep.TVDB == ref
		either = either || tmdb || tvdb
		if tmdb && tvdb {
			number = ep.Number
			both++
		}
	}
	switch {
	case both == 1:
		return number, ""
	case either:
		return 0, domain.ReasonNumberingDiverges
	}
	return 0, domain.ReasonEpisodeUnknown
}

// reconcile asks SIMKL what is already watched, records it, and returns the rest.
func (p *pass) reconcile(ctx context.Context, entries []*entry, afterWrite bool) ([]*entry, error) {
	var lookups []simkl.Lookup
	index := map[simkl.Lookup]int{}
	for _, en := range entries {
		l := simkl.Lookup{SimklID: en.title.SimklID, Kind: en.target.Title.Kind}
		if _, ok := index[l]; !ok {
			index[l] = len(lookups)
			lookups = append(lookups, l)
		}
	}
	states := make([]simkl.WatchState, 0, len(lookups))
	for start := 0; start < len(lookups); start += simkl.LookupLimit {
		if p.opt.Apply {
			if err := p.keepLease(ctx); err != nil {
				return nil, err
			}
		}
		got, err := p.Dest.Watched(ctx, lookups[start:min(start+simkl.LookupLimit, len(lookups))])
		if err != nil {
			return nil, err
		}
		states = append(states, got...)
	}
	p.act.SimklOK = p.Now()
	var missing []*entry
	var present []string
	for _, en := range entries {
		st := states[index[simkl.Lookup{SimklID: en.title.SimklID, Kind: en.target.Title.Kind}]]
		watched := st.Movie
		if en.target.Title.Kind != domain.Movie {
			watched = st.Episodes[simkl.EpisodeRef{Season: en.target.Season, Episode: en.target.Episode}]
		}
		switch {
		case !st.Found && !afterWrite:
			p.hold(en.item, domain.ReasonTitleUnresolved, catalogRetry)
		case watched:
			present = append(present, en.item.Key())
		case en.target.Title.Kind == domain.Anime && !afterWrite && (st.Unclear || !st.Lists(en.target.Episode)):
			// Writing would leave no way to confirm the result.
			p.hold(en.item, domain.ReasonNumberingUnverified, catalogRetry)
		default:
			missing = append(missing, en)
		}
	}
	if afterWrite {
		p.rep.Written += len(present)
	} else {
		p.rep.AlreadyWatched += len(present)
	}
	if p.opt.Apply {
		if err := p.Store.MarkSynced(ctx, p.Binding.ID(), present); err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// write sends one batch and believes only what SIMKL then reports.
func (p *pass) write(ctx context.Context, batch []*entry) error {
	if err := p.confirmSource(ctx); err != nil {
		return err
	}
	if err := p.keepLease(ctx); err != nil {
		return err
	}
	ws := make([]simkl.Watch, len(batch))
	for i, en := range batch {
		ws[i] = simkl.Watch{SimklID: en.title.SimklID, Kind: en.target.Title.Kind,
			Season: en.target.Season, Episode: en.target.Episode, WatchedAt: en.target.WatchedAt}
	}
	// A shutdown must not cut a write from its confirmation.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeDeadline)
	defer cancel()
	writeErr := p.Dest.AddHistory(ctx, ws)
	if httpx.IsKind(writeErr, httpx.Invalid) {
		return p.isolate(ctx, batch)
	}
	if writeErr != nil {
		// It may or may not have been recorded. The next cycle asks first.
		return fmt.Errorf("escrita sem confirmação; será reconciliada antes de repetir: %w", writeErr)
	}
	unconfirmed, err := p.reconcile(ctx, batch, true)
	if err != nil {
		return fmt.Errorf("escrita enviada, confirmação pendente: %w", err)
	}
	for _, en := range unconfirmed {
		p.hold(en.item, domain.ReasonUnconfirmed, min(unconfirmedBase<<min(en.item.Attempts, 10), catalogRetry))
	}
	return nil
}

// isolate splits a refused batch until the offending item is alone, so one bad
// item cannot block the others. The destination is asked again before each half.
func (p *pass) isolate(ctx context.Context, batch []*entry) error {
	if len(batch) == 1 {
		p.hold(batch[0].item, domain.ReasonRejected, catalogRetry)
		if p.rejected++; p.rejected >= maxRejected {
			return errors.New("sync: SIMKL recusou vários itens; possível mudança de contrato")
		}
		return nil
	}
	missing, err := p.reconcile(ctx, batch, true)
	if err != nil || len(missing) == 0 {
		return err
	}
	if len(missing) == 1 {
		return p.write(ctx, missing)
	}
	half := len(missing) / 2
	if err := p.write(ctx, missing[:half]); err != nil {
		return err
	}
	return p.write(ctx, missing[half:])
}
