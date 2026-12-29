package httpx

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func client(sleeps *[]time.Duration) *Client {
	c := New("svc", "t/1", 300*time.Millisecond)
	c.Sleep = func(_ context.Context, d time.Duration) error { *sleeps = append(*sleeps, d); return nil }
	return c
}

func TestClassificationAndRetry(t *testing.T) {
	for _, tt := range []struct {
		status     int
		retryAfter string
		idempotent bool
		kind       Kind
		calls      int
	}{
		{500, "", true, Server, 4},
		{503, "", false, Server, 1},
		{429, "2", true, RateLimited, 4},
		{429, "3600", true, RateLimited, 1}, // too long to wait inside a cycle
		{401, "", true, Auth, 1},
		{403, "", true, Forbidden, 1},
		{400, "", true, Invalid, 1},
	} {
		calls := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			if tt.retryAfter != "" {
				w.Header().Set("Retry-After", tt.retryAfter)
			}
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(`{"error":"codigo_x","message":"dado pessoal"}`))
		}))
		var sleeps []time.Duration
		_, err := client(&sleeps).Do(context.Background(), Request{Op: "op", Method: "GET", URL: s.URL + "/?chave=segredo", Idempotent: tt.idempotent})
		s.Close()
		if !IsKind(err, tt.kind) || calls != tt.calls {
			t.Errorf("%d: err=%v chamadas=%d", tt.status, err, calls)
		}
		if strings.Contains(err.Error(), "segredo") || strings.Contains(err.Error(), "pessoal") {
			t.Errorf("erro vaza dados: %v", err)
		}
		if tt.retryAfter == "2" && sleeps[0] < 2*time.Second {
			t.Errorf("Retry-After ignorado: %v", sleeps)
		}
	}
}

func TestTimeoutIsNetworkErrorWithoutURL(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server notices a disconnect only after the body is read
		<-r.Context().Done()
	}))
	defer s.Close()
	var sleeps []time.Duration
	_, err := client(&sleeps).Do(context.Background(), Request{Op: "op", Method: "POST", URL: s.URL + "/?chave=segredo", Body: []byte("{}")})
	if !IsKind(err, Network) || strings.Contains(err.Error(), "segredo") {
		t.Fatalf("err = %v", err)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	hits := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Location", "/outro")
		w.WriteHeader(301)
	}))
	defer s.Close()
	var sleeps []time.Duration
	r, err := client(&sleeps).Do(context.Background(), Request{Op: "op", Method: "GET", URL: s.URL})
	if err != nil || r.Status != 301 || hits != 1 {
		t.Fatalf("%v %v %d", r, err, hits)
	}
}

func TestBackoffIsBounded(t *testing.T) {
	for n := 1; n < 100; n++ {
		if d := Backoff(n, time.Second, 30*time.Second); d < 500*time.Millisecond || d > 30*time.Second {
			t.Fatalf("n=%d: %v", n, d)
		}
	}
}
