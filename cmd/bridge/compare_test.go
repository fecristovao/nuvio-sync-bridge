package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
)

func TestDiff(t *testing.T) {
	ep := func(id string, s, e int) domain.WatchedItem {
		return domain.WatchedItem{ContentID: id, ContentType: "series", Season: &s, Episode: &e}
	}
	d := diff([]domain.WatchedItem{
		{ContentID: "tt0000001", ContentType: "movie"}, {ContentID: "tmdb:5", ContentType: "movie"},
		{ContentID: "tt0000003", ContentType: "series"}, // marked without an episode
		ep("tt0000010", 1, 1),
	}, []simkl.LibraryItem{
		{Kind: domain.Movie, Completed: true, IDs: map[string]string{"imdb": "tt0000001"}},
		{Kind: domain.Movie, Completed: true, IDs: map[string]string{"imdb": "tt0000005", "tmdb": "5"}}, // same movie, other ID
		{Kind: domain.Movie, Completed: true, IDs: map[string]string{"imdb": "tt0000002"}},
		{Kind: domain.Movie, Completed: true, IDs: map[string]string{"imdb": "tt0000003"}}, // a series there is not this movie
		{Kind: domain.Movie, IDs: map[string]string{"imdb": "tt0000004"}},                  // planned only
		{Kind: domain.Movie, Completed: true},
		{Kind: domain.Episode, Count: 5, IDs: map[string]string{"imdb": "tt0000010"}, Episodes: []simkl.EpisodeRef{{Season: 1, Episode: 1}, {Season: 1, Episode: 2}, {Season: 0, Episode: 1}}},
		{Kind: domain.Episode, Count: 1, IDs: map[string]string{"imdb": "tt0000011"}, Episodes: []simkl.EpisodeRef{{Season: 1, Episode: 1}}},
		{Kind: domain.Episode, IDs: map[string]string{"imdb": "tt0000012"}},
		{Kind: domain.Anime, Completed: true},
	})
	if d.matched != 3 || !slices.Equal(d.movies, []string{"imdb:tt0000002", "imdb:tt0000003"}) || !slices.Equal(d.knownShows, []string{"imdb:tt0000010: 1"}) ||
		!slices.Equal(d.newShows, []string{"imdb:tt0000011: 1"}) || d.knownEpisodes != 1 || d.newEpisodes != 1 || d.specials != 1 || d.unlisted != 2 || d.anime != 1 || d.noID != 1 {
		t.Fatalf("%+v", d)
	}
}

func TestCompare(t *testing.T) {
	r := newRig(t)
	answers := map[string]string{
		"/sync/all-items/movies": `{"movies":[{"status":"completed","movie":{"ids":{"simkl":101,"imdb":"tt0000001"}}},{"status":"completed","movie":{"ids":{"simkl":102,"imdb":"tt0000002","tmdb":7}}}]}`,
		"/sync/all-items/shows":  `{"shows":[{"status":"watching","watched_episodes_count":1,"show":{"ids":{"simkl":110,"imdb":"tt0000010"}},"seasons":[{"number":1,"episodes":[{"number":2}]}]}]}`,
		"/sync/all-items/anime":  `null`,
	}
	r.s.Hook = func(w http.ResponseWriter, req *http.Request, _ func()) bool {
		body, ok := answers[req.URL.Path]
		if ok {
			_, _ = w.Write([]byte(body))
		}
		return ok
	}
	out, err := r.run("compare")
	if err != nil || !strings.Contains(out, "assistidos nos dois: 1\n") || !strings.Contains(out, "imdb:tt0000002") || !strings.Contains(out, "imdb:tt0000010: 1") {
		t.Fatalf("%v\n%s", err, out)
	}
	if r.s.Count("/sync/history") != 0 || r.n.Count("sync_push_watched_items") != 0 {
		t.Fatal("a comparação gravou")
	}
	for name, body := range map[string]string{
		"sem título": `{"movies":[{"status":"completed"}]}`, "sem situação": `{"movies":[{"movie":{"ids":{"simkl":1}}}]}`,
		"sem ID": `{"movies":[{"status":"completed","movie":{"ids":{}}}]}`, "outro formato": `[]`,
	} {
		answers["/sync/all-items/movies"] = body
		if out, err := r.run("compare"); err == nil || !strings.Contains(err.Error(), "contract") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	r.n.Profiles = []fakes.Profile{{ID: fakes.ProfileB, Index: 1}}
	if _, err := r.run("compare"); err == nil {
		t.Error("perfil trocado aceito")
	}
}
