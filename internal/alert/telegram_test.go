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

const botToken = "123456:token-ficticio-do-bot"

func telegram(t *testing.T, status int, answer string) (*Telegram, *string, *map[string]any) {
	t.Helper()
	path, body := "", map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		path = r.Method + " " + r.URL.Path
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return NewTelegram(srv.URL, botToken, "42", httpx.New("telegram", "t/1", 5*time.Second)), &path, &body
}

func TestTelegramSend(t *testing.T) {
	tg, path, body := telegram(t, 200, `{"ok":true,"result":{"message_id":1}}`)
	if err := tg.Send(context.Background(), "parou: Bearer abc.def "+strings.Repeat("ã", 5000)); err != nil {
		t.Fatal(err)
	}
	text, _ := (*body)["text"].(string)
	if *path != "POST /bot"+botToken+"/sendMessage" || (*body)["chat_id"] != "42" || !strings.HasPrefix(text, "parou") ||
		strings.Contains(text, "abc.def") || utf8.RuneCountInString(text) != 4096 {
		t.Fatalf("%s %v %.60s", *path, (*body)["chat_id"], text)
	}
}

func TestTelegramFailuresHideTheToken(t *testing.T) {
	for status, answer := range map[int]string{200: `{"ok":false}`, 302: ``, 400: `{"ok":false,"description":"chat not found"}`, 401: `{"ok":false}`, 502: `<html>`} {
		tg, _, _ := telegram(t, status, answer)
		if err := tg.Send(context.Background(), "x"); err == nil || strings.Contains(err.Error(), "ficticio") {
			t.Errorf("%d: %v", status, err)
		}
	}
	tg := NewTelegram("http://127.0.0.1:1", botToken, "42", httpx.New("telegram", "t/1", time.Second))
	if err := tg.Send(context.Background(), "x"); err == nil || strings.Contains(err.Error(), "ficticio") {
		t.Errorf("%v", err)
	}
}

func TestTelegramChats(t *testing.T) {
	tg, path, _ := telegram(t, 200, `{"ok":true,"result":[{"update_id":1,"message":{"chat":{"id":42,"first_name":"Ana"}}},{"update_id":2},
		{"update_id":3,"message":{"chat":{"id":42,"first_name":"Ana"}}},{"update_id":4,"message":{"chat":{"id":-1001,"title":"Casa"}}}]}`)
	chats, err := tg.Chats(context.Background())
	if err != nil || !strings.HasSuffix(*path, "/getUpdates") || len(chats) != 2 || chats[0].ID != 42 || chats[0].Name() != "Ana" || chats[1].ID != -1001 || chats[1].Name() != "Casa" {
		t.Fatalf("%v %v", err, chats)
	}
}
