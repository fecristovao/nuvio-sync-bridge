package sync

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

var send, look = ReverseOptions{Apply: true, Loop: true}, ReverseOptions{Loop: true}

// reversing is a world whose profile already watched one episode and one film,
// with the baseline and the starting point set.
func reversing(t *testing.T) (*world, *Engine) {
	w := newWorld(t)
	w.now = time.Now().Add(-10 * time.Minute)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Ep("tt0000010", 1, 1, at))
	e := w.engine(config.FutureOnly)
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	if rep := w.reverse(e, send); !rep.Started {
		t.Fatalf("%+v", rep)
	}
	w.now = time.Now()
	return w, e
}

func (w *world) reverse(e *Engine, opt ReverseOptions) *ReverseReport {
	w.t.Helper()
	rep, err := e.Reverse(ctx, opt)
	if err != nil {
		w.t.Fatal(err)
	}
	if w.n.Replaced != 0 {
		w.t.Fatal("linha existente do Nuvio foi substituída")
	}
	return rep
}

func (w *world) keys(profile int) []string {
	var out []string
	for _, r := range w.n.Rows() {
		if r.Profile == profile {
			out = append(out, domain.WatchedItem{ContentID: r.ID, Season: r.Season, Episode: r.Episode}.Key())
		}
	}
	slices.Sort(out)
	return out
}

func TestReverseAddsOnlyWhatIsMissing(t *testing.T) {
	w, e := reversing(t)
	seen := w.now.Add(-time.Minute)
	w.s.Mark("110:1:2", seen) // new, of a series the profile has
	w.s.Mark("110:1:1", seen) // the profile has it, with another date
	w.s.Mark("110:1:3", at)   // watched before the starting point
	w.s.Mark("102", seen)     // a film the profile never had
	if rep := w.reverse(e, look); len(rep.Planned) != 1 || rep.Written != 0 || len(w.keys(1)) != 2 {
		t.Fatalf("simulação: %+v", rep)
	}
	if rep := w.reverse(e, look); !rep.Unchanged {
		t.Fatalf("simulação repetida: %+v", rep)
	}
	rep := w.reverse(e, send)
	if rep.Written != 1 || rep.Skipped[skipOld] != 1 || rep.Skipped[skipTitle] != 1 {
		t.Fatalf("%+v", rep)
	}
	if got := w.keys(1); !slices.Equal(got, []string{"tt0000001|-|-", "tt0000010|1|1", "tt0000010|1|2"}) {
		t.Fatal(got)
	}
	for _, r := range w.n.Rows() {
		if *cmpInt(r.Episode) == 1 && r.WatchedAt != at.UnixMilli() || *cmpInt(r.Episode) == 2 && (r.WatchedAt != seen.Truncate(time.Second).UnixMilli() || r.Type != "series") {
			t.Fatalf("%+v", r)
		}
	}
	if rep := w.reverse(e, send); !rep.Unchanged {
		t.Fatalf("%+v", rep)
	}

	// No loop: the normal sync finds it at SIMKL and writes nothing.
	if rep := w.cycle(e, apply); rep.AlreadyWatched != 1 || rep.Written != 0 || len(w.s.Writes) != 0 {
		t.Fatalf("%+v", rep)
	}
	// Unmarked in Nuvio: it does not come back, not even after a restart.
	w.n.Remove("tt0000010")
	w.cycle(e, apply)
	w.s.Mark("110:1:4", w.now)
	w.restart()
	e = w.engine(config.FutureOnly)
	w.reverse(e, send)
	if got := w.keys(1); slices.Contains(got, "tt0000010|1|2") || slices.Contains(got, "tt0000010|1|1") || !slices.Contains(got, "tt0000010|1|4") {
		t.Fatal(got)
	}
	if len(w.keys(2)) != 0 {
		t.Fatal("outro perfil alterado")
	}
}

func cmpInt(p *int) *int {
	if p == nil {
		return fakes.Int(0)
	}
	return p
}

// A stop at 80% to 90% marks only SIMKL, even of a title new to the profile.
func TestReverseAfterScrobble(t *testing.T) {
	w, e := reversing(t)
	if err := w.st.SavePlay(ctx, e.Binding.ID(), store.Play{ContentID: "tt0000002", ContentType: "movie", SimklID: 102}); err != nil {
		t.Fatal(err)
	}
	w.s.Mark("102", w.now)
	if rep := w.reverse(e, send); rep.Written != 1 || !slices.Contains(w.keys(1), "tt0000002|-|-") {
		t.Fatalf("%+v", rep)
	}
}

func TestReverseAnime(t *testing.T) {
	w, e := reversing(t)
	kitsu := fakes.Anime(155, "55", 12)
	w.s.Catalog["kitsu:55"] = kitsu
	second := fakes.Anime(160, "", 3) // SIMKL's 1 to 3 are season 2 elsewhere
	second.IMDB, second.TVDB = "tt0000020", map[int][2]int{1: {2, 1}, 2: {2, 2}, 3: {2, 9}}
	for n := 1; n <= 3; n++ {
		second.Episodes[[2]int{1, n}] = &[2]int{2, n}
	}
	w.s.Catalog["imdb:tt0000020"] = second
	w.n.Add(fakes.Ep("kitsu:55", 1, 1, at), fakes.Ep("tt0000020", 2, 1, at))
	w.cycle(e, apply)
	w.s.Mark("155:1:7", w.now)
	w.s.Mark("160:1:2", w.now)
	w.s.Mark("160:1:3", w.now) // TMDB and TVDB disagree
	rep := w.reverse(e, send)
	got := w.keys(1)
	if rep.Written != 2 || rep.Skipped[domain.ReasonNumberingUnverified] != 1 || !slices.Contains(got, "kitsu:55|1|7") || !slices.Contains(got, "tt0000020|2|2") {
		t.Fatalf("%+v %v", rep, got)
	}
	before := len(w.s.Writes)
	if w.cycle(e, apply); len(w.s.Writes) != before {
		t.Fatal("ciclo reenviou o que veio do SIMKL")
	}
}

func TestReverseDoubtAddsNothing(t *testing.T) {
	w, e := reversing(t)
	odd := fakes.Series(111, "1001", 5)
	odd.Episodes[[2]int{1, 2}] = &[2]int{1, 3}
	w.s.Catalog["imdb:tt0000011"] = odd
	w.s.Catalog["tmdb:1000"] = w.s.Catalog["imdb:tt0000010"]
	w.n.Add(fakes.Ep("tt0000011", 1, 1, at), fakes.Ep("tmdb:1000", 1, 1, at))
	w.cycle(e, apply)
	w.s.Mark("111:1:2", w.now) // numbered differently at TMDB
	w.s.Mark("110:1:2", w.now) // the profile uses two IDs for this series
	before := len(w.n.Rows())
	rep := w.reverse(e, send)
	if len(w.n.Rows()) != before || rep.Skipped[domain.ReasonNumberingDiverges] != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestReverseBatches(t *testing.T) {
	w, e := reversing(t)
	odd := fakes.Series(111, "1001", 40) // refused items must not hold the others back
	w.s.Catalog["imdb:tt0000011"] = odd
	w.n.Add(fakes.Ep("tt0000011", 1, 1, at))
	for n := 2; n <= 40; n++ {
		odd.Episodes[[2]int{1, n}] = &[2]int{1, n + 1}
		w.s.Mark("111:1:"+itoa(n), w.now.Add(-time.Minute))
	}
	w.s.Catalog["imdb:tt0000012"] = fakes.Series(112, "1002", 50)
	w.n.Add(fakes.Ep("tt0000012", 1, 1, at))
	w.cycle(e, apply)
	for n := 2; n <= 46; n++ {
		w.s.Mark("112:1:"+itoa(n), w.now)
	}
	total := 0
	for range 3 {
		total += w.reverse(e, send).Written
	}
	if total != 45 || !w.reverse(e, send).Unchanged {
		t.Fatal(total)
	}
}

func itoa(n int) string { return string(rune('0'+n/10)) + string(rune('0'+n%10)) }

func TestReverseFailures(t *testing.T) {
	w, e := reversing(t)
	w.s.Mark("110:1:2", w.now)

	// The person marks it in the app while the run is under way.
	calls := 0
	w.n.Hook = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/rest/v1/rpc/sync_get_watched_items_delta_cursor" {
			if calls++; calls == 3 { // the check right before the write
				w.n.Drop("nada") // only moves the cursor
			}
		}
		return false
	}
	if _, err := e.Reverse(ctx, send); !errors.Is(err, errHistoryMoved) || w.n.Count("sync_push_watched_items") != 0 {
		t.Fatalf("%v", err)
	}

	// The write is refused.
	w.n.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/rest/v1/rpc/sync_push_watched_items" {
			rw.WriteHeader(403)
			return true
		}
		return false
	}
	if _, err := e.Reverse(ctx, send); err == nil {
		t.Fatal("falha ignorada")
	}
	w.n.ClearHook()
	if rep := w.reverse(e, send); rep.Written != 1 {
		t.Fatalf("a falha avançou a posição: %+v", rep)
	}

	// Another profile took the index.
	w.s.Mark("110:1:3", w.now)
	w.n.Profiles[0].ID = "00000000-0000-4000-8000-0000000000ff"
	if _, err := e.Reverse(ctx, send); err == nil || len(w.n.Rows()) != 3 {
		t.Fatal("gravou em outro perfil")
	}
}

// Unmarked right after being added, before any normal cycle saw it.
func TestReverseRemovedAtOnceStaysRemoved(t *testing.T) {
	w, e := reversing(t)
	w.s.Mark("110:1:2", w.now)
	if rep := w.reverse(e, send); rep.Written != 1 {
		t.Fatalf("%+v", rep)
	}
	w.n.Remove("tt0000010")
	w.s.Mark("110:1:3", w.now)
	w.reverse(e, send)
	if got := w.keys(1); slices.Contains(got, "tt0000010|1|2") || !slices.Contains(got, "tt0000010|1|3") {
		t.Fatal(got)
	}
}

func TestReverseGuards(t *testing.T) {
	w, e := reversing(t)
	w.s.Mark("110:1:2", w.now)
	w.s.Mark("110:1:3", w.now)
	if _, err := w.engine(config.Preview).Reverse(ctx, send); !errors.Is(err, ErrPreviewOnly) {
		t.Fatal(err)
	}
	if rep := w.reverse(e, ReverseOptions{Apply: true, Only: "tt0000010|1|3"}); rep.Written != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.reverse(e, send); rep.Written != 1 { // the single item did not hide the other
		t.Fatalf("%+v", rep)
	}
	if err := w.st.ClearReverse(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Reverse(ctx, ReverseOptions{}); !errors.Is(err, ErrReverseNotStarted) {
		t.Fatal(err)
	}
}
