package sync

import (
	"testing"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
)

func TestIdentify(t *testing.T) {
	w := newWorld(t)
	w.s.Catalog["kitsu:55"] = fakes.Anime(155, "55", 12)
	w.s.Catalog["tmdb:1000"] = fakes.Series(110, "1000", 5)
	diverges := fakes.Series(111, "1001", 5)
	diverges.Episodes[[2]int{1, 2}] = &[2]int{1, 3}
	w.s.Catalog["imdb:tt0000011"] = diverges
	e := w.engine(config.FutureOnly)
	for _, c := range []struct {
		typ, id string
		want    simkl.Play
		reason  domain.Reason
	}{
		{"movie", "tt0000001", simkl.Play{SimklID: 101, Kind: domain.Movie}, ""},
		{"series", "tt0000010:1:2", simkl.Play{SimklID: 110, Kind: domain.Episode, Season: 1, Episode: 2}, ""},
		{"series", "tmdb:1000:1:2", simkl.Play{SimklID: 110, Kind: domain.Episode, Season: 1, Episode: 2}, ""},
		{"series", "kitsu:55:12", simkl.Play{SimklID: 155, Kind: domain.Anime, Season: 1, Episode: 12}, ""},
		{"anime", "kitsu:55:12", simkl.Play{SimklID: 155, Kind: domain.Anime, Season: 1, Episode: 12}, ""},
		{"series", "kitsu:55:13", simkl.Play{}, domain.ReasonEpisodeUnknown},
		{"series", "tt0000011:1:2", simkl.Play{}, domain.ReasonNumberingDiverges},
		{"series", "tt0000010", simkl.Play{}, domain.ReasonMissingEpisode},
		{"series", "tt0000010:1:02", simkl.Play{}, domain.ReasonInvalidID},
		{"series", "tt0000010:0:1", simkl.Play{}, domain.ReasonSpecial},
		{"movie", "tt0000099", simkl.Play{}, domain.ReasonTitleUnresolved},
		{"movie", "tt0000010", simkl.Play{}, domain.ReasonTypeMismatch},
		{"channel", "tt0000001", simkl.Play{}, domain.ReasonInvalidType},
	} {
		got, reason, err := e.Identify(ctx, c.typ, c.id)
		if err != nil || got != c.want || reason != c.reason {
			t.Errorf("%s %s: %+v %q %v", c.typ, c.id, got, reason, err)
		}
	}
	if n := w.s.Count("/sync/history"); n != 0 {
		t.Fatal("gravou")
	}
}

// What a stop marks at SIMKL must not be sent again by the history sync.
func TestScrobbledItemIsNotSentTwice(t *testing.T) {
	w := newWorld(t)
	e := w.engine(config.FutureOnly)
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	p, _, err := e.Identify(ctx, "series", "tt0000010:1:2")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := w.app.Account(7, w.st, "outro").Scrobble(ctx, "stop", p, 95); err != nil || got != "scrobble" {
		t.Fatal(got, err)
	}
	w.n.Add(fakes.Ep("tt0000010", 1, 2, w.now))
	rep := w.cycle(e, apply)
	if rep.AlreadyWatched != 1 || rep.Written != 0 || len(w.s.Writes) != 0 {
		t.Fatalf("%+v %v", rep, w.s.Writes)
	}
}
