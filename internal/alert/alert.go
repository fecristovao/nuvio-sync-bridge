// Package alert sends short messages to Telegram or to a webhook (ADR-0014). The
// address is a credential: it never reaches logs or errors.
package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
)

const (
	discordLimit = 2000 // characters
	textLimit    = 4000 // bytes; above 4096 ntfy turns the text into an attachment
)

// Sender posts to one webhook.
type Sender struct {
	url     string
	discord bool
	http    *httpx.Client
}

// New recognizes Discord webhooks by their address. Anything else gets plain
// text, which is what ntfy expects.
func New(raw string, h *httpx.Client) *Sender {
	s := &Sender{url: raw, http: h}
	if u, err := url.Parse(raw); err == nil {
		host := strings.ToLower(u.Hostname())
		known := host == "discord.com" || strings.HasSuffix(host, ".discord.com") || host == "discordapp.com"
		s.discord = known && strings.HasPrefix(u.Path, "/api/")
	}
	return s
}

// Send delivers one message. It is not retried here: the caller tries again
// later, and a repeated alert is worse than a late one.
func (s *Sender) Send(ctx context.Context, text string) error {
	r := httpx.Request{Op: "envio", Method: http.MethodPost, URL: s.url}
	text = logging.Scrub(text)
	if s.discord {
		if runes := []rune(text); len(runes) > discordLimit {
			text = string(runes[:discordLimit])
		}
		body, err := json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
		if err != nil {
			return err
		}
		r.ContentType, r.Body = "application/json", body
	} else {
		if len(text) > textLimit {
			text = strings.ToValidUTF8(text[:textLimit], "")
		}
		r.ContentType, r.Body = "text/plain; charset=utf-8", []byte(text)
		r.Header = http.Header{"X-Title": {"Nuvio Sync Bridge"}}
	}
	resp, err := s.http.Do(ctx, r)
	if err != nil {
		return err
	}
	if resp.Status >= 300 { // redirects are not followed, so nothing was delivered
		return s.http.ContractError(r.Op, "o endereço respondeu com um redirecionamento")
	}
	return nil
}
