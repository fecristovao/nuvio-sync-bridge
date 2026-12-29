package panel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const pass = "senha-de-teste-longa"

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func get(t *testing.T, h http.Handler, method, path, password string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	if password != "" {
		r.SetBasicAuth("qualquer", password)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func handler(v *View, err error, loads *int) http.Handler {
	return Handler(pass, func(context.Context) (*View, error) { *loads++; return v, err }, slog.New(slog.DiscardHandler))
}

func TestPasswordComesFirst(t *testing.T) {
	loads := 0
	h := handler(&View{}, nil, &loads)
	for _, path := range []string{"/", "/outro"} {
		for _, p := range []string{"", "errada", pass + "x", pass[:len(pass)-1]} {
			for _, m := range []string{"GET", "POST"} {
				if w := get(t, h, m, path, p); w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
					t.Errorf("%s %s %q: %d", m, path, p, w.Code)
				}
			}
		}
	}
	if loads != 0 {
		t.Fatal("estado lido sem senha")
	}
	// An unset password closes the page instead of opening it.
	open := Handler("", func(context.Context) (*View, error) { return &View{}, nil }, slog.New(slog.DiscardHandler))
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth("x", "")
	w := httptest.NewRecorder()
	open.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("sem senha configurada: %d", w.Code)
	}
}

func TestOnlyReads(t *testing.T) {
	loads := 0
	h := handler(&View{At: now}, nil, &loads)
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		if w := get(t, h, m, "/", pass); w.Code != 405 {
			t.Errorf("%s: %d", m, w.Code)
		}
	}
	if w := get(t, h, "GET", "/bridge.db", pass); w.Code != 404 {
		t.Errorf("caminho desconhecido: %d", w.Code)
	}
	if loads != 0 {
		t.Error("estado lido à toa")
	}
	w := get(t, h, "GET", "/", pass)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

func TestPage(t *testing.T) {
	b := Binding{Name: "a", Failure: `<script>alert(1)</script>`, FailureAt: now, TokenUntil: now.Add(-time.Hour), Total: 5000, Counts: []Count{{"synced", 7}}}
	for i := range maxPending + 3 {
		b.Pending = append(b.Pending, Pending{Key: fmt.Sprintf("tt%07d|1|1", i)})
	}
	loads := 0
	body := get(t, handler(&View{Version: "v", Mode: "preview", Worker: "parado", At: now, Bindings: []Binding{b, {Name: "b", TokenMissing: true, HasBaseline: true}}}, nil, &loads), "GET", "/", pass).Body.String()
	for _, want := range []string{"&lt;script&gt;", "vencida em 2026-12-01 09:00:00 UTC", "Baseline ausente", "Conta SIMKL não autorizada", "Worker: parado", "nada é gravado", "E mais 3.", "tt0000199|1|1", "aguardando envio", "nunca"} {
		if !strings.Contains(body, want) {
			t.Errorf("falta %q", want)
		}
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "tt0000200") || strings.Contains(body, "ZgotmplZ") {
		t.Error("conteúdo indevido na página")
	}
}

func TestFailureHidesDetails(t *testing.T) {
	loads := 0
	w := get(t, handler(nil, errors.New("caminho /data/bridge.db"), &loads), "GET", "/", pass)
	if w.Code != 500 || strings.Contains(w.Body.String(), "/data") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestServeStopsWithTheWorker(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := Serve(context.Background(), ln.Addr().String(), http.NotFoundHandler(), log); err == nil {
		t.Fatal("porta ocupada aceita")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	loads := 0
	go func() { done <- serve(ctx, ln, handler(&View{At: now}, nil, &loads), log) }()
	req, _ := http.NewRequest("GET", "http://"+ln.Addr().String(), nil)
	req.SetBasicAuth("x", pass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %d", err, resp.StatusCode)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("não parou")
	}
}

func TestCheckPassword(t *testing.T) {
	for p, ok := range map[string]bool{"": false, "curta": false, strings.Repeat("a", 30): false, pass: true} {
		if (CheckPassword(p) == nil) != ok {
			t.Errorf("%q", p)
		}
	}
}
