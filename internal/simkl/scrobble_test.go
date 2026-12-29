package simkl

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

func TestScrobble(t *testing.T) {
	f, app, st := setup(t, far())
	c := app.Account(7, st, "p")
	movie, ep, anime := Play{SimklID: 1, Kind: domain.Movie}, Play{2, domain.Episode, 3, 4}, Play{5, domain.Anime, 1, 6}
	for _, x := range []struct {
		action  string
		p       Play
		percent int
		want    string
	}{{"start", movie, 0, "start"}, {"pause", ep, 40, "pause"}, {"stop", ep, 79, "pause"}, {"stop", anime, 80, "scrobble"}} {
		if got, err := c.Scrobble(context.Background(), x.action, x.p, x.percent); err != nil || got != x.want {
			t.Errorf("%+v: %q %v", x, got, err)
		}
	}
	if got := f.Scrobbled(); !slices.Equal(got, []string{"start 1 0", "pause 2:3:4 40", "stop 2:3:4 79", "stop 5:1:6 80"}) || len(f.Violations) > 0 {
		t.Fatal(got, f.Violations)
	}
	before := f.Total()
	for _, bad := range []Play{{}, {SimklID: 1, Kind: domain.Anime}, {SimklID: 1, Kind: domain.Episode, Episode: 1}, {1, domain.Anime, 2, 1}} {
		if _, err := c.Scrobble(context.Background(), "start", bad, 0); err == nil {
			t.Errorf("aceito: %+v", bad)
		}
	}
	if _, err := c.Scrobble(context.Background(), "checkin", movie, 0); err == nil || f.Total() != before {
		t.Error("ação desconhecida enviada")
	}
}

func TestScrobbleRefusals(t *testing.T) {
	f, app, st := setup(t, far())
	c := app.Account(7, st, "p")
	status, body := 0, ""
	f.Hook = func(w http.ResponseWriter, r *http.Request, _ func()) bool {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
		return true
	}
	p := Play{SimklID: 1, Kind: domain.Movie}
	status, body = 409, `{"watched_at":"x","expires_at":"y"}`
	if got, err := c.Scrobble(context.Background(), "stop", p, 90); err != nil || got != "duplicate" {
		t.Error(got, err)
	}
	status, body = 400, `{"error":"RATE_LIMIT","code":400}`
	if _, err := c.Scrobble(context.Background(), "start", p, 0); !httpx.IsKind(err, httpx.RateLimited) {
		t.Error(err)
	}
	status, body = 201, `{"action":"scrobble"}` // marked too early
	if _, err := c.Scrobble(context.Background(), "stop", p, 10); !httpx.IsKind(err, httpx.Contract) {
		t.Error(err)
	}
}
