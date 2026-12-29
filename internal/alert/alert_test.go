package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

func server(t *testing.T, status int) (*httptest.Server, *[]*http.Request, *[]string) {
	t.Helper()
	var reqs []*http.Request
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		reqs, bodies = append(reqs, r), append(bodies, string(raw))
		if status/100 == 3 {
			w.Header().Set("Location", "/outro")
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs, &bodies
}

func TestPlainText(t *testing.T) {
	srv, reqs, bodies := server(t, 200)
	s := New(srv.URL+"/topico-secreto", httpx.New("aviso", "t/1", 5*time.Second))
	if err := s.Send(context.Background(), "não sincronizou: Bearer abc.def "+strings.Repeat("ã", 5000)); err != nil {
		t.Fatal(err)
	}
	body := (*bodies)[0]
	if (*reqs)[0].Method != "POST" || (*reqs)[0].URL.Path != "/topico-secreto" || !strings.HasPrefix(body, "não sincronizou") ||
		strings.Contains(body, "abc.def") || len(body) > 4096 || !utf8.ValidString(body) {
		t.Fatalf("%v %.80s", (*reqs)[0].URL, body)
	}
}

func TestDiscord(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://discord.com/api/webhooks/1/x": true, "https://discordapp.com/api/webhooks/1/x": true, "https://ptb.discord.com/api/webhooks/1/x": true,
		"https://ntfy.sh/discord.com": false, "https://discord.com.example.org/api/webhooks/1/x": false, "https://notdiscord.com/api/x": false,
	} {
		if New(raw, nil).discord != want {
			t.Errorf("%s: esperado %v", raw, want)
		}
	}
	srv, _, bodies := server(t, 204)
	s := New(srv.URL, httpx.New("aviso", "t/1", 5*time.Second))
	s.discord = true
	if err := s.Send(context.Background(), "@everyone "+strings.Repeat("ã", 3000)); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Content  string `json:"content"`
		Mentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal([]byte((*bodies)[0]), &got); err != nil || utf8.RuneCountInString(got.Content) != 2000 || got.Mentions.Parse == nil || len(got.Mentions.Parse) != 0 {
		t.Fatalf("%v %.120s", err, (*bodies)[0])
	}
}

func TestFailuresHideTheAddress(t *testing.T) {
	for _, status := range []int{302, 404, 500} {
		srv, reqs, _ := server(t, status)
		err := New(srv.URL+"/topico-secreto", httpx.New("aviso", "t/1", 5*time.Second)).Send(context.Background(), "x")
		if err == nil || strings.Contains(err.Error(), "secreto") || len(*reqs) != 1 {
			t.Errorf("%d: %v, %d envios", status, err, len(*reqs))
		}
	}
	srv, _, _ := server(t, 200)
	srv.Close()
	if err := New(srv.URL+"/topico-secreto", httpx.New("aviso", "t/1", time.Second)).Send(context.Background(), "x"); err == nil || strings.Contains(err.Error(), "secreto") {
		t.Errorf("%v", err)
	}
}
