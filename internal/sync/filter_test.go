package sync

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// backfillWorld has six old items and one new one.
func backfillWorld(t *testing.T) (*world, *Engine) {
	w := animeWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at.AddDate(0, -1, 0)), fakes.Ep("kitsu:1", 1, 1, at),
		fakes.Ep("tt0000010", 1, 1, at), fakes.Ep("tt0000010", 1, 2, at.AddDate(0, -1, 0)), fakes.Row{Profile: 1, ID: "tt0000010", Type: "series", WatchedAt: at.UnixMilli()})
	e := w.engine(config.FutureOnly)
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.n.Add(fakes.Ep("tt0000010", 1, 3, at))
	return w, e
}

func TestFilterSelectsOnlyOldItems(t *testing.T) {
	month := at.AddDate(0, 0, -7)
	for name, tt := range map[string]struct {
		f    Filter
		want []string
	}{
		"tudo":         {Filter{}, []string{"kitsu:1|1|1", "tt0000001|-|-", "tt0000010|1|1", "tt0000002|-|-", "tt0000010|1|2"}},
		"título":       {Filter{Titles: []string{"tt0000010"}}, []string{"tt0000010|1|1", "tt0000010|1|2"}},
		"dois títulos": {Filter{Titles: []string{"tt0000001", "kitsu:1"}}, []string{"kitsu:1|1|1", "tt0000001|-|-"}},
		"filmes":       {Filter{Kind: domain.Movie}, []string{"tt0000001|-|-", "tt0000002|-|-"}},
		"séries":       {Filter{Kind: domain.Episode}, []string{"tt0000010|1|1", "tt0000010|1|2"}},
		"anime":        {Filter{Kind: domain.Anime}, []string{"kitsu:1|1|1"}},
		"desde":        {Filter{Since: month}, []string{"kitsu:1|1|1", "tt0000001|-|-", "tt0000010|1|1"}},
		"até":          {Filter{Until: month}, []string{"tt0000002|-|-", "tt0000010|1|2"}},
		"combinado":    {Filter{Kind: domain.Movie, Until: month}, []string{"tt0000002|-|-"}},
	} {
		t.Run(name, func(t *testing.T) {
			w, e := backfillWorld(t)
			var got []string
			for _, p := range w.cycle(e, Options{Backfill: &tt.f}).Planned {
				got = append(got, p.Key)
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) || len(w.s.Writes) != 0 {
				t.Fatalf("%v", got)
			}
		})
	}
}

func TestFilterBoundaries(t *testing.T) {
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	f := Filter{Since: day, Until: day.AddDate(0, 0, 1)}
	for offset, want := range map[time.Duration]bool{-time.Millisecond: false, 0: true, 24*time.Hour - time.Millisecond: true, 24 * time.Hour: false} {
		it := store.Item{State: store.Baseline, WatchedItem: domain.WatchedItem{ContentID: "tt1", WatchedAtMS: day.Add(offset).UnixMilli()}}
		if f.match(it, at) != want {
			t.Errorf("%v: esperado %v", offset, want)
		}
	}
}

func TestSelectiveBackfillWritesOnlyTheConfirmedPlan(t *testing.T) {
	w, e := backfillWorld(t)
	w.s.Watched["110:1:1"] = "2020-01-01T00:00:00Z"
	f := &Filter{Titles: []string{"tt0000010"}}
	if _, err := e.Cycle(ctx, Options{Apply: true, Backfill: f, Expect: 2}); !errors.Is(err, ErrPlanChanged) || len(w.s.Writes) != 0 {
		t.Fatalf("err = %v", err)
	}
	if _, err := e.Cycle(ctx, Options{Apply: true, Backfill: &Filter{}, Expect: 5}); !errors.Is(err, ErrFilterRequired) {
		t.Fatalf("err = %v", err)
	}
	if rep := w.cycle(e, Options{Apply: true, Backfill: f, Expect: 1}); rep.Written != 1 || !w.s.Has("110:1:2") || len(w.s.Watched) != 2 {
		t.Fatalf("%+v %v", rep, w.s.Watched)
	}
	if got := w.s.Watched["110:1:2"]; got != at.AddDate(0, -1, 0).Format(time.RFC3339) {
		t.Fatalf("data não preservada: %s", got)
	}
	w.restart()
	// The worker goes on as before: the new item, and nothing old.
	if rep := w.cycle(w.engine(config.FutureOnly), apply); rep.Candidates != 1 || rep.Written != 1 || !w.s.Has("110:1:3") || len(w.s.Watched) != 3 {
		t.Fatalf("%+v %v", rep, w.s.Watched)
	}
}

func TestSelectiveBackfillNeedsWriteModeAndBaseline(t *testing.T) {
	w, _ := backfillWorld(t)
	f := &Filter{Kind: domain.Movie}
	if _, err := w.engine(config.Preview).Cycle(ctx, Options{Apply: true, Backfill: f, Expect: 2}); !errors.Is(err, ErrPreviewOnly) {
		t.Fatalf("err = %v", err)
	}
	if rep := w.cycle(w.engine(config.Preview), Options{Backfill: f}); len(rep.Planned) != 2 {
		t.Fatalf("%+v", rep)
	}
	fresh := newWorld(t)
	fresh.n.Add(fakes.Movie("tt0000001", at))
	if _, err := fresh.engine(config.Preview).Cycle(ctx, Options{Backfill: f}); !errors.Is(err, ErrBaselineMissing) {
		t.Fatalf("err = %v", err)
	}
}

// The limit applies to what is written, not to what is looked at, so items
// already watched cannot hide the ones that are missing.
func TestSelectiveBackfillLimit(t *testing.T) {
	w := newWorld(t)
	for n := 1; n <= 5; n++ {
		w.n.Add(fakes.Ep("tt0000010", 1, n, at.Add(-time.Duration(n)*time.Hour)))
	}
	w.s.Watched["110:1:1"], w.s.Watched["110:1:2"] = "2020-01-01T00:00:00Z", "2020-01-01T00:00:00Z"
	e := w.engine(config.FutureOnly)
	e.MaxWrites = 2
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	f := &Filter{Kind: domain.Episode}
	if rep := w.cycle(e, Options{Backfill: f}); rep.AlreadyWatched != 2 || len(rep.Planned) != 2 || rep.Deferred != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, Options{Apply: true, Backfill: f, Expect: 2}); rep.Written != 2 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, Options{Apply: true, Backfill: f, Expect: 1}); rep.Written != 1 || len(w.s.Watched) != 5 {
		t.Fatalf("%+v", rep)
	}
	if _, err := e.Cycle(ctx, Options{Backfill: f}); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("err = %v", err)
	}
}
