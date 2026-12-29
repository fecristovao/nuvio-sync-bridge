package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// compare shows what SIMKL has as watched and Nuvio does not. It writes to
// neither, and is the evidence ADR-0013 asks for.
func (a *app) compare(ctx context.Context, name string) error {
	if err := a.cfg.RequireSync(); err != nil {
		return err
	}
	b, err := pick(a.cfg.Bindings, name)
	if err != nil {
		return err
	}
	src, err := a.nuvio()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	verify := func() error { return src.VerifyProfile(ctx, b.NuvioAccountID, b.NuvioProfileIndex, b.NuvioProfileUUID) }
	if err := verify(); err != nil {
		return err
	}
	snap, err := src.History(ctx, b.NuvioProfileIndex)
	if err != nil {
		return err
	}
	if err := verify(); err != nil { // the history was read by index
		return err
	}
	dest := a.simkl.Account(b.SimklAccountID, st, a.owner)
	if err := dest.VerifyAccount(ctx); err != nil {
		return err
	}
	lib, err := dest.Library(ctx)
	if err != nil {
		return err
	}
	diff(snap.Items, lib).print(a.out)
	return nil
}

type difference struct {
	matched                    int      // movies and episodes on both sides
	movies                     []string // missing at Nuvio
	newShows                   []string // shows Nuvio has nothing of
	knownShows                 []string // shows Nuvio has in part
	newEpisodes, knownEpisodes int
	specials                   int // episodes of season 0, not compared
	unlisted                   int // watched episodes SIMKL counts but does not list
	anime                      int // titles, not compared
	noID                       int // titles without an ID that Nuvio uses
}

func diff(items []domain.WatchedItem, lib []simkl.LibraryItem) difference {
	type place struct {
		id string
		ep simkl.EpisodeRef
	}
	movies, episodes, shows := map[string]bool{}, map[place]bool{}, map[string]bool{}
	for _, w := range items {
		provider, id, reason := mapping.ParseID(w.ContentID)
		if reason != "" {
			continue
		}
		id = provider + ":" + id
		if w.ContentType == "movie" {
			movies[id] = true
			continue
		}
		shows[id] = true
		if w.Season != nil && w.Episode != nil {
			episodes[place{id, simkl.EpisodeRef{Season: *w.Season, Episode: *w.Episode}}] = true
		}
	}
	var d difference
	for _, it := range lib {
		if it.Kind == domain.Anime {
			d.anime++ // its numbering cannot be compared pair by pair
			continue
		}
		watched := it.Completed
		if it.Kind == domain.Episode {
			watched = len(it.Episodes) > 0 || it.Count > 0
		}
		if !watched {
			continue
		}
		var ids []string
		for _, provider := range []string{"imdb", "tmdb", "tvdb"} {
			if id := it.IDs[provider]; id != "" {
				ids = append(ids, provider+":"+id)
			}
		}
		if len(ids) == 0 {
			d.noID++
			continue
		}
		label := ids[0]
		if it.Kind == domain.Movie {
			if slices.ContainsFunc(ids, func(id string) bool { return movies[id] }) {
				d.matched++
			} else {
				d.movies = append(d.movies, label)
			}
			continue
		}
		missing := 0
		for _, ep := range it.Episodes {
			switch {
			case ep.Season == 0:
				d.specials++
			case slices.ContainsFunc(ids, func(id string) bool { return episodes[place{id, ep}] }):
				d.matched++
			default:
				missing++
			}
		}
		d.unlisted += max(0, it.Count-len(it.Episodes))
		if missing == 0 {
			continue
		}
		line := fmt.Sprintf("%s: %d", label, missing)
		if slices.ContainsFunc(ids, func(id string) bool { return shows[id] }) {
			d.knownShows = append(d.knownShows, line)
			d.knownEpisodes += missing
		} else {
			d.newShows = append(d.newShows, line)
			d.newEpisodes += missing
		}
	}
	return d
}

func (d difference) print(out io.Writer) {
	fmt.Fprintf(out, "Comparação: nada foi gravado\nassistidos nos dois: %d\n", d.matched)
	for _, part := range []struct {
		title string
		lines []string
	}{
		{fmt.Sprintf("filmes só no SIMKL: %d", len(d.movies)), d.movies},
		{fmt.Sprintf("episódios só no SIMKL, em séries que o Nuvio não tem: %d", d.newEpisodes), d.newShows},
		{fmt.Sprintf("episódios só no SIMKL, em séries que o Nuvio tem em parte: %d", d.knownEpisodes), d.knownShows},
	} {
		slices.Sort(part.lines)
		fmt.Fprintln(out, part.title)
		if len(part.lines) > 0 {
			fmt.Fprintln(out, "  "+strings.Join(part.lines, "\n  "))
		}
	}
	fmt.Fprintf(out, "não comparados:\n  títulos de anime: %d\n  especiais: %d\n  episódios que o SIMKL conta sem listar: %d\n  títulos sem ID em comum: %d\n",
		d.anime, d.specials, d.unlisted, d.noID)
	if d.knownEpisodes > 0 {
		fmt.Fprintln(out, "Em séries que o Nuvio tem em parte, a diferença pode ser só de numeração.")
	}
}
