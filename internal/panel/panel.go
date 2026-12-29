// Package panel serves a read-only status page (ADR-0011). It has no action,
// holds no credential but its own password, and never touches the network
// services the worker talks to.
package panel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// View is everything the page shows.
type View struct {
	Version, Mode string
	Worker        string // empty while the loop is alive
	Size, Limit   int64  // database, in bytes
	At            time.Time
	Bindings      []Binding
}

// Binding is the saved state of one association.
type Binding struct {
	Name                      string
	HasBaseline               bool
	NuvioOK, SimklOK, Success time.Time
	TokenMissing              bool
	TokenUntil                time.Time
	Failure                   string
	FailureAt                 time.Time
	Total                     int
	Counts                    []Count
	Pending                   []Pending
}

// Count is how many items share a state.
type Count struct {
	Name string
	N    int
}

// Pending is an item not written yet. Reason is empty when it is merely
// waiting, and a zero Next means the next cycle.
type Pending struct {
	Key, Reason string
	Attempts    int
	Next        time.Time
}

const maxPending = 200

//go:embed style.css
var style string

//go:embed page.html
var pageSource string

var page = template.Must(template.New("page").Funcs(template.FuncMap{
	"style": func() template.CSS { return template.CSS(style) }, // our own file
	"time": func(t time.Time) string {
		if t.IsZero() {
			return "nunca"
		}
		return t.UTC().Format("2006-01-02 15:04:05") + " UTC"
	},
	"mib":   func(n int64) float64 { return float64(n) / (1 << 20) },
	"first": func(ps []Pending) []Pending { return ps[:min(len(ps), maxPending)] },
	"rest":  func(ps []Pending) int { return max(0, len(ps)-maxPending) },
	"past":  func(t, now time.Time) bool { return !now.Before(t) },
}).Parse(pageSource))

// Handler asks for the password on every path before anything else.
func Handler(password string, load func(context.Context) (*View, error), log *slog.Logger) http.Handler {
	want := sha256.Sum256([]byte(password))
	hash := sha256.Sum256([]byte(style))
	csp := "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(hash[:]) + "'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		_, given, _ := r.BasicAuth()
		got := sha256.Sum256([]byte(given))
		if password == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			h.Set("WWW-Authenticate", `Basic realm="nuvio-sync-bridge", charset="UTF-8"`)
			http.Error(w, "senha necessária", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "somente leitura", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		v, err := load(ctx)
		var body bytes.Buffer
		if err == nil {
			err = page.Execute(&body, v)
		}
		if err != nil {
			log.Error("painel não pôde ler o estado", "error", err)
			http.Error(w, "estado indisponível; veja o log do worker", http.StatusInternalServerError)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(body.Bytes()) // the browser may have left
	})
}

// Serve runs until ctx ends. The caller must treat an error as the loss of the
// listener only: syncing does not depend on it.
func Serve(ctx context.Context, addr string, h http.Handler, log *slog.Logger) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	return serve(ctx, ln, h, log)
}

func serve(ctx context.Context, ln net.Listener, h http.Handler, log *slog.Logger) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() }) // a page view is not worth waiting for
	defer stop()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// MinPassword is the shortest password accepted: there is no lockout, so the
// password alone must resist guessing.
const MinPassword = 16

// CheckPassword refuses passwords too weak for a page reachable from outside.
func CheckPassword(p string) error {
	if len(p) < MinPassword || strings.Count(p, p[:1]) == len(p) {
		return errors.New("a senha do painel precisa de pelo menos 16 caracteres variados")
	}
	return nil
}
