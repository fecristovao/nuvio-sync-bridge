// Package nuvio reads profiles and watched history from Nuvio Sync.
// Contracts and evidence: docs/api-contracts.md. This package never writes.
package nuvio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

const (
	// pageSize matches the official client and stays below the backend's
	// default cap of 1000 rows per response.
	pageSize      = 900
	maxPages      = 1000
	snapshotTries = 3
	expiryMargin  = 90 * time.Second
)

// ErrUnstable means the history kept changing while it was being read.
var ErrUnstable = errors.New("nuvio: histórico mudou durante a leitura; snapshot descartado")

// Client holds one authenticated Nuvio session, in memory only.
type Client struct {
	base, email, password string
	http                  *httpx.Client
	now                   func() time.Time
	// Log reports new sessions, never their contents.
	Log *slog.Logger

	mu      sync.Mutex
	key     string
	session *session
}

type session struct {
	access, refresh, userID string
	expiresAt               time.Time
}

// Profile is a Nuvio profile. ID survives edits but not delete-and-recreate.
type Profile struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Index  int    `json:"profile_index"`
	Name   string `json:"name"`
	// UsesPrimaryAddons means it shares the addons of profile 1. Nil: not told.
	UsesPrimaryAddons *bool `json:"uses_primary_addons"`
}

// Cursor is the server's event counter for a profile's history.
// Valid is false when the backend does not offer it.
type Cursor struct {
	Value int64
	Valid bool
}

// Snapshot is a complete, consistent copy of a profile's history.
type Snapshot struct {
	Items  []domain.WatchedItem
	Cursor Cursor
}

// New creates a client. key may be empty: it is then taken from the backend's
// public discovery document.
func New(base, email, password, key string, h *httpx.Client) *Client {
	return &Client{base: base, email: email, password: password, key: key, http: h, now: time.Now, Log: slog.New(slog.DiscardHandler)}
}

func (c *Client) publishableKey(ctx context.Context) (string, error) {
	if c.key != "" {
		return c.key, nil
	}
	const op = "discovery"
	resp, err := c.http.Do(ctx, httpx.Request{Op: op, Method: http.MethodGet, URL: c.base + "/.well-known/nuvio", Idempotent: true})
	if err != nil {
		return "", err
	}
	var doc struct {
		Service      string `json:"service"`
		BackendURL   string `json:"backend_url"`
		Key          string `json:"publishable_key"`
		Capabilities struct {
			Password *bool `json:"email_password_auth"`
		} `json:"capabilities"`
	}
	if err := c.http.Decode(op, resp.Body, &doc); err != nil {
		return "", err
	}
	// The password must only ever go to the configured host.
	if doc.Service != "nuvio" || strings.TrimRight(doc.BackendURL, "/") != c.base || doc.Key == "" {
		return "", c.http.ContractError(op, "documento de descoberta não corresponde ao backend configurado")
	}
	if doc.Capabilities.Password != nil && !*doc.Capabilities.Password {
		return "", c.http.ContractError(op, "backend não aceita login por e-mail e senha")
	}
	c.key = doc.Key
	return c.key, nil
}

func (c *Client) grant(ctx context.Context, grantType string, payload any) error {
	key, err := c.publishableKey(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	op := "auth/" + grantType
	resp, err := c.http.Do(ctx, httpx.Request{
		Op: op, Method: http.MethodPost,
		URL:         c.base + "/auth/v1/token?grant_type=" + url.QueryEscape(grantType),
		Header:      http.Header{"Apikey": {key}},
		ContentType: "application/json",
		Body:        body,
	})
	if err != nil {
		return err
	}
	var out struct {
		Access    string `json:"access_token"`
		Refresh   string `json:"refresh_token"`
		ExpiresIn int64  `json:"expires_in"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := c.http.Decode(op, resp.Body, &out); err != nil {
		return err
	}
	if out.Access == "" || out.ExpiresIn <= 0 || out.User.ID == "" {
		return c.http.ContractError(op, "sessão sem access_token, expires_in ou user.id")
	}
	if c.session != nil && c.session.userID != out.User.ID {
		return c.http.ContractError(op, "a conta mudou ao renovar a sessão")
	}
	c.session = &session{
		access: out.Access, refresh: out.Refresh, userID: out.User.ID,
		expiresAt: c.now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}
	msg := "sessão Nuvio iniciada"
	if grantType == "refresh_token" {
		msg = "sessão Nuvio renovada"
	}
	c.Log.Info(msg, "valid_for", (time.Duration(out.ExpiresIn) * time.Second).String())
	return nil
}

// authenticate returns a usable session. rejected is an access token the
// server just refused, or empty.
func (c *Client) authenticate(ctx context.Context, rejected string) (session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.session; s != nil && s.access != rejected && c.now().Before(s.expiresAt.Add(-expiryMargin)) {
		return *s, nil
	}
	if c.session != nil && c.session.refresh != "" {
		err := c.grant(ctx, "refresh_token", map[string]string{"refresh_token": c.session.refresh})
		if err == nil {
			return *c.session, nil
		}
		// Only a definite refusal justifies sending the password again.
		if !httpx.IsKind(err, httpx.Auth) && !httpx.IsKind(err, httpx.Invalid) && !httpx.IsKind(err, httpx.Forbidden) {
			return session{}, err
		}
		c.Log.Warn("renovação da sessão Nuvio recusada; novo login", "error", err)
	}
	if err := c.grant(ctx, "password", map[string]string{"email": c.email, "password": c.password}); err != nil {
		return session{}, err
	}
	return *c.session, nil
}

func (c *Client) rpc(ctx context.Context, name string, params, into any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	rejected := ""
	for {
		s, err := c.authenticate(ctx, rejected)
		if err != nil {
			return err
		}
		// Every RPC used here only reads, or writes the same rows again, so
		// repeating it is safe.
		resp, err := c.http.Do(ctx, httpx.Request{
			Op: name, Method: http.MethodPost, URL: c.base + "/rest/v1/rpc/" + name,
			Header:      http.Header{"Apikey": {c.key}, "Authorization": {"Bearer " + s.access}},
			ContentType: "application/json", Body: body, Idempotent: true,
		})
		if httpx.IsKind(err, httpx.Auth) && rejected == "" {
			rejected = s.access
			continue
		}
		if err != nil {
			return err
		}
		if resp.Status == http.StatusNoContent {
			return nil
		}
		return c.http.Decode(name, resp.Body, into)
	}
}

// AccountID returns the stable identity of the signed-in account.
func (c *Client) AccountID(ctx context.Context) (string, error) {
	s, err := c.authenticate(ctx, "")
	return s.userID, err
}

// Profiles lists the account's profiles.
func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	const op = "sync_pull_profiles"
	account, err := c.AccountID(ctx)
	if err != nil {
		return nil, err
	}
	var ps []Profile
	if err := c.rpc(ctx, op, struct{}{}, &ps); err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.ID == "" || p.Index < 1 || p.UserID != account {
			return nil, c.http.ContractError(op, "perfil sem identidade ou de outra conta")
		}
	}
	return ps, nil
}

// VerifyProfile fails unless the account matches and exactly one profile has
// this index and this UUID. The UUID is the identity; the index only says which
// partition the history RPCs read, and may be reused by another profile.
func (c *Client) VerifyProfile(ctx context.Context, account string, index int, id string) error {
	got, err := c.AccountID(ctx)
	if err != nil {
		return err
	}
	if got != account {
		return errors.New("nuvio: a conta autenticada não é a da associação")
	}
	ps, err := c.Profiles(ctx)
	if err != nil {
		return err
	}
	var sameIndex, sameID []Profile
	for _, p := range ps {
		if p.Index == index {
			sameIndex = append(sameIndex, p)
		}
		if p.ID == id {
			sameID = append(sameID, p)
		}
	}
	switch {
	case len(sameIndex) > 1 || len(sameID) > 1:
		return fmt.Errorf("nuvio: identidade ambígua para o perfil %d; sincronização interrompida", index)
	case len(sameID) == 0 && len(sameIndex) == 1:
		return fmt.Errorf("nuvio: o perfil %d foi recriado ou trocado; revise a associação", index)
	case len(sameID) == 0:
		return fmt.Errorf("nuvio: perfil %d não existe", index)
	case sameID[0].Index != index:
		return fmt.Errorf("nuvio: o perfil da associação mudou do índice %d para %d; revise a associação", index, sameID[0].Index)
	}
	return nil
}

// HistoryCursor returns the event counter, which moves whenever history changes.
func (c *Client) HistoryCursor(ctx context.Context, profile int) (Cursor, error) {
	const op = "sync_get_watched_items_delta_cursor"
	var v *int64
	err := c.rpc(ctx, op, map[string]int{"p_profile_id": profile}, &v)
	var he *httpx.Error
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return Cursor{}, nil // older backend: the caller reads the full history
	}
	if err != nil {
		return Cursor{}, err
	}
	if v == nil {
		return Cursor{}, c.http.ContractError(op, "cursor nulo")
	}
	return Cursor{Value: *v, Valid: true}, nil
}

// History reads the whole watched history of a profile.
//
// The server orders by a non-unique column, so pages can overlap or skip rows
// if anything changes meanwhile. A repeated row or a moved cursor invalidates
// the attempt.
func (c *Client) History(ctx context.Context, profile int) (*Snapshot, error) {
	for range snapshotTries {
		before, err := c.HistoryCursor(ctx, profile)
		if err != nil {
			return nil, err
		}
		items, repeated, err := c.readPages(ctx, profile)
		if err != nil {
			return nil, err
		}
		after, err := c.HistoryCursor(ctx, profile)
		if err != nil {
			return nil, err
		}
		if !repeated && before == after {
			return &Snapshot{Items: items, Cursor: after}, nil
		}
	}
	return nil, ErrUnstable
}

type watchedRow struct {
	UserID      string  `json:"user_id"`
	ProfileID   *int    `json:"profile_id"`
	ContentID   string  `json:"content_id"`
	ContentType *string `json:"content_type"`
	Season      *int    `json:"season"`
	Episode     *int    `json:"episode"`
	WatchedAt   *int64  `json:"watched_at"`
}

func (c *Client) readPages(ctx context.Context, profile int) (items []domain.WatchedItem, repeated bool, err error) {
	const op = "sync_pull_watched_items"
	account, err := c.AccountID(ctx)
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	short := false
	for page := 1; page <= maxPages; page++ {
		var rows []watchedRow
		params := map[string]int{"p_profile_id": profile, "p_page": page, "p_page_size": pageSize}
		if err := c.rpc(ctx, op, params, &rows); err != nil {
			return nil, false, err
		}
		if rows == nil {
			return nil, false, c.http.ContractError(op, "resposta nula")
		}
		if len(rows) == 0 {
			return items, repeated, nil
		}
		// A short page must be the last one. Otherwise the server caps pages
		// below pageSize and the offsets silently skip rows.
		if short || len(rows) > pageSize {
			return nil, false, c.http.ContractError(op, "tamanho de página não respeitado pelo servidor")
		}
		short = len(rows) < pageSize
		for _, r := range rows {
			if r.ContentID == "" || r.ContentType == nil || r.WatchedAt == nil || r.ProfileID == nil {
				return nil, false, c.http.ContractError(op, "linha sem campo obrigatório")
			}
			if r.UserID != account || *r.ProfileID != profile {
				return nil, false, c.http.ContractError(op, "linha de outra conta ou perfil")
			}
			w := domain.WatchedItem{
				ContentID: r.ContentID, ContentType: *r.ContentType,
				Season: r.Season, Episode: r.Episode, WatchedAtMS: *r.WatchedAt,
			}
			if seen[w.Key()] {
				repeated = true
				continue
			}
			seen[w.Key()] = true
			items = append(items, w)
		}
	}
	return nil, false, c.http.ContractError(op, "páginas demais")
}
