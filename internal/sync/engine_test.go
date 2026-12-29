package sync

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

var (
	ctx = context.Background()
	at  = time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)
)

// world wires the real adapters and store to fake services.
type world struct {
	t   *testing.T
	n   *fakes.Nuvio
	s   *fakes.Simkl
	dir string
	st  *store.Store
	app *simkl.App
	now time.Time
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, n: fakes.NewNuvio(), s: fakes.NewSimkl(7), dir: t.TempDir(), now: time.Now()}
	w.s.Catalog["imdb:tt0000001"] = fakes.Show{SimklID: 101, Catalog: "movies"}
	w.s.Catalog["imdb:tt0000002"] = fakes.Show{SimklID: 102, Catalog: "movies"}
	w.s.Catalog["imdb:tt0000010"] = fakes.Series(110, "1000", 5)
	w.open()
	t.Cleanup(func() {
		_ = w.st.Close()
		w.n.Close()
		w.s.Close()
		if len(w.s.Violations) > 0 {
			t.Errorf("regras do SIMKL violadas: %v", w.s.Violations)
		}
	})
	return w
}

func (w *world) open() {
	st, err := store.Open(ctx, w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	w.st = st
	if err := st.SaveToken(ctx, 7, domain.Token{Access: w.s.Access, Refresh: w.s.Refresh, ExpiresAt: time.Now().Add(6 * 24 * time.Hour)}); err != nil {
		w.t.Fatal(err)
	}
	w.app = simkl.NewApp(w.s.URL, "cliente", "1", 2*time.Second)
	w.app.HTTP.Sleep = instant
}

func instant(ctx context.Context, _ time.Duration) error { return ctx.Err() }

func (w *world) restart() { _ = w.st.Close(); w.open() }

func (w *world) engine(mode config.Mode) *Engine {
	h := httpx.New("nuvio", "test/1", 2*time.Second)
	h.Sleep = instant
	owner := rand.Text()
	return &Engine{
		Binding: config.Binding{Name: "a", NuvioAccountID: fakes.Account, NuvioProfileIndex: 1, NuvioProfileUUID: fakes.ProfileA, SimklAccountID: 7},
		Mode:    mode, MaxWrites: 200, Owner: owner,
		Source: nuvio.New(w.n.URL, "p@example.com", fakes.Password, "", h),
		Dest:   w.app.Account(7, w.st, owner), Store: w.st,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return w.now },
	}
}

func (w *world) cycle(e *Engine, opt Options) *Report {
	w.t.Helper()
	rep, err := e.Cycle(ctx, opt)
	if err != nil {
		w.t.Fatal(err)
	}
	return rep
}

func (w *world) sentTimes(key string) int {
	n := 0
	for _, batch := range w.s.Writes {
		for _, k := range batch {
			if k == key {
				n++
			}
		}
	}
	return n
}

var apply = Options{Apply: true}

func TestDryRunChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Ep("tt0000010", 1, 2, at))
	e := w.engine(config.Preview)
	for range 2 {
		if rep := w.cycle(e, Options{}); len(rep.Planned) != 2 {
			t.Fatalf("%+v", rep)
		}
	}
	if len(w.s.Writes) != 0 {
		t.Fatal("preview gravou")
	}
	if items, _ := w.st.Items(ctx, e.Binding.ID()); len(items) != 0 {
		t.Fatal("preview avançou o estado")
	}
	if _, err := e.Cycle(ctx, apply); !errors.Is(err, ErrPreviewOnly) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoopedPreviewDoesNotPollSimkl(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	e, loop := w.engine(config.Preview), Options{Loop: true}
	w.cycle(e, loop)
	before := w.s.Total()
	if rep := w.cycle(e, loop); !rep.Unchanged || w.s.Total() != before {
		t.Fatal("consultou o SIMKL sem mudança no Nuvio")
	}
	w.n.Add(fakes.Movie("tt0000002", at))
	if rep := w.cycle(e, loop); len(rep.Planned) != 2 {
		t.Fatalf("%+v", rep)
	}
}

func TestFutureOnly(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	e := w.engine(config.FutureOnly)
	if _, err := e.Cycle(ctx, apply); !errors.Is(err, ErrBaselineMissing) {
		t.Fatalf("err = %v", err)
	}
	if n, err := e.CreateBaseline(ctx, false); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := e.CreateBaseline(ctx, false); !errors.Is(err, ErrBaselineExists) {
		t.Fatalf("err = %v", err)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged || w.s.Total() != 0 {
		t.Fatal("ciclo ocioso chamou o SIMKL")
	}
	// An older date must not hide a new item: timestamps are not a cursor.
	w.n.Add(fakes.Ep("tt0000010", 1, 3, at.AddDate(-1, 0, 0)))
	if rep := w.cycle(e, apply); rep.Written != 1 {
		t.Fatalf("%+v", rep)
	}
	if !w.s.Has("110:1:3") || w.s.Has("101") {
		t.Fatalf("%v", w.s.Watched)
	}
	if got := w.s.Watched["110:1:3"]; got != "2025-11-01T20:00:00Z" {
		t.Fatalf("data não preservada: %s", got)
	}
}

func TestLostStateBlocksFutureOnly(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	if _, err := w.engine(config.FutureOnly).CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	_ = w.st.Close()
	files, _ := filepath.Glob(filepath.Join(w.dir, "bridge.db*"))
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	w.open()
	if _, err := w.engine(config.FutureOnly).Cycle(ctx, apply); !errors.Is(err, ErrBaselineMissing) || len(w.s.Writes) != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestBackfillReconcilesAndDoesNotRepeat(t *testing.T) {
	w := newWorld(t)
	w.s.Watched["101"] = "2020-01-01T00:00:00Z" // recorded by something else
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at), fakes.Ep("tt0000010", 1, 1, at))
	rep := w.cycle(w.engine(config.Backfill), apply)
	if rep.AlreadyWatched != 1 || rep.Written != 2 {
		t.Fatalf("%+v", rep)
	}
	w.restart()
	w.n.Add(fakes.Movie("tt0000002", at)) // moves the cursor; duplicate removed below
	w.n.Remove("tt0000002")
	calls := w.s.Total()
	if rep := w.cycle(w.engine(config.Backfill), apply); !rep.Unchanged || w.s.Total() != calls {
		t.Fatalf("repetiu trabalho após reinício: %+v", rep)
	}
	if len(w.s.Writes) != 1 || w.sentTimes("101") != 0 {
		t.Fatalf("%v", w.s.Writes)
	}
}

func TestStateLossDuringBackfillDoesNotDuplicate(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	w.cycle(w.engine(config.Backfill), apply)
	_ = w.st.Close()
	w.dir = t.TempDir()
	w.open()
	if rep := w.cycle(w.engine(config.Backfill), apply); rep.AlreadyWatched != 1 || w.sentTimes("101") != 1 {
		t.Fatalf("%+v %v", rep, w.s.Writes)
	}
}

func TestAmbiguousWriteIsReconciledBeforeRepeating(t *testing.T) {
	for name, recorded := range map[string]bool{"gravou e caiu": true, "não gravou": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.n.Add(fakes.Movie("tt0000001", at))
			failed := false
			w.s.Hook = func(rw http.ResponseWriter, r *http.Request, record func()) bool {
				if r.URL.Path != "/sync/history" || failed {
					return false
				}
				failed = true
				if recorded {
					record()
				}
				panic(http.ErrAbortHandler) // the connection drops without an answer
			}
			e := w.engine(config.Backfill)
			if _, err := e.Cycle(ctx, apply); !httpx.IsKind(err, httpx.Network) {
				t.Fatalf("err = %v", err)
			}
			if w.s.Count("/sync/history") != 1 {
				t.Fatal("escrita ambígua foi repetida às cegas")
			}
			w.cycle(e, apply)
			if w.sentTimes("101") != 1 || !w.s.Has("101") {
				t.Fatalf("%v", w.s.Writes)
			}
		})
	}
}

// brokenStore fails MarkSynced once.
type brokenStore struct {
	Store
	broken bool
}

func (b *brokenStore) MarkSynced(ctx context.Context, id string, keys []string) error {
	if b.broken && len(keys) > 0 {
		b.broken = false
		return errors.New("disco cheio")
	}
	return b.Store.MarkSynced(ctx, id, keys)
}

func TestRemoteWriteThenLocalFailure(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	e := w.engine(config.Backfill)
	e.Store = &brokenStore{Store: w.st, broken: true}
	if _, err := e.Cycle(ctx, apply); err == nil {
		t.Fatal("falha local ignorada")
	}
	if rep := w.cycle(e, apply); rep.AlreadyWatched != 1 || w.sentTimes("101") != 1 {
		t.Fatalf("%+v %v", rep, w.s.Writes)
	}
}

func TestPartialSuccessIsNotRecordedAsSynced(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at))
	w.s.Ignore["102"] = true // 201, but not recorded
	e := w.engine(config.Backfill)
	rep := w.cycle(e, apply)
	if rep.Written != 1 || rep.Held[domain.ReasonUnconfirmed] != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged {
		t.Fatal("repetiu antes do prazo")
	}
	delete(w.s.Ignore, "102")
	w.now = w.now.Add(time.Hour)
	if rep := w.cycle(e, apply); rep.Written != 1 || w.sentTimes("101") != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestOneRefusedItemDoesNotBlockTheRest(t *testing.T) {
	w := newWorld(t)
	for i := range 7 {
		id := fmt.Sprintf("tt00002%02d", i)
		w.s.Catalog["imdb:"+id] = fakes.Show{SimklID: int64(200 + i), Catalog: "movies"}
		w.n.Add(fakes.Movie(id, at))
	}
	e := w.engine(config.Backfill)
	e.Dest = refusing{e.Dest, 203}
	rep := w.cycle(e, apply)
	if rep.Written != 6 || rep.Held[domain.ReasonRejected] != 1 || w.s.Has("203") {
		t.Fatalf("%+v", rep)
	}
}

type refusing struct {
	Destination
	id int64
}

func (r refusing) AddHistory(ctx context.Context, ws []simkl.Watch) error {
	if slices.ContainsFunc(ws, func(w simkl.Watch) bool { return w.SimklID == r.id }) {
		return &httpx.Error{Service: "simkl", Op: "sync/history", Kind: httpx.Invalid, Status: 400}
	}
	return r.Destination.AddHistory(ctx, ws)
}

func TestUncertainItemsAreHeld(t *testing.T) {
	w := newWorld(t)
	w.s.Catalog["imdb:tt0000020"] = fakes.Show{SimklID: 120, Catalog: "anime"}
	w.s.Catalog["imdb:tt0000021"] = fakes.Series(121, "2000", 3)
	w.s.Catalog["imdb:tt0000021"].Episodes[[2]int{1, 3}] = &[2]int{2, 1} // TMDB numbers it differently
	w.s.Catalog["tmdb:74321"] = fakes.Series(122, "4454", 3)             // a TMDB show that is part of another
	w.s.Catalog["tmdb:1000"] = w.s.Catalog["imdb:tt0000010"]
	w.s.Catalog["imdb:tt0000023"] = fakes.Series(123, "", 1) // Nuvio says movie
	w.n.Add(
		fakes.Ep("tt0000020", 1, 1, at), fakes.Ep("tt0000021", 1, 3, at), fakes.Ep("tmdb:74321", 1, 1, at),
		fakes.Movie("tt0000023", at), fakes.Movie("tt9999999", at), fakes.Ep("tt0000010", 1, 9, at),
		fakes.Ep("tt0000010", 0, 1, at), fakes.Ep("kitsu:1", 1, 1, at), fakes.Movie("tt0000001", time.UnixMilli(0)),
		fakes.Ep("tmdb:1000", 1, 2, at), // the only certain one
	)
	e := w.engine(config.Backfill)
	rep := w.cycle(e, apply)
	want := map[domain.Reason]int{
		domain.ReasonAnime: 2, domain.ReasonNumberingDiverges: 1, domain.ReasonIDMismatch: 1, domain.ReasonTypeMismatch: 1,
		domain.ReasonTitleUnresolved: 1, domain.ReasonEpisodeUnknown: 1, domain.ReasonSpecial: 1, domain.ReasonUnknownDate: 1,
	}
	if rep.Written != 1 || fmt.Sprint(rep.Held) != fmt.Sprint(want) {
		t.Fatalf("escritos=%d retidos=%v", rep.Written, rep.Held)
	}
	calls := w.s.Total()
	if rep := w.cycle(e, apply); !rep.Unchanged || w.s.Total() != calls {
		t.Fatal("itens retidos geram chamadas a cada ciclo")
	}
	// They stay reprocessable: the catalog gains the episode later.
	w.s.Catalog["imdb:tt0000010"].Episodes[[2]int{1, 9}] = &[2]int{1, 9}
	w.now = w.now.Add(25 * time.Hour)
	if w.cycle(e, apply); !w.s.Has("110:1:9") {
		t.Fatal("pendência não foi reprocessada")
	}
}

func TestOnlyOneItem(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at))
	e := w.engine(config.Backfill)
	if rep := w.cycle(e, Options{Apply: true, Only: "tt0000001|-|-"}); rep.Written != 1 || w.s.Has("102") {
		t.Fatalf("%+v", rep)
	}
	if _, err := e.Cycle(ctx, Options{Apply: true, Only: "tt0000001|-|-"}); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("err = %v", err)
	}
	// The rest can still be turned into a baseline afterwards.
	f := w.engine(config.FutureOnly)
	if _, err := f.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	if rep := w.cycle(f, apply); !rep.Unchanged || w.s.Has("102") {
		t.Fatalf("%+v", rep)
	}
}

func TestLookupBudgetIsSpreadOverCycles(t *testing.T) {
	w := newWorld(t)
	for i := range newTitles + 3 {
		id := fmt.Sprintf("tt00003%02d", i)
		w.s.Catalog["imdb:"+id] = fakes.Show{SimklID: int64(300 + i), Catalog: "movies"}
		w.n.Add(fakes.Movie(id, at))
	}
	e := w.engine(config.Backfill)
	if rep := w.cycle(e, apply); rep.Written != newTitles || rep.Deferred != 3 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, apply); rep.Written != 3 || w.s.Count("/redirect") != newTitles+3 {
		t.Fatalf("%+v", rep)
	}
}

func TestConcurrentRunsAreExcluded(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	a, b := w.engine(config.Backfill), w.engine(config.Backfill)
	release, err := a.lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Cycle(ctx, apply); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	release()
	w.cycle(b, apply)
	// A lease lost mid-cycle must stop the write.
	w.n.Add(fakes.Movie("tt0000002", at))
	a.Dest = thief{a.Dest, w.st, a.leaseName(), a.Owner}
	if _, err := a.Cycle(ctx, apply); !errors.Is(err, errLeaseLost) || w.s.Has("102") {
		t.Fatalf("err = %v", err)
	}
}

// thief takes the lease over while the cycle is reading.
type thief struct {
	Destination
	st          *store.Store
	name, owner string
}

func (d thief) Watched(ctx context.Context, l []simkl.Lookup) ([]simkl.WatchState, error) {
	if err := d.st.ReleaseLease(ctx, d.name, d.owner); err != nil {
		return nil, err
	}
	if ok, err := d.st.AcquireLease(ctx, d.name, "outro", time.Minute); err != nil || !ok {
		return nil, errors.New("lease não foi tomado")
	}
	return d.Destination.Watched(ctx, l)
}

func TestProfileIsolation(t *testing.T) {
	w := newWorld(t)
	other := fakes.Movie("tt0000002", at)
	other.Profile = 2
	w.n.Add(fakes.Movie("tt0000001", at), other)
	w.cycle(w.engine(config.Backfill), apply)
	if !w.s.Has("101") || w.s.Has("102") {
		t.Fatalf("%v", w.s.Watched)
	}
	e := w.engine(config.Backfill)
	e.Binding.NuvioProfileUUID = fakes.ProfileB // index 1 is another profile
	if _, err := e.Cycle(ctx, apply); err == nil {
		t.Fatal("perfil errado aceito")
	}
	w.s.Account = 8
	w.n.Add(fakes.Movie("tt0000002", at))
	if _, err := w.engine(config.Backfill).Cycle(ctx, apply); err == nil || w.s.Has("102") {
		t.Fatal("conta SIMKL errada aceita")
	}
}

func TestShutdownFinishesTheWriteInProgress(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	c, cancel := context.WithCancel(ctx)
	w.s.Hook = func(_ http.ResponseWriter, r *http.Request, _ func()) bool {
		if r.URL.Path == "/sync/history" {
			cancel()
		}
		return false
	}
	e := w.engine(config.Backfill)
	if rep, err := e.Cycle(c, apply); err != nil || rep.Written != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if items, _ := w.st.Items(ctx, e.Binding.ID()); items["tt0000001|-|-"].State != store.Synced {
		t.Fatalf("%+v", items)
	}
}

func TestRunnerIsolatesFailuresAndHonoursRetryAfter(t *testing.T) {
	r := &Runner{Interval: 5 * time.Minute, Now: func() time.Time { return at }}
	if d := r.after(schedule{}, nil).next.Sub(at); d != 5*time.Minute {
		t.Error(d)
	}
	quota := &httpx.Error{Kind: httpx.Quota, RetryAfter: 10 * time.Hour}
	if d := r.after(schedule{}, fmt.Errorf("x: %w", quota)).next.Sub(at); d != 10*time.Hour {
		t.Error(d)
	}
	s := schedule{}
	for range 50 {
		s = r.after(s, errors.New("x"))
	}
	if d := s.next.Sub(at); d < 30*time.Minute || d > time.Hour {
		t.Error(d)
	}
}

func TestRunnerStopsCleanly(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	good, bad := w.engine(config.Backfill), w.engine(config.FutureOnly) // bad has no baseline
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	beats := 0
	r := &Runner{Engines: []*Engine{bad, good}, Interval: time.Hour, Log: good.Log, Now: time.Now, Beat: func(time.Time) error {
		if beats++; beats == 3 { // two cycles done, about to sleep
			cancel()
		}
		return nil
	}}
	if err := r.Run(c); err != nil {
		t.Fatal(err)
	}
	if beats != 3 || !w.s.Has("101") {
		t.Fatalf("beats=%d gravado=%v", beats, w.s.Has("101"))
	}
}
