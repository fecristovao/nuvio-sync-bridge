package simkl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

// Change is a title whose entry changed, with what is watched of it.
type Change struct {
	Kind      domain.Kind
	SimklID   int64
	Title     string
	IDs       map[string]string // imdb, tmdb, tvdb and kitsu, when SIMKL knows them
	WatchedAt time.Time         // movies only; zero when not watched
	Episodes  []WatchedEpisode  // only those with a record and a date of their own
}

// WatchedEpisode is in SIMKL's numbering.
type WatchedEpisode struct {
	EpisodeRef
	At time.Time
}

// LastActivity is the instant anything last changed in the account, exactly as
// SIMKL wrote it. It is the only thing that may be asked on a timer.
func (c *Client) LastActivity(ctx context.Context) (string, error) {
	const op = "sync/activities"
	resp, err := c.call(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.url("/"+op, nil), Idempotent: true})
	if err != nil {
		return "", err
	}
	var out struct {
		All string `json:"all"`
	}
	if err := c.http.Decode(op, resp.Body, &out); err != nil {
		return "", err
	}
	if _, err := time.Parse(time.RFC3339, out.All); err != nil {
		return "", c.http.ContractError(op, "instante ausente ou inválido")
	}
	return out.All, nil
}

// Changes returns what changed strictly after since, a value LastActivity gave.
func (c *Client) Changes(ctx context.Context, since string) ([]Change, error) {
	const op = "sync/all-items"
	if _, err := time.Parse(time.RFC3339, since); err != nil { // without it the whole library would come
		return nil, c.http.ContractError(op, "instante de partida inválido")
	}
	q := url.Values{"date_from": {since}, "extended": {"full"}, "episode_watched_at": {"yes"}, "include_all_episodes": {"original"}}
	resp, err := c.call(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.url("/"+op, q), Idempotent: true})
	if err != nil {
		return nil, err
	}
	type title struct {
		Title string         `json:"title"`
		IDs   map[string]any `json:"ids"`
	}
	type row struct {
		Status      string  `json:"status"`
		LastWatched *string `json:"last_watched_at"`
		Movie       *title  `json:"movie"`
		Show        *title  `json:"show"`
		Seasons     []struct {
			Number   *int `json:"number"`
			Episodes []struct {
				Number    *int    `json:"number"`
				WatchedAt *string `json:"watched_at"`
			} `json:"episodes"`
		} `json:"seasons"`
	}
	var body struct {
		Movies []row `json:"movies"`
		Shows  []row `json:"shows"`
		Anime  []row `json:"anime"`
	}
	if err := c.http.Decode(op, resp.Body, &body); err != nil { // nothing new is {} or null
		return nil, err
	}
	var out []Change
	for _, part := range []struct {
		kind domain.Kind
		rows []row
	}{{domain.Movie, body.Movies}, {domain.Episode, body.Shows}, {domain.Anime, body.Anime}} {
		for _, r := range part.rows {
			t := r.Show
			if part.kind == domain.Movie {
				t = r.Movie
			}
			if t == nil || r.Status == "" {
				return nil, c.http.ContractError(op, "item sem título ou situação")
			}
			ch := Change{Kind: part.kind, Title: t.Title, IDs: map[string]string{}}
			for name, v := range t.IDs {
				id, _ := v.(string)
				if n, ok := v.(float64); ok {
					id = strconv.FormatInt(int64(n), 10)
				}
				switch {
				case name == "simkl":
					ch.SimklID, _ = strconv.ParseInt(id, 10, 64) // checked below
				case id != "" && (name == "imdb" || name == "tmdb" || name == "tvdb" || name == "kitsu"):
					ch.IDs[name] = id
				}
			}
			if ch.SimklID <= 0 {
				return nil, c.http.ContractError(op, "item sem ID do SIMKL")
			}
			if part.kind == domain.Movie && r.Status == "completed" {
				ch.WatchedAt = instant(r.LastWatched)
			}
			for _, s := range r.Seasons {
				for _, e := range s.Episodes {
					if s.Number == nil || e.Number == nil {
						return nil, c.http.ContractError(op, "episódio sem número")
					}
					if at := instant(e.WatchedAt); !at.IsZero() {
						ch.Episodes = append(ch.Episodes, WatchedEpisode{EpisodeRef{*s.Number, *e.Number}, at})
					}
				}
			}
			out = append(out, ch)
		}
	}
	return out, nil
}

// instant is zero for a missing or unreadable date: the item is then left out.
func instant(s *string) time.Time {
	if s == nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return time.Time{}
	}
	return t
}
