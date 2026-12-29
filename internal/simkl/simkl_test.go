package simkl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

func setup(t *testing.T, expires time.Time) (*fakes.Simkl, *App, *store.Store) {
	t.Helper()
	f := fakes.NewSimkl(7)
	t.Cleanup(f.Close)
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveToken(context.Background(), 7, domain.Token{Access: "simkl_at_0", Refresh: "simkl_rt_0", ExpiresAt: expires}); err != nil {
		t.Fatal(err)
	}
	app := NewApp(f.URL, "cliente", "1", 5*time.Second)
	app.HTTP.Sleep = func(ctx context.Context, _ time.Duration) error { return httpx.Sleep(ctx, time.Millisecond) }
	return f, app, st
}

func far() time.Time { return time.Now().Add(6 * 24 * time.Hour) }

func TestHistoryBody(t *testing.T) {
	when := time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.FixedZone("x", -3*3600))
	b, err := buildHistory([]Watch{
		{SimklID: 1, Kind: domain.Movie, WatchedAt: when},
		{SimklID: 2, Kind: domain.Episode, Season: 1, Episode: 1, WatchedAt: when},
		{SimklID: 2, Kind: domain.Episode, Season: 1, Episode: 2, WatchedAt: when},
		{SimklID: 2, Kind: domain.Episode, Season: 2, Episode: 1, WatchedAt: when},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(b)
	want := `{"movies":[{"ids":{"simkl":1},"watched_at":"2026-01-02T06:04:05Z"}],"shows":[{"ids":{"simkl":2},"seasons":[` +
		`{"number":1,"episodes":[{"number":1,"watched_at":"2026-01-02T06:04:05Z"},{"number":2,"watched_at":"2026-01-02T06:04:05Z"}]},` +
		`{"number":2,"episodes":[{"number":1,"watched_at":"2026-01-02T06:04:05Z"}]}]}]}`
	if string(got) != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	b, err = buildHistory([]Watch{
		{SimklID: 3, Kind: domain.Anime, Season: 1, Episode: 13, WatchedAt: when},
		{SimklID: 3, Kind: domain.Anime, Season: 1, Episode: 14, WatchedAt: when},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(b)
	want = `{"anime":[{"ids":{"simkl":3},"episodes":[{"number":13,"watched_at":"2026-01-02T06:04:05Z"},{"number":14,"watched_at":"2026-01-02T06:04:05Z"}]}]}`
	if string(got) != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	for _, bad := range []Watch{
		{SimklID: 1, Kind: domain.Anime, Season: 2, Episode: 1, WatchedAt: when},
		{SimklID: 1, Kind: domain.Anime, Season: 1, WatchedAt: when},
		{SimklID: 1, Kind: domain.Movie},
		{Kind: domain.Movie, WatchedAt: when},
		{SimklID: 1, Kind: domain.Episode, Season: 1, WatchedAt: when},
	} {
		if _, err := buildHistory([]Watch{bad}); err == nil {
			t.Errorf("aceito: %+v", bad)
		}
	}
}

func TestDeviceLogin(t *testing.T) {
	f, app, _ := setup(t, far())
	replies := []string{"authorization_pending", "slow_down"}
	f.Hook = func(w http.ResponseWriter, r *http.Request, _ func()) bool {
		if r.URL.Path != "/oauth2/token" || len(replies) == 0 {
			return false
		}
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"` + replies[0] + `"}`))
		replies = replies[1:]
		return true
	}
	c, ctx := app.Login(), context.Background()
	d, err := c.StartDevice(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := c.WaitDevice(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := c.WithToken(tok).AccountID(ctx); err != nil || id != 7 {
		t.Fatalf("%d %v", id, err)
	}
	f.Scope = "media:read"
	if _, err := c.WaitDevice(ctx, d); err == nil {
		t.Fatal("token somente leitura aceito")
	}
}

func TestExpiredTokenIsRefreshedOnceAcrossProcesses(t *testing.T) {
	f, app, st := setup(t, time.Now().Add(-time.Hour))
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := range 6 {
		wg.Go(func() {
			errs <- app.Account(7, st, "processo-"+string(rune('a'+i))).VerifyAccount(context.Background())
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if n := f.Count("/oauth2/token"); n != 1 {
		t.Fatalf("%d renovações", n)
	}
}

func TestRevokedTokenAndWrongAccount(t *testing.T) {
	f, app, st := setup(t, far())
	ctx := context.Background()
	f.Access = "simkl_at_x" // refused although not expired: refresh once
	c := app.Account(7, st, "p")
	if err := c.VerifyAccount(ctx); err != nil {
		t.Fatal(err)
	}
	f.Access, f.Refresh = "simkl_at_y", "revogado"
	if err := c.VerifyAccount(ctx); !httpx.IsKind(err, httpx.Invalid) {
		t.Fatalf("err = %v", err)
	}
	if err := app.Account(8, st, "p").VerifyAccount(ctx); !errors.Is(err, domain.ErrTokenMissing) {
		t.Fatalf("err = %v", err)
	}
	f.Access, f.Account = "simkl_at_1", 9
	if err := c.VerifyAccount(ctx); err == nil {
		t.Fatal("conta trocada aceita")
	}
}

func TestLimitClassification(t *testing.T) {
	for _, tt := range []struct {
		status   int
		code     string
		header   string
		kind     httpx.Kind
		min, max time.Duration
	}{
		{429, "rate_limit", "40000", httpx.RateLimited, time.Second, time.Minute},
		{400, "rate_limit", "", httpx.RateLimited, time.Second, time.Minute},
		{429, "user_limit_exceeded", "40000", httpx.Quota, 40000 * time.Second, 40000 * time.Second},
		{412, "client_id_failed", "", httpx.Quota, time.Hour, time.Hour},
		{400, "empty_field", "", httpx.Invalid, 0, 0},
	} {
		f, app, st := setup(t, far())
		f.Hook = func(w http.ResponseWriter, _ *http.Request, _ func()) bool {
			if tt.header != "" {
				w.Header().Set("Retry-After", tt.header)
			}
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(`{"error":"` + tt.code + `","code":` + "1" + `}`))
			return true
		}
		_, err := app.Account(7, st, "p").AccountID(context.Background())
		if ra := httpx.RetryAfter(err); !httpx.IsKind(err, tt.kind) || ra < tt.min || ra > tt.max {
			t.Errorf("%d %s: %v (%v)", tt.status, tt.code, err, ra)
		}
	}
}

func TestResolveAcceptsOnlyTitlePages(t *testing.T) {
	for loc, want := range map[string]domain.Title{
		"https://simkl.com/tv/17465/game-of-thrones": {SimklID: 17465, Catalog: "tv"},
		"https://simkl.com/movies/53536":             {SimklID: 53536, Catalog: "movies"},
		"https://simkl.com/anime/38636/one-piece":    {SimklID: 38636, Catalog: "anime"},
		"https://simkl.com/search/?q=tt1":            {},
		"https://simkl.com/tv/best-shows/":           {},
		"https://evil.example/tv/1/x":                {},
		"":                                           {},
	} {
		f, app, _ := setup(t, far())
		f.Hook = func(w http.ResponseWriter, _ *http.Request, _ func()) bool {
			w.Header().Set("Location", loc)
			w.WriteHeader(301)
			return true
		}
		got, err := app.Login().Resolve(context.Background(), domain.TitleRef{Provider: "imdb", ID: "tt1", Kind: domain.Episode})
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", loc, got, err)
		}
	}
}

func TestWatchedRefusesUnexpectedShapes(t *testing.T) {
	for name, body := range map[string]string{
		"nulo":          `null`,
		"tamanho":       `[]`,
		"outro título":  `[{"result":false,"simkl":99}]`,
		"sem episódios": `[{"result":true,"simkl":5,"list":"watching"}]`,
		"sem estado":    `[{"result":true,"simkl":5,"seasons":[{"number":1,"episodes":[{"number":1}]}]}]`,
		"result texto":  `[{"result":"talvez","simkl":5}]`,
	} {
		f, app, st := setup(t, far())
		f.Hook = func(w http.ResponseWriter, _ *http.Request, _ func()) bool { _, _ = w.Write([]byte(body)); return true }
		_, err := app.Account(7, st, "p").Watched(context.Background(), []Lookup{{SimklID: 5, Kind: domain.Episode}})
		if !httpx.IsKind(err, httpx.Contract) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// How /sync/watched numbers anime is not documented, so an unknown shape must
// be reported as such: neither as "not watched" nor as an error for everyone.
func TestWatchedAnimeShapes(t *testing.T) {
	for name, tt := range map[string]struct {
		body             string
		watched, unclear bool
	}{
		"documentado":        {`[{"result":true,"simkl":5,"seasons":[{"number":0,"episodes":[{"number":3,"watched":true}]},{"number":1,"episodes":[{"number":2,"watched":true}]}]}]`, true, false},
		"especial não conta": {`[{"result":true,"simkl":5,"seasons":[{"number":0,"episodes":[{"number":2,"watched":true}]},{"number":1,"episodes":[{"number":2,"watched":false}]}]}]`, false, false},
		"fora da biblioteca": {`[{"result":false,"simkl":5}]`, false, false},
		"outra temporada":    {`[{"result":true,"simkl":5,"seasons":[{"number":2,"episodes":[{"number":2,"watched":true}]}]}]`, false, true},
		"sem temporada":      {`[{"result":true,"simkl":5,"seasons":[{"episodes":[{"number":2,"watched":true}]}]}]`, false, true},
		"sem episódios":      {`[{"result":true,"simkl":5}]`, false, true},
		"outro título":       {`[{"result":true,"simkl":6}]`, false, true},
	} {
		f, app, st := setup(t, far())
		f.Hook = func(w http.ResponseWriter, _ *http.Request, _ func()) bool {
			_, _ = w.Write([]byte(tt.body))
			return true
		}
		got, err := app.Account(7, st, "p").Watched(context.Background(), []Lookup{{SimklID: 5, Kind: domain.Anime}})
		if err != nil || got[0].Unclear != tt.unclear || got[0].Episodes[EpisodeRef{1, 2}] != tt.watched {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// Close to its end a token is renewed early. If that fails for a passing reason,
// the token still in force is used, and the renewal is not tried at every call.
func TestFailedEarlyRenewalUsesTheTokenStillInForce(t *testing.T) {
	ctx := context.Background()
	fail := func(f *fakes.Simkl, status int) {
		f.Hook = func(w http.ResponseWriter, r *http.Request, _ func()) bool {
			if r.URL.Path != "/oauth2/token" {
				return false
			}
			w.WriteHeader(status)
			return true
		}
	}
	f, app, st := setup(t, time.Now().Add(2*time.Hour))
	fail(f, 503)
	c := app.Account(7, st, "p")
	for range 3 {
		if err := c.VerifyAccount(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.Count("/oauth2/token"); n != 1 {
		t.Fatalf("%d tentativas de renovação", n)
	}
	c.now = func() time.Time { return time.Now().Add(renewPause + time.Second) }
	f.ClearHook()
	if err := c.VerifyAccount(ctx); err != nil || f.Count("/oauth2/token") != 2 {
		t.Fatalf("não voltou a renovar: %v", err)
	}
	if tok, _ := st.LoadToken(ctx, 7); tok.Access != "simkl_at_1" {
		t.Fatal("token novo não foi salvo")
	}

	// Expired, or refused by the server: there is nothing to fall back to.
	f, app, st = setup(t, time.Now().Add(-time.Minute))
	fail(f, 503)
	if err := app.Account(7, st, "p").VerifyAccount(ctx); !httpx.IsKind(err, httpx.Server) {
		t.Fatalf("err = %v", err)
	}
	f, app, st = setup(t, time.Now().Add(2*time.Hour))
	f.Access = "simkl_at_x"
	fail(f, 503)
	if err := app.Account(7, st, "p").VerifyAccount(ctx); !httpx.IsKind(err, httpx.Server) {
		t.Fatalf("err = %v", err)
	}
	// A definite refusal is reported at once, while there is time to act.
	f, app, st = setup(t, time.Now().Add(2*time.Hour))
	f.Refresh = "revogado"
	if err := app.Account(7, st, "p").VerifyAccount(ctx); !httpx.IsKind(err, httpx.Invalid) {
		t.Fatalf("err = %v", err)
	}
}
