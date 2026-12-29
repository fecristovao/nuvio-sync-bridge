package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTelegramCommands(t *testing.T) {
	r := newRig(t)
	if _, err := r.run("telegram-chat"); err == nil {
		t.Fatal("aceito sem bot")
	}
	updates, sent := `[]`, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		if strings.HasSuffix(req.URL.Path, "/sendMessage") {
			sent = string(raw)
			_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":`+updates+`}`)
	}))
	defer srv.Close()
	r.env["TELEGRAM_BASE_URL"], r.env["TELEGRAM_BOT_TOKEN"] = srv.URL, "123:token-ficticio"
	if _, err := r.run("telegram-chat"); err == nil || !strings.Contains(err.Error(), "mande uma mensagem") {
		t.Fatalf("%v", err)
	}
	updates = `[{"message":{"chat":{"id":42,"first_name":"Ana"}}}]`
	if out, err := r.run("telegram-chat"); err != nil || !strings.Contains(out, "TELEGRAM_CHAT_ID=42 ") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := r.run("alert-test"); err == nil || sent != "" {
		t.Fatal("enviou sem conversa")
	}
	// The worker must run without a chat: the command above needs it running.
	stop := r.startWorker()
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(filepath.Join(r.env["DATA_DIR"], "heartbeat")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if out := stop(); !strings.Contains(out, "falta TELEGRAM_CHAT_ID") || strings.Contains(out, "token-ficticio") {
		t.Fatal(out)
	}
	r.env["TELEGRAM_CHAT_ID"] = "42"
	if out, err := r.run("alert-test"); err != nil || !strings.Contains(sent, `"chat_id":"42"`) || !strings.Contains(sent, "funcionando") {
		t.Fatalf("%v %s %s", err, out, sent)
	}
}
