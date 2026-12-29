package simkl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

// WatchedPercent is where a stop makes SIMKL mark the item watched (its default).
const WatchedPercent = 80

// Play is what is being played, in SIMKL's own numbering.
type Play struct {
	SimklID int64
	Kind    domain.Kind
	Season  int
	Episode int
}

type playEpisode struct {
	Season int `json:"season"`
	Number int `json:"number"`
}
type playTitle struct {
	IDs ids `json:"ids"`
}
type playBody struct {
	Progress int          `json:"progress"`
	Movie    *playTitle   `json:"movie,omitempty"`
	Show     *playTitle   `json:"show,omitempty"`
	Anime    *playTitle   `json:"anime,omitempty"`
	Episode  *playEpisode `json:"episode,omitempty"`
}

// Scrobble reports one user action: start, pause or stop. It returns what SIMKL
// did: start, pause, scrobble (marked watched) or duplicate (it already was).
// Repeating a call is harmless, but at most one is accepted every 20 seconds.
func (c *Client) Scrobble(ctx context.Context, action string, p Play, percent int) (string, error) {
	op := "scrobble/" + action
	if action != "start" && action != "pause" && action != "stop" || p.SimklID <= 0 || percent < 0 || percent > 100 {
		return "", errors.New("simkl: scrobble inválido")
	}
	b, title := playBody{Progress: percent}, &playTitle{IDs: ids{p.SimklID}}
	switch {
	case p.Kind == domain.Movie:
		b.Movie = title
	case p.Kind == domain.Episode && p.Season >= 1 && p.Episode >= 1:
		b.Show, b.Episode = title, &playEpisode{p.Season, p.Episode}
	case p.Kind == domain.Anime && p.Season == 1 && p.Episode >= 1:
		b.Anime, b.Episode = title, &playEpisode{1, p.Episode}
	default: // without an episode SIMKL would take an anime for a film
		return "", errors.New("simkl: scrobble sem episódio válido")
	}
	body, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	resp, err := c.call(ctx, httpx.Request{
		Op: op, Method: http.MethodPost, URL: c.url("/"+op, nil), ContentType: "application/json", Body: body,
	})
	var he *httpx.Error
	if action == "stop" && errors.As(err, &he) && he.Status == http.StatusConflict {
		return "duplicate", nil // finished less than an hour ago
	}
	if err != nil {
		return "", err
	}
	var out struct {
		Action string `json:"action"`
	}
	if err := c.http.Decode(op, resp.Body, &out); err != nil {
		return "", err
	}
	want := action
	if action == "stop" {
		want = "pause"
		if percent >= WatchedPercent {
			want = "scrobble"
		}
	}
	if !strings.EqualFold(out.Action, want) {
		return "", c.http.ContractError(op, "resultado diferente do documentado")
	}
	return want, nil
}
