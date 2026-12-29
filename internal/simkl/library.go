package simkl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

// LibraryItem is a title in the user's SIMKL library.
type LibraryItem struct {
	Kind      domain.Kind
	SimklID   int64
	IDs       map[string]string // imdb, tmdb and tvdb, when SIMKL knows them
	Completed bool
	// Count is how many episodes SIMKL considers watched. Episodes may list
	// fewer: a show marked complete in one action has no record of each.
	Count    int
	Episodes []EpisodeRef
}

// Library downloads the whole library. SIMKL's rules forbid doing this on a
// timer, so it is only for commands a person runs.
func (c *Client) Library(ctx context.Context) ([]LibraryItem, error) {
	var out []LibraryItem
	for _, part := range []struct {
		path, key string
		kind      domain.Kind
		q         url.Values
	}{
		{"movies", "movies", domain.Movie, nil},
		{"shows", "shows", domain.Episode, url.Values{"extended": {"full"}, "include_all_episodes": {"original"}}},
		{"anime", "anime", domain.Anime, nil},
	} {
		op := "sync/all-items/" + part.path
		resp, err := c.call(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.url("/"+op, part.q), Idempotent: true})
		if err != nil {
			return nil, err
		}
		type title struct {
			IDs map[string]any `json:"ids"`
		}
		var body map[string][]struct {
			Status  string `json:"status"`
			Count   int    `json:"watched_episodes_count"`
			Movie   *title `json:"movie"`
			Show    *title `json:"show"`
			Seasons []struct {
				Number   *int `json:"number"`
				Episodes []struct {
					Number *int `json:"number"`
				} `json:"episodes"`
			} `json:"seasons"`
		}
		if err := c.http.Decode(op, resp.Body, &body); err != nil { // an empty library is {} or null
			return nil, err
		}
		for _, row := range body[part.key] {
			t := row.Show
			if part.kind == domain.Movie {
				t = row.Movie
			}
			if t == nil || row.Status == "" {
				return nil, c.http.ContractError(op, "item sem título ou situação")
			}
			it := LibraryItem{Kind: part.kind, IDs: map[string]string{}, Completed: row.Status == "completed", Count: row.Count}
			for name, v := range t.IDs {
				id := ""
				switch v := v.(type) {
				case string:
					id = v
				case float64:
					id = strconv.FormatInt(int64(v), 10)
				}
				if name == "simkl" {
					it.SimklID, _ = strconv.ParseInt(id, 10, 64) // checked below
				} else if id != "" && (name == "imdb" || name == "tmdb" || name == "tvdb") {
					it.IDs[name] = id
				}
			}
			if it.SimklID == 0 {
				return nil, c.http.ContractError(op, "item sem ID do SIMKL")
			}
			for _, s := range row.Seasons {
				for _, e := range s.Episodes {
					if s.Number == nil || e.Number == nil {
						return nil, c.http.ContractError(op, "episódio sem número")
					}
					it.Episodes = append(it.Episodes, EpisodeRef{*s.Number, *e.Number})
				}
			}
			out = append(out, it)
		}
	}
	return out, nil
}
