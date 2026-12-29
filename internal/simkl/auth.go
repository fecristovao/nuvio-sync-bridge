package simkl

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

const (
	scope         = "media:read media:write"
	refreshMargin = 24 * time.Hour
	refreshLock   = 2 * time.Minute
	renewPause    = 10 * time.Minute // after a failed early renewal
)

// DeviceCode is a pending RFC 8628 authorization. Code is a credential.
type DeviceCode struct {
	Code        string `json:"device_code"`
	UserCode    string `json:"user_code"`
	URI         string `json:"verification_uri"`
	URIComplete string `json:"verification_uri_complete"`
	ExpiresIn   int    `json:"expires_in"`
	Interval    int    `json:"interval"`
}

func (c *Client) oauth(ctx context.Context, op, path string, form url.Values, into any) error {
	form.Set("client_id", c.clientID)
	resp, err := c.http.Do(ctx, httpx.Request{
		Op: op, Method: http.MethodPost, URL: c.base + path,
		ContentType: "application/x-www-form-urlencoded", Body: []byte(form.Encode()),
	})
	if err != nil {
		return err
	}
	return c.http.Decode(op, resp.Body, into)
}

// StartDevice begins the device flow.
func (c *Client) StartDevice(ctx context.Context) (*DeviceCode, error) {
	var d DeviceCode
	if err := c.oauth(ctx, "oauth2/device", "/oauth2/device", url.Values{"scope": {scope}}, &d); err != nil {
		return nil, err
	}
	if d.Code == "" || d.UserCode == "" || d.URI == "" || d.ExpiresIn <= 0 || d.Interval <= 0 {
		return nil, c.http.ContractError("oauth2/device", "campos obrigatórios ausentes")
	}
	return &d, nil
}

// WaitDevice polls until the user approves or the code expires. SIMKL sends no
// signal when the user declines, so the deadline is the only way out.
func (c *Client) WaitDevice(ctx context.Context, d *DeviceCode) (domain.Token, error) {
	interval := time.Duration(d.Interval) * time.Second
	deadline := c.now().Add(time.Duration(d.ExpiresIn) * time.Second)
	for c.now().Add(interval).Before(deadline) {
		if err := c.http.Sleep(ctx, interval); err != nil {
			return domain.Token{}, err
		}
		t, err := c.token(ctx, url.Values{
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
			"device_code": {d.Code},
		})
		var he *httpx.Error
		switch {
		case err == nil:
			return t, nil
		case errors.As(err, &he) && he.Code == "authorization_pending":
		case errors.As(err, &he) && he.Code == "slow_down":
			interval += 5 * time.Second
		case httpx.IsKind(err, httpx.Network) || httpx.IsKind(err, httpx.Server):
		default:
			return domain.Token{}, err
		}
	}
	return domain.Token{}, errors.New("simkl: o código expirou sem aprovação")
}

func (c *Client) token(ctx context.Context, form url.Values) (domain.Token, error) {
	const op = "oauth2/token"
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		ExpiresIn int64  `json:"expires_in"`
		Scope     string `json:"scope"`
	}
	if err := c.oauth(ctx, op, "/oauth2/token", form, &out); err != nil {
		return domain.Token{}, err
	}
	if out.Access == "" || out.Refresh == "" || out.ExpiresIn <= 0 {
		return domain.Token{}, c.http.ContractError(op, "token incompleto")
	}
	// A misread scope is silently downgraded to read-only by the server.
	if !strings.Contains(" "+out.Scope+" ", " media:write ") {
		return domain.Token{}, errors.New("simkl: o token veio sem media:write")
	}
	return domain.Token{
		Access: out.Access, Refresh: out.Refresh, Scope: out.Scope,
		ExpiresAt: c.now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}, nil
}

// TokenStore persists grants. Refreshing revokes the previous access token, so
// processes that share a grant must share this store too.
type TokenStore interface {
	LoadToken(ctx context.Context, account int64) (domain.Token, error)
	SaveToken(ctx context.Context, account int64, t domain.Token) error
	AcquireLease(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	ReleaseLease(ctx context.Context, name, owner string) error
}

// accessToken returns a usable token. rejected is one the server just refused.
func (c *Client) accessToken(ctx context.Context, rejected string) (string, error) {
	margin := refreshMargin
	if c.now().Before(c.renewAfter) {
		margin = 0
	}
	usable := func(t domain.Token) bool {
		return t.Access != rejected && c.now().Before(t.ExpiresAt.Add(-margin))
	}
	if c.fixed != "" {
		if rejected != "" {
			return "", errors.New("simkl: token recém-emitido foi recusado")
		}
		return c.fixed, nil
	}
	t, err := c.tokens.LoadToken(ctx, c.account)
	if err != nil {
		return "", err
	}
	if usable(t) {
		return t.Access, nil
	}
	lease := "simkl-token:" + c.owner.account
	for range 30 {
		ok, err := c.tokens.AcquireLease(ctx, lease, c.owner.process, refreshLock)
		if err != nil {
			return "", err
		}
		if ok {
			return c.refresh(ctx, lease, rejected, usable)
		}
		if err := c.http.Sleep(ctx, time.Second); err != nil {
			return "", err
		}
		// Another process is refreshing: use what it saves.
		if t, err = c.tokens.LoadToken(ctx, c.account); err != nil {
			return "", err
		}
		if usable(t) {
			return t.Access, nil
		}
	}
	return "", errors.New("simkl: outro processo não concluiu a renovação do token")
}

func (c *Client) refresh(ctx context.Context, lease, rejected string, usable func(domain.Token) bool) (string, error) {
	// Finish even if we are shutting down: the old token dies as soon as the
	// server answers, so the new one must reach the store.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	defer func() { _ = c.tokens.ReleaseLease(ctx, lease, c.owner.process) }() // expires by itself otherwise
	t, err := c.tokens.LoadToken(ctx, c.account)
	if err != nil {
		return "", err
	}
	if usable(t) {
		return t.Access, nil
	}
	fresh, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	if err != nil {
		passing := httpx.IsKind(err, httpx.Network) || httpx.IsKind(err, httpx.Server) || httpx.IsKind(err, httpx.RateLimited) || httpx.IsKind(err, httpx.Quota)
		if passing && t.Access != rejected && c.now().Before(t.ExpiresAt) {
			// If the server did renew it, this one is refused with a 401, and
			// call comes back here for another.
			c.renewAfter = c.now().Add(renewPause)
			c.log.Warn("renovação da autorização SIMKL adiada", "error", err)
			return t.Access, nil
		}
		return "", err
	}
	if err := c.tokens.SaveToken(ctx, c.account, fresh); err != nil {
		return "", err
	}
	c.log.Info("autorização SIMKL renovada", "valid_until", fresh.ExpiresAt.UTC().Format(time.RFC3339))
	return fresh.Access, nil
}
