// Package simkl talks to the SIMKL API with AUTH V2.
// Contracts and evidence: docs/api-contracts.md.
package simkl

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

const appName = "nuvio-sync-bridge"

// LookupLimit is the largest batch used with /sync/watched (documented cap: 100).
const LookupLimit = 50

// Client calls SIMKL on behalf of one account.
type Client struct {
	base, clientID, version string
	http                    *httpx.Client
	now                     func() time.Time
	tokens                  TokenStore
	account                 int64
	fixed                   string // access token used once, right after login
	owner                   struct{ account, process string }
	renewAfter              time.Time // no early renewal before this
	log                     *slog.Logger
}

// App is the part shared by every account: identity, HTTP and pacing.
type App struct {
	Base, ClientID, Version string
	HTTP                    *httpx.Client
	Log                     *slog.Logger
}

// NewApp prepares the shared HTTP client: serial requests, at most 1 POST/s.
func NewApp(base, clientID, version string, timeout time.Duration) *App {
	h := httpx.New("simkl", appName+"/"+version, timeout)
	h.Classify = classify
	h.Gate = pacer(h, 1100*time.Millisecond, 150*time.Millisecond)
	return &App{Base: base, ClientID: clientID, Version: version, HTTP: h, Log: slog.New(slog.DiscardHandler)}
}

// Account returns a client bound to a stored grant. process identifies this
// process when tokens are refreshed.
func (a *App) Account(id int64, tokens TokenStore, process string) *Client {
	c := &Client{base: a.Base, clientID: a.ClientID, version: a.Version, http: a.HTTP, now: time.Now, tokens: tokens, account: id, log: a.Log}
	c.owner.account, c.owner.process = strconv.FormatInt(id, 10), process
	return c
}

// Login returns a client with no account, usable only for the device flow.
func (a *App) Login() *Client {
	return &Client{base: a.Base, clientID: a.ClientID, version: a.Version, http: a.HTTP, now: time.Now}
}

// WithToken returns a copy that uses a freshly issued token.
func (c *Client) WithToken(t domain.Token) *Client {
	cp := *c
	cp.fixed = t.Access
	return &cp
}

func pacer(h *httpx.Client, post, get time.Duration) func(context.Context, string) error {
	var mu sync.Mutex
	var next time.Time
	return func(ctx context.Context, method string) error {
		mu.Lock()
		defer mu.Unlock()
		if wait := time.Until(next); wait > 0 {
			if err := h.Sleep(ctx, wait); err != nil {
				return err
			}
		}
		gap := get
		if method == http.MethodPost {
			gap = post
		}
		next = time.Now().Add(gap)
		return nil
	}
}

func classify(status int, code string, _ http.Header, e *httpx.Error) {
	switch {
	case strings.EqualFold(code, "rate_limit"): // burst limit (429) or write lock (400)
		e.Kind = httpx.RateLimited
		e.RetryAfter = 2 * time.Second // the header carries the daily reset, not this one
	case code == "user_limit_exceeded" || code == "app_limit_exceeded":
		e.Kind = httpx.Quota
		if e.RetryAfter == 0 {
			e.RetryAfter = time.Hour
		}
	case status == http.StatusPreconditionFailed: // bad client_id or throttling block
		e.Kind = httpx.Quota
		e.RetryAfter = max(e.RetryAfter, time.Hour)
	}
}

func (c *Client) url(path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("client_id", c.clientID)
	q.Set("app-name", appName)
	q.Set("app-version", c.version)
	return c.base + path + "?" + q.Encode()
}

// call sends an authenticated request, renewing the token once on 401.
// A 401 is refused before processing, so repeating a write after it is safe.
func (c *Client) call(ctx context.Context, r httpx.Request) (*httpx.Response, error) {
	rejected := ""
	for {
		tok, err := c.accessToken(ctx, rejected)
		if err != nil {
			return nil, err
		}
		r.Header = http.Header{"Authorization": {"Bearer " + tok}}
		resp, err := c.http.Do(ctx, r)
		if httpx.IsKind(err, httpx.Auth) && rejected == "" {
			rejected = tok
			continue
		}
		return resp, err
	}
}

// AccountID returns the SIMKL account behind the token.
func (c *Client) AccountID(ctx context.Context) (int64, error) {
	const op = "users/settings"
	resp, err := c.call(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.url("/users/settings", nil), Idempotent: true})
	if err != nil {
		return 0, err
	}
	var out struct {
		Account struct {
			ID int64 `json:"id"`
		} `json:"account"`
	}
	if err := c.http.Decode(op, resp.Body, &out); err != nil {
		return 0, err
	}
	if out.Account.ID <= 0 {
		return 0, c.http.ContractError(op, "account.id ausente")
	}
	return out.Account.ID, nil
}

// VerifyAccount fails unless the token belongs to the bound account.
func (c *Client) VerifyAccount(ctx context.Context) error {
	id, err := c.AccountID(ctx)
	if err != nil {
		return err
	}
	if id != c.account {
		return errors.New("simkl: a conta autenticada não é a da associação")
	}
	return nil
}

var titlePath = regexp.MustCompile(`^/(movies|tv|anime)/([1-9][0-9]{0,17})(/|$)`)

// Resolve maps one external ID to a SIMKL title without following the redirect.
// An empty Catalog means SIMKL did not return a title page.
func (c *Client) Resolve(ctx context.Context, ref domain.TitleRef) (domain.Title, error) {
	q := url.Values{"to": {"simkl"}, ref.Provider: {ref.ID}, "type": {"movie"}}
	switch ref.Kind {
	case domain.Episode:
		q.Set("type", "tv")
	case domain.Anime:
		q.Set("type", "anime")
	}
	resp, err := c.http.Do(ctx, httpx.Request{Op: "redirect", Method: http.MethodGet, URL: c.url("/redirect", q), Idempotent: true})
	var he *httpx.Error
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return domain.Title{}, nil
	}
	if err != nil {
		return domain.Title{}, err
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || (loc.Host != "simkl.com" && loc.Host != "www.simkl.com") {
		return domain.Title{}, nil
	}
	m := titlePath.FindStringSubmatch(loc.Path)
	if m == nil {
		return domain.Title{}, nil
	}
	id, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return domain.Title{}, nil
	}
	return domain.Title{SimklID: id, Catalog: m[1]}, nil
}

// catalog reads a public, CDN-cached endpoint. These must not carry a token.
func (c *Client) catalog(ctx context.Context, op, path string, into any) error {
	resp, err := c.http.Do(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.url(path, nil), Idempotent: true})
	if err != nil {
		return err
	}
	return c.http.Decode(op, resp.Body, into)
}

// ShowID returns the ID a show declares at a provider, or "" when it has none.
func (c *Client) ShowID(ctx context.Context, simklID int64, provider string) (string, error) {
	id, _, err := c.detail(ctx, "tv", simklID, provider)
	return id, err
}

// AnimeDetail returns the ID an anime declares at a provider and its format,
// such as tv, ova or movie. Either is "" when SIMKL has none.
func (c *Client) AnimeDetail(ctx context.Context, simklID int64, provider string) (id, format string, err error) {
	return c.detail(ctx, "anime", simklID, provider)
}

func (c *Client) detail(ctx context.Context, section string, simklID int64, provider string) (id, format string, err error) {
	op := section + "/detail"
	var raw json.RawMessage
	if err := c.catalog(ctx, op, "/"+section+"/"+strconv.FormatInt(simklID, 10), &raw); err != nil {
		return "", "", err
	}
	if string(raw) == "[]" { // documented reply for an unknown ID
		return "", "", nil
	}
	var out struct {
		IDs    map[string]any `json:"ids"`
		Format string         `json:"anime_type"`
	}
	if err := c.http.Decode(op, raw, &out); err != nil {
		return "", "", err
	}
	switch v := out.IDs[provider].(type) {
	case nil:
		return "", out.Format, nil
	case string:
		return v, out.Format, nil
	}
	return "", "", c.http.ContractError(op, "ID externo não é texto")
}

// EpisodeRef is a season and episode pair.
type EpisodeRef struct{ Season, Episode int }

// Episodes lists a show's episodes in SIMKL numbering. The value is the TMDB
// numbering of the same episode, or nil when SIMKL has no TMDB match.
func (c *Client) Episodes(ctx context.Context, simklID int64) (map[EpisodeRef]*EpisodeRef, error) {
	const op = "tv/episodes"
	var rows []struct {
		Season  *int   `json:"season"`
		Episode *int   `json:"episode"`
		Type    string `json:"type"`
		TMDB    *struct {
			Season  int `json:"season"`
			Episode int `json:"episode"`
		} `json:"tmdb"`
	}
	if err := c.catalog(ctx, op, "/tv/episodes/"+strconv.FormatInt(simklID, 10), &rows); err != nil {
		return nil, err
	}
	out := make(map[EpisodeRef]*EpisodeRef, len(rows))
	for _, r := range rows {
		if r.Season == nil || r.Episode == nil || r.Type != "episode" {
			continue // specials are not supported
		}
		var tmdb *EpisodeRef
		if r.TMDB != nil {
			tmdb = &EpisodeRef{r.TMDB.Season, r.TMDB.Episode}
		}
		out[EpisodeRef{*r.Season, *r.Episode}] = tmdb
	}
	return out, nil
}

// AnimeEpisode is an episode in SIMKL's flat numbering, with the numbers other
// catalogs give it, or nil when SIMKL links none.
type AnimeEpisode struct {
	Number     int
	Special    bool
	TMDB, TVDB *EpisodeRef
}

// AnimeEpisodes lists an anime's episodes and specials.
func (c *Client) AnimeEpisodes(ctx context.Context, simklID int64) ([]AnimeEpisode, error) {
	const op = "anime/episodes"
	type pair struct {
		Season  *int `json:"season"`
		Episode *int `json:"episode"`
	}
	ref := func(p *pair) *EpisodeRef {
		if p == nil || p.Season == nil || p.Episode == nil {
			return nil
		}
		return &EpisodeRef{*p.Season, *p.Episode}
	}
	var rows []struct {
		Season  *int   `json:"season"`
		Episode *int   `json:"episode"`
		Type    string `json:"type"`
		TMDB    *pair  `json:"tmdb"`
		TVDB    *pair  `json:"tvdb"`
	}
	if err := c.catalog(ctx, op, "/anime/episodes/"+strconv.FormatInt(simklID, 10), &rows); err != nil {
		return nil, err
	}
	out := make([]AnimeEpisode, 0, len(rows))
	for _, r := range rows {
		regular := r.Type == "episode" && (r.Season == nil || *r.Season == 1)
		if r.Episode != nil && (regular || r.Type == "special") {
			out = append(out, AnimeEpisode{Number: *r.Episode, Special: !regular, TMDB: ref(r.TMDB), TVDB: ref(r.TVDB)})
		}
	}
	return out, nil
}

// Lookup asks for the watch state of one title.
type Lookup struct {
	SimklID int64
	Kind    domain.Kind
}

// WatchState is what the user has already watched of a title.
type WatchState struct {
	Found    bool
	Movie    bool
	Episodes map[EpisodeRef]bool
	// Unclear is set for an anime reported in a shape nobody documented, so
	// that "not watched" cannot be concluded from it.
	Unclear bool
	listed  map[int]bool
}

// Lists reports whether an anime episode appears in the answer, watched or not.
// A title outside the library may come without any episode.
func (s WatchState) Lists(episode int) bool { return len(s.listed) == 0 || s.listed[episode] }

// Watched reports the user's state for up to LookupLimit titles, in order.
// It is a POST but changes nothing.
func (c *Client) Watched(ctx context.Context, titles []Lookup) ([]WatchState, error) {
	const op = "sync/watched"
	if len(titles) == 0 {
		return nil, nil
	}
	if len(titles) > LookupLimit {
		return nil, errors.New("simkl: consulta acima do limite por lote")
	}
	type item struct {
		IDs  ids    `json:"ids"`
		Type string `json:"type"`
	}
	req := make([]item, len(titles))
	for i, t := range titles {
		req[i] = item{IDs: ids{t.SimklID}, Type: "movie"}
		switch t.Kind {
		case domain.Episode:
			req[i].Type = "show"
		case domain.Anime:
			req[i].Type = "anime"
		}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.call(ctx, httpx.Request{
		Op: op, Method: http.MethodPost, URL: c.url("/sync/watched", url.Values{"extended": {"episodes,specials"}}),
		ContentType: "application/json", Body: body, Idempotent: true,
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Result        any     `json:"result"`
		Simkl         int64   `json:"simkl"`
		List          *string `json:"list"`
		LastWatchedAt *string `json:"last_watched_at"`
		Seasons       []struct {
			Number   *int `json:"number"`
			Episodes []struct {
				Number  *int  `json:"number"`
				Watched *bool `json:"watched"`
			} `json:"episodes"`
		} `json:"seasons"`
	}
	if err := c.http.Decode(op, resp.Body, &rows); err != nil {
		return nil, err
	}
	if len(rows) != len(titles) {
		return nil, c.http.ContractError(op, "quantidade de resultados diferente da consulta")
	}
	out := make([]WatchState, len(rows))
	for i, r := range rows {
		if r.Result == "not_found" {
			continue
		}
		inLibrary, ok := r.Result.(bool)
		if !ok || r.Simkl != titles[i].SimklID {
			if titles[i].Kind == domain.Anime {
				out[i] = WatchState{Found: true, Unclear: true}
				continue
			}
			return nil, c.http.ContractError(op, "resultado não corresponde ao título consultado")
		}
		s := WatchState{Found: true, Episodes: map[EpisodeRef]bool{}}
		s.Movie = inLibrary && (r.LastWatchedAt != nil || (r.List != nil && *r.List == "completed"))
		// Being in the library without a breakdown would look like "nothing watched".
		if titles[i].Kind == domain.Episode && inLibrary && r.Seasons == nil {
			return nil, c.http.ContractError(op, "série na biblioteca sem lista de episódios")
		}
		// The season SIMKL reports for anime is documented only elsewhere, as 1.
		// Anything else holds the anime, without stopping movies and shows.
		if titles[i].Kind == domain.Anime {
			s.Unclear = inLibrary && r.Seasons == nil
			s.listed = map[int]bool{}
			for _, season := range r.Seasons {
				if season.Number != nil && *season.Number == 0 {
					continue // specials
				}
				for _, ep := range season.Episodes {
					if season.Number == nil || *season.Number != 1 || ep.Number == nil || ep.Watched == nil {
						s.Unclear = true
						continue
					}
					s.listed[*ep.Number] = true
					if *ep.Watched {
						s.Episodes[EpisodeRef{1, *ep.Number}] = true
					}
				}
			}
			out[i] = s
			continue
		}
		for _, season := range r.Seasons {
			for _, ep := range season.Episodes {
				if season.Number == nil || ep.Number == nil || ep.Watched == nil {
					return nil, c.http.ContractError(op, "episódio sem número ou estado")
				}
				if *ep.Watched {
					s.Episodes[EpisodeRef{*season.Number, *ep.Number}] = true
				}
			}
		}
		out[i] = s
	}
	return out, nil
}

// CheckRead proves that the account's history can be queried. It asks about the
// movie SIMKL's documentation uses as its example, whatever the answer is.
func (c *Client) CheckRead(ctx context.Context) error {
	_, err := c.Watched(ctx, []Lookup{{SimklID: 53536, Kind: domain.Movie}})
	return err
}

// Watch is one finished movie or episode to record.
type Watch struct {
	SimklID   int64
	Kind      domain.Kind
	Season    int
	Episode   int
	WatchedAt time.Time
}

type ids struct {
	Simkl int64 `json:"simkl"`
}
type historyEpisode struct {
	Number    int    `json:"number"`
	WatchedAt string `json:"watched_at"`
}
type historySeason struct {
	Number   int              `json:"number"`
	Episodes []historyEpisode `json:"episodes"`
}
type historyShow struct {
	IDs     ids              `json:"ids"`
	Seasons []*historySeason `json:"seasons"`
}
type historyAnime struct {
	IDs      ids              `json:"ids"`
	Episodes []historyEpisode `json:"episodes"`
}
type historyMovie struct {
	IDs       ids    `json:"ids"`
	WatchedAt string `json:"watched_at"`
}
type historyBody struct {
	Movies []historyMovie  `json:"movies,omitempty"`
	Shows  []*historyShow  `json:"shows,omitempty"`
	Anime  []*historyAnime `json:"anime,omitempty"`
}

// buildHistory groups watches. A show without episodes would mark the whole
// series, and a missing date would become "now", so both are refused.
func buildHistory(ws []Watch) (*historyBody, error) {
	b := &historyBody{}
	shows := map[int64]*historyShow{}
	animes := map[int64]*historyAnime{}
	seasons := map[[2]int64]*historySeason{}
	for _, w := range ws {
		if w.SimklID <= 0 || w.WatchedAt.IsZero() {
			return nil, errors.New("simkl: item sem ID ou data")
		}
		at := w.WatchedAt.UTC().Format(time.RFC3339)
		if w.Kind == domain.Movie {
			b.Movies = append(b.Movies, historyMovie{IDs: ids{w.SimklID}, WatchedAt: at})
			continue
		}
		if w.Kind == domain.Anime && w.Season == 1 && w.Episode >= 1 {
			a := animes[w.SimklID]
			if a == nil {
				a = &historyAnime{IDs: ids{w.SimklID}}
				animes[w.SimklID] = a
				b.Anime = append(b.Anime, a)
			}
			a.Episodes = append(a.Episodes, historyEpisode{Number: w.Episode, WatchedAt: at})
			continue
		}
		if w.Kind != domain.Episode || w.Season < 0 || w.Episode < 1 {
			return nil, errors.New("simkl: episódio inválido")
		}
		show := shows[w.SimklID]
		if show == nil {
			show = &historyShow{IDs: ids{w.SimklID}}
			shows[w.SimklID] = show
			b.Shows = append(b.Shows, show)
		}
		k := [2]int64{w.SimklID, int64(w.Season)}
		season := seasons[k]
		if season == nil {
			season = &historySeason{Number: w.Season}
			seasons[k] = season
			show.Seasons = append(show.Seasons, season)
		}
		season.Episodes = append(season.Episodes, historyEpisode{Number: w.Episode, WatchedAt: at})
	}
	return b, nil
}

// AddHistory records watches. It is never retried here: after any error the
// caller must ask Watched what really happened. A nil error is not proof either.
func (c *Client) AddHistory(ctx context.Context, ws []Watch) error {
	const op = "sync/history"
	if len(ws) == 0 {
		return nil
	}
	b, err := buildHistory(ws)
	if err != nil {
		return err
	}
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = c.call(ctx, httpx.Request{
		Op: op, Method: http.MethodPost, URL: c.url("/sync/history", nil),
		ContentType: "application/json", Body: body,
	})
	return err
}
