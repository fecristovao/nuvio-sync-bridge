package nuvio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

var at = time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*fakes.Nuvio, *Client) {
	t.Helper()
	f := fakes.NewNuvio()
	t.Cleanup(f.Close)
	h := httpx.New("nuvio", "test/1", 5*time.Second)
	h.Sleep = func(context.Context, time.Duration) error { return nil }
	return f, New(f.URL, "pessoa@example.com", fakes.Password, "", h)
}

func TestPaginationWithTies(t *testing.T) {
	f, c := setup(t)
	for i := range 2*pageSize + 5 {
		f.Add(fakes.Movie(fmt.Sprintf("tt%07d", i), at)) // all share one timestamp
	}
	s, err := c.History(context.Background(), 1)
	if err != nil || len(s.Items) != 2*pageSize+5 || !s.Cursor.Valid {
		t.Fatalf("err=%v", err)
	}
}

func TestExactPageAndEmptyHistory(t *testing.T) {
	f, c := setup(t)
	if s, err := c.History(context.Background(), 1); err != nil || len(s.Items) != 0 {
		t.Fatalf("vazio: %v", err)
	}
	for i := range pageSize {
		f.Add(fakes.Movie(fmt.Sprintf("tt%07d", i), at))
	}
	if s, err := c.History(context.Background(), 1); err != nil || len(s.Items) != pageSize {
		t.Fatalf("página exata: %v", err)
	}
}

func TestServerCapBelowPageSizeIsDetected(t *testing.T) {
	f, c := setup(t)
	f.MaxRows = 100
	for i := range 1000 {
		f.Add(fakes.Movie(fmt.Sprintf("tt%07d", i), at))
	}
	if _, err := c.History(context.Background(), 1); !httpx.IsKind(err, httpx.Contract) {
		t.Fatalf("lacuna silenciosa: %v", err)
	}
}

func TestDuplicateRowsInvalidateSnapshot(t *testing.T) {
	f, c := setup(t)
	f.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000001", at))
	if _, err := c.History(context.Background(), 1); !errors.Is(err, ErrUnstable) {
		t.Fatalf("err = %v", err)
	}
}

func TestProfilesAreIsolated(t *testing.T) {
	f, c := setup(t)
	other := fakes.Movie("tt0000002", at)
	other.Profile = 2
	f.Add(fakes.Movie("tt0000001", at), other)
	s, err := c.History(context.Background(), 1)
	if err != nil || len(s.Items) != 1 || s.Items[0].ContentID != "tt0000001" {
		t.Fatalf("%v %+v", err, s)
	}
}

func TestIncompleteOrForeignRowsAreRefused(t *testing.T) {
	good := `"user_id":"` + fakes.Account + `","profile_id":1,"content_id":"tt0000001","content_type":"movie"`
	for name, body := range map[string]string{
		"sem watched_at": `[{` + good + `}]`,
		"data em texto":  `[{` + good + `,"watched_at":"2026-01-01"}]`,
		"outra conta":    `[{` + strings.Replace(good, fakes.Account, "intruso", 1) + `,"watched_at":1}]`,
		"outro perfil":   `[{` + strings.Replace(good, `"profile_id":1`, `"profile_id":2`, 1) + `,"watched_at":1}]`,
		"nulo":           `null`,
		"objeto":         `{"message":"oi"}`,
	} {
		f, c := setup(t)
		f.Hook = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/sync_pull_watched_items") {
				return false
			}
			_, _ = w.Write([]byte(body))
			return true
		}
		if _, err := c.History(context.Background(), 1); !httpx.IsKind(err, httpx.Contract) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestSessionRenewal(t *testing.T) {
	f, c := setup(t)
	ctx := context.Background()
	if _, err := c.Profiles(ctx); err != nil {
		t.Fatal(err)
	}
	f.Expire() // the server refuses the current token
	if _, err := c.Profiles(ctx); err != nil {
		t.Fatal(err)
	}
	if f.Count("password") != 1 || f.Count("refresh_token") != 1 {
		t.Fatalf("logins=%d renovações=%d", f.Count("password"), f.Count("refresh_token"))
	}
	c.now = func() time.Time { return time.Now().Add(3 * time.Hour) } // expired locally
	if _, err := c.Profiles(ctx); err != nil || f.Count("refresh_token") != 2 {
		t.Fatalf("err=%v renovações=%d", err, f.Count("refresh_token"))
	}
	c.session.refresh = "revogado" // definite refusal falls back to the password
	f.Expire()
	if _, err := c.Profiles(ctx); err != nil || f.Count("password") != 2 {
		t.Fatalf("err=%v logins=%d", err, f.Count("password"))
	}
}

func TestWrongPasswordIsNotRetried(t *testing.T) {
	f, c := setup(t)
	c.password = "errada"
	_, err := c.Profiles(context.Background())
	if !httpx.IsKind(err, httpx.Invalid) || f.Count("password") != 1 || strings.Contains(err.Error(), "errada") {
		t.Fatalf("err=%v tentativas=%d", err, f.Count("password"))
	}
}

func TestDiscoveryMustMatchConfiguredHost(t *testing.T) {
	f, c := setup(t)
	f.Hook = func(w http.ResponseWriter, r *http.Request) bool {
		_, _ = w.Write([]byte(`{"service":"nuvio","backend_url":"https://outro.example","publishable_key":"k"}`))
		return true
	}
	if _, err := c.Profiles(context.Background()); !httpx.IsKind(err, httpx.Contract) || f.Count("password") != 0 {
		t.Fatalf("senha enviada ou erro errado: %v", err)
	}
}

func TestVerifyProfile(t *testing.T) {
	_, c := setup(t)
	ctx := context.Background()
	if err := c.VerifyProfile(ctx, fakes.Account, 1, fakes.ProfileA); err != nil {
		t.Fatal(err)
	}
	if c.VerifyProfile(ctx, "outra", 1, fakes.ProfileA) == nil || c.VerifyProfile(ctx, fakes.Account, 1, fakes.ProfileB) == nil || c.VerifyProfile(ctx, fakes.Account, 5, fakes.ProfileA) == nil {
		t.Fatal("identidade errada aceita")
	}
}

func TestMissingCursorFallsBack(t *testing.T) {
	f, c := setup(t)
	f.Add(fakes.Movie("tt0000001", at))
	f.Hook = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "delta_cursor") {
			w.WriteHeader(404)
			return true
		}
		return false
	}
	s, err := c.History(context.Background(), 1)
	if err != nil || s.Cursor.Valid || len(s.Items) != 1 {
		t.Fatalf("%v %+v", err, s)
	}
}
