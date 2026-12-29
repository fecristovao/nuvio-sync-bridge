package sync

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

func animeWorld(t *testing.T) *world {
	w := newWorld(t)
	w.s.Catalog["kitsu:1"] = fakes.Anime(501, "1", 12)
	return w
}

func TestAnimeIsWrittenOnceWithItsDate(t *testing.T) {
	w := animeWorld(t)
	w.s.Watched["501:1:1"] = "2020-01-01T00:00:00Z"
	w.n.Add(fakes.Ep("kitsu:1", 1, 1, at), fakes.Ep("kitsu:1", 1, 2, at), fakes.Ep("tt0000010", 1, 1, at), fakes.Movie("tt0000001", at))
	rep := w.cycle(w.engine(config.Backfill), apply)
	if rep.AlreadyWatched != 1 || rep.Written != 3 || len(rep.Held) != 0 {
		t.Fatalf("%+v", rep)
	}
	if got := w.s.Watched["501:1:2"]; got != "2026-11-01T20:00:00Z" {
		t.Fatalf("data não preservada: %s", got)
	}
	w.restart()
	calls := w.s.Total()
	if rep := w.cycle(w.engine(config.Backfill), apply); !rep.Unchanged || w.s.Total() != calls {
		t.Fatalf("repetiu trabalho após reinício: %+v", rep)
	}
	if w.sentTimes("501:1:1") != 0 || w.sentTimes("501:1:2") != 1 {
		t.Fatalf("%v", w.s.Writes)
	}
}

func TestUncertainAnimeIsHeld(t *testing.T) {
	film := fakes.Anime(510, "10", 1)
	film.Format = "movie"
	special := fakes.Anime(511, "11", 1)
	special.Format = "special"
	noFormat := fakes.Anime(512, "12", 1)
	noFormat.Format = ""
	extras := fakes.Anime(513, "13", 2)
	extras.Specials = []int{1, 7}
	for name, tt := range map[string]struct {
		show *fakes.Show
		row  fakes.Row
		want domain.Reason
	}{
		"ID inexistente":          {nil, fakes.Ep("kitsu:99", 1, 1, at), domain.ReasonTitleUnresolved},
		"não é anime":             {&fakes.Show{SimklID: 520, Catalog: "tv", Kitsu: "20"}, fakes.Ep("kitsu:20", 1, 1, at), domain.ReasonTypeMismatch},
		"catálogo de filmes":      {&fakes.Show{SimklID: 520, Catalog: "movies", Kitsu: "20"}, fakes.Ep("kitsu:20", 1, 1, at), domain.ReasonTypeMismatch},
		"declara outro Kitsu":     {ptr(fakes.Anime(521, "22", 3)), fakes.Ep("kitsu:21", 1, 1, at), domain.ReasonIDMismatch},
		"não declara Kitsu":       {ptr(fakes.Anime(521, "", 3)), fakes.Ep("kitsu:21", 1, 1, at), domain.ReasonIDMismatch},
		"episódio inexistente":    {nil, fakes.Ep("kitsu:1", 1, 13, at), domain.ReasonEpisodeUnknown},
		"temporada zero":          {nil, fakes.Ep("kitsu:1", 0, 1, at), domain.ReasonSpecial},
		"número só de especial":   {&extras, fakes.Ep("kitsu:13", 1, 7, at), domain.ReasonSpecial},
		"numeração por temporada": {nil, fakes.Ep("kitsu:1", 2, 1, at), domain.ReasonAnimeSeason},
		"filme":                   {&film, fakes.Ep("kitsu:10", 1, 1, at), domain.ReasonAnimeFormat},
		"título especial":         {&special, fakes.Ep("kitsu:11", 1, 1, at), domain.ReasonAnimeFormat},
		"formato desconhecido":    {&noFormat, fakes.Ep("kitsu:12", 1, 1, at), domain.ReasonAnimeFormat},
	} {
		t.Run(name, func(t *testing.T) {
			w := animeWorld(t)
			if tt.show != nil {
				w.s.Catalog[tt.row.ID] = *tt.show
			}
			w.n.Add(tt.row, fakes.Movie("tt0000001", at))
			e := w.engine(config.Backfill)
			rep := w.cycle(e, apply)
			if rep.Held[tt.want] != 1 || len(rep.Held) != 1 || rep.Written != 1 {
				t.Fatalf("%+v", rep)
			}
			calls := w.s.Total()
			if rep := w.cycle(e, apply); !rep.Unchanged || w.s.Total() != calls {
				t.Fatal("anime retido gera chamadas a cada ciclo")
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestRegularEpisodeWinsOverSpecialWithTheSameNumber(t *testing.T) {
	w := animeWorld(t)
	show := fakes.Anime(513, "13", 2)
	show.Specials = []int{1}
	w.s.Catalog["kitsu:13"] = show
	w.n.Add(fakes.Ep("kitsu:13", 1, 1, at))
	if rep := w.cycle(w.engine(config.Backfill), apply); rep.Written != 1 {
		t.Fatalf("%+v", rep)
	}
}

// An unknown read-back shape holds the anime and nothing else, and is never
// answered by sending the item again.
func TestUnknownAnimeReadbackIsHeld(t *testing.T) {
	for name, afterWriteOnly := range map[string]bool{"antes da escrita": false, "só depois da escrita": true} {
		t.Run(name, func(t *testing.T) {
			w := animeWorld(t)
			w.n.Add(fakes.Ep("kitsu:1", 1, 2, at))
			written := false
			w.s.Hook = func(rw http.ResponseWriter, r *http.Request, _ func()) bool {
				written = written || r.URL.Path == "/sync/history"
				if r.URL.Path != "/sync/watched" || afterWriteOnly && !written {
					return false
				}
				_, _ = rw.Write([]byte(`[{"result":true,"simkl":501,"seasons":[{"number":3,"episodes":[{"number":2,"watched":true}]}]}]`))
				return true
			}
			e := w.engine(config.Backfill)
			want, writes := domain.ReasonNumberingUnverified, 0
			if afterWriteOnly {
				want, writes = domain.ReasonUnconfirmed, 1
			}
			if rep := w.cycle(e, apply); rep.Held[want] != 1 || rep.Written != 0 {
				t.Fatalf("%+v", rep)
			}
			w.now = w.now.Add(48 * time.Hour)
			if rep := w.cycle(e, apply); rep.Held[domain.ReasonNumberingUnverified] != 1 || len(w.s.Writes) != writes {
				t.Fatalf("%+v %v", rep, w.s.Writes)
			}
		})
	}
}

func TestAmbiguousAnimeWriteIsNotRepeated(t *testing.T) {
	w := animeWorld(t)
	w.n.Add(fakes.Ep("kitsu:1", 1, 2, at))
	w.s.Hook = func(_ http.ResponseWriter, r *http.Request, record func()) bool {
		if r.URL.Path != "/sync/history" {
			return false
		}
		record()
		panic(http.ErrAbortHandler)
	}
	if _, err := w.engine(config.Backfill).Cycle(ctx, apply); !httpx.IsKind(err, httpx.Network) {
		t.Fatalf("err = %v", err)
	}
	w.s.ClearHook()
	w.restart()
	if rep := w.cycle(w.engine(config.Backfill), apply); rep.AlreadyWatched != 1 || w.sentTimes("501:1:2") != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestAnimeSurvivesServiceFailures(t *testing.T) {
	for _, path := range []string{"/redirect", "/anime/501", "/anime/episodes/501", "/sync/watched", "/sync/history"} {
		for name, fail := range map[string]func(http.ResponseWriter){
			"429": func(rw http.ResponseWriter) {
				rw.WriteHeader(429)
				_, _ = rw.Write([]byte(`{"error":"user_limit_exceeded"}`))
			},
			"503":     func(rw http.ResponseWriter) { rw.WriteHeader(503) },
			"timeout": func(http.ResponseWriter) { time.Sleep(60 * time.Millisecond); panic(http.ErrAbortHandler) },
		} {
			t.Run(name+path, func(t *testing.T) {
				t.Parallel()
				w := animeWorld(t)
				w.n.Add(fakes.Ep("kitsu:1", 1, 2, at))
				w.s.Hook = func(rw http.ResponseWriter, r *http.Request, _ func()) bool {
					if r.URL.Path == path {
						fail(rw)
					}
					return r.URL.Path == path
				}
				e := w.engine(config.Backfill)
				if name == "timeout" {
					app := *w.app
					h := httpx.New("simkl", "test/1", 20*time.Millisecond)
					h.Sleep = instant
					app.HTTP = h
					e.Dest = app.Account(7, w.st, e.Owner)
				}
				if _, err := e.Cycle(ctx, apply); err == nil {
					t.Fatal("falha ignorada")
				}
				w.s.ClearHook()
				rep := w.cycle(w.engine(config.Backfill), apply)
				if rep.Written != 1 || w.sentTimes("501:1:2") != 1 {
					t.Fatalf("%+v %v", rep, w.s.Writes)
				}
			})
		}
	}
}

func TestAnimeProfileIsolation(t *testing.T) {
	w := animeWorld(t)
	other := fakes.Ep("kitsu:1", 1, 3, at)
	other.Profile = 2
	w.n.Add(fakes.Ep("kitsu:1", 1, 2, at), other)
	w.cycle(w.engine(config.Backfill), apply)
	if !w.s.Has("501:1:2") || w.s.Has("501:1:3") {
		t.Fatalf("%v", w.s.Watched)
	}
}

// The state left by v0.1.0-rc.1 is used as it is: old anime stays in the
// baseline, and what that version had to hold is freed without waiting a week.
func TestUpgradeFromVersionWithoutAnime(t *testing.T) {
	w := animeWorld(t)
	w.n.Add(fakes.Ep("kitsu:1", 1, 1, at))
	e := w.engine(config.FutureOnly)
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.n.Add(fakes.Ep("kitsu:1", 1, 2, at.Add(time.Hour)), fakes.Ep("mal:5", 1, 1, at))
	snap, err := e.Source.History(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.SaveSnapshot(ctx, e.Binding.ID(), snap.Items, snap.Cursor.Value, true, false); err != nil {
		t.Fatal(err)
	}
	week := w.now.Add(7 * 24 * time.Hour)
	if err := w.st.SaveHolds(ctx, e.Binding.ID(), []store.Hold{
		{Key: "kitsu:1|1|2", Reason: domain.ReasonAnime, RetryAt: week}, {Key: "mal:5|1|1", Reason: domain.ReasonAnime, RetryAt: week},
	}); err != nil {
		t.Fatal(err)
	}
	w.restart()
	rep := w.cycle(w.engine(config.FutureOnly), apply)
	if rep.Candidates != 1 || rep.Written != 1 || w.s.Has("501:1:1") || !w.s.Has("501:1:2") {
		t.Fatalf("%+v %v", rep, w.s.Watched)
	}
}

func TestAnimeAnalysis(t *testing.T) {
	w := animeWorld(t)
	w.s.Watched["501:1:1"] = "2020-01-01T00:00:00Z"
	for n := 1; n <= 5; n++ {
		w.n.Add(fakes.Ep("kitsu:1", 1, n, at))
	}
	w.n.Add(fakes.Movie("tt0000001", at))
	e := w.engine(config.FutureOnly)
	e.MaxWrites = 2 // must not hide items from the analysis
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	before, _ := w.st.Items(ctx, e.Binding.ID())
	rep := w.cycle(e, Options{Anime: true})
	if rep.Candidates != 5 || rep.AlreadyWatched != 1 || len(rep.Planned) != 4 || rep.Deferred != 0 {
		t.Fatalf("%+v", rep)
	}
	after, _ := w.st.Items(ctx, e.Binding.ID())
	if !reflect.DeepEqual(before, after) || len(w.s.Writes) != 0 {
		t.Fatal("a análise mudou algo")
	}
	if _, err := e.Cycle(ctx, Options{Anime: true, Apply: true}); !errors.Is(err, ErrAnimeReadOnly) {
		t.Fatalf("err = %v", err)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged {
		t.Fatal("a baseline de anime foi enviada")
	}
	// The one controlled write of the live validation.
	if rep := w.cycle(e, Options{Apply: true, Only: "kitsu:1|1|3"}); rep.Written != 1 || len(w.s.Writes) != 1 || len(w.s.Writes[0]) != 1 {
		t.Fatalf("%+v %v", rep, w.s.Writes)
	}
}

// linked is an anime known by IMDb. Its episodes are season s of TMDB and TVDB.
func linked(id int64, imdb string, s, episodes int) fakes.Show {
	show := fakes.Anime(id, fmt.Sprint(id), episodes)
	show.IMDB, show.TVDB = imdb, map[int][2]int{}
	for n := 1; n <= episodes; n++ {
		show.Episodes[[2]int{1, n}] = &[2]int{s, n}
		show.TVDB[n] = [2]int{s, n}
	}
	return show
}

func TestAnimeByIMDb(t *testing.T) {
	w := newWorld(t)
	w.s.Catalog["imdb:tt0000040"] = linked(540, "tt0000040", 1, 3)
	// TMDB and TVDB call it S2E9, SIMKL calls it 1: the number is translated.
	second := linked(541, "tt0000041", 2, 3)
	second.Episodes[[2]int{1, 1}], second.TVDB[1] = &[2]int{2, 9}, [2]int{2, 9}
	w.s.Catalog["imdb:tt0000041"] = second
	w.n.Add(fakes.Ep("tt0000040", 1, 2, at), fakes.Ep("tt0000041", 2, 9, at), fakes.Ep("tt0000010", 1, 1, at))
	e := w.engine(config.Backfill)
	rep := w.cycle(e, apply)
	if rep.Written != 3 || len(rep.Held) != 0 || w.s.Watched["540:1:2"] != "2026-11-01T20:00:00Z" || !w.s.Has("541:1:1") || !w.s.Has("110:1:1") {
		t.Fatalf("%+v %v", rep, w.s.Watched)
	}
	w.restart()
	if rep := w.cycle(w.engine(config.Backfill), apply); !rep.Unchanged || len(w.s.Writes) != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestUncertainAnimeByIMDbIsHeld(t *testing.T) {
	good := func() fakes.Show { return linked(540, "tt0000040", 1, 3) }
	for name, tt := range map[string]struct {
		change  func(*fakes.Show)
		season  int
		episode int
		want    domain.Reason
	}{
		"parte seguinte de anime dividido": {func(*fakes.Show) {}, 3, 13, domain.ReasonEpisodeUnknown},
		"só o TMDB concorda":               {func(s *fakes.Show) { s.TVDB[2] = [2]int{2, 1} }, 1, 2, domain.ReasonNumberingDiverges},
		"só o TVDB concorda":               {func(s *fakes.Show) { s.Episodes[[2]int{1, 2}] = &[2]int{2, 1} }, 1, 2, domain.ReasonNumberingDiverges},
		"sem ligação com o TVDB":           {func(s *fakes.Show) { delete(s.TVDB, 2) }, 1, 2, domain.ReasonNumberingDiverges},
		"dois episódios com o mesmo par":   {func(s *fakes.Show) { s.Episodes[[2]int{1, 3}] = &[2]int{1, 2}; s.TVDB[3] = [2]int{1, 2} }, 1, 2, domain.ReasonNumberingDiverges},
		"só um especial tem o par":         {func(s *fakes.Show) { s.Specials = []int{7} }, 1, 7, domain.ReasonEpisodeUnknown},
		"declara outro IMDb":               {func(s *fakes.Show) { s.IMDB = "tt0000099" }, 1, 2, domain.ReasonIDMismatch},
		"não declara IMDb":                 {func(s *fakes.Show) { s.IMDB = "" }, 1, 2, domain.ReasonIDMismatch},
		"filme de anime":                   {func(s *fakes.Show) { s.Format = "movie" }, 1, 2, domain.ReasonAnimeFormat},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			show := good()
			tt.change(&show)
			w.s.Catalog["imdb:tt0000040"] = show
			w.n.Add(fakes.Ep("tt0000040", tt.season, tt.episode, at), fakes.Movie("tt0000001", at))
			e := w.engine(config.Backfill)
			if rep := w.cycle(e, apply); rep.Held[tt.want] != 1 || len(rep.Held) != 1 || rep.Written != 1 {
				t.Fatalf("%+v", rep)
			}
			calls := w.s.Total()
			if rep := w.cycle(e, apply); !rep.Unchanged || w.s.Total() != calls {
				t.Fatal("anime retido gera chamadas a cada ciclo")
			}
		})
	}
}

func TestSameEpisodeUnderTwoIDsIsSentOnce(t *testing.T) {
	w := newWorld(t)
	show := linked(540, "tt0000040", 1, 3)
	show.Kitsu = "4"
	w.s.Catalog["imdb:tt0000040"], w.s.Catalog["kitsu:4"] = show, show
	w.n.Add(fakes.Ep("tt0000040", 1, 2, at), fakes.Ep("kitsu:4", 1, 2, at.Add(time.Hour)))
	e := w.engine(config.Backfill)
	if rep := w.cycle(e, apply); rep.Written != 1 || rep.Deferred != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, apply); rep.AlreadyWatched != 1 || w.sentTimes("540:1:2") != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged {
		t.Fatalf("%+v", rep)
	}
}

// v0.1.0-rc.1 cached the title as anime without checking it, and held the item
// for a week. Neither may decide anything now. What stays unsupported is not
// freed over and over.
func TestUpgradeFreesAnimeByIMDb(t *testing.T) {
	w := newWorld(t)
	other := linked(541, "tt0000099", 1, 3) // declares another ID
	w.s.Catalog["imdb:tt0000040"], w.s.Catalog["imdb:tt0000041"] = linked(540, "tt0000040", 1, 3), other
	w.s.Catalog["imdb:tt0000042"] = fakes.Show{SimklID: 542, Catalog: "anime", IMDB: "tt0000042", Format: "movie"}
	w.n.Add(fakes.Ep("tt0000040", 1, 2, at), fakes.Ep("tt0000041", 1, 2, at), fakes.Movie("tt0000042", at))
	e := w.engine(config.Backfill)
	snap, err := e.Source.History(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.SaveSnapshot(ctx, e.Binding.ID(), snap.Items, snap.Cursor.Value, true, false); err != nil {
		t.Fatal(err)
	}
	week := w.now.Add(7 * 24 * time.Hour)
	var holds []store.Hold
	for _, it := range snap.Items {
		holds = append(holds, store.Hold{Key: it.Key(), Reason: domain.ReasonAnime, RetryAt: week})
	}
	if err := w.st.SaveHolds(ctx, e.Binding.ID(), holds); err != nil {
		t.Fatal(err)
	}
	for id, simklID := range map[string]int64{"tt0000040": 540, "tt0000041": 541} {
		ref := domain.TitleRef{Provider: "imdb", ID: id, Kind: domain.Episode}
		if err := w.st.SaveTitle(ctx, ref, domain.Title{SimklID: simklID, Catalog: "anime"}, week); err != nil {
			t.Fatal(err)
		}
	}
	if rep := w.cycle(e, apply); rep.Candidates != 2 || rep.Written != 1 || rep.Held[domain.ReasonIDMismatch] != 1 || !w.s.Has("540:1:2") {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged {
		t.Fatalf("%+v", rep)
	}
}
