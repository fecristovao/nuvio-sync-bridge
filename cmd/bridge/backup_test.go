package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

func TestBackupWhileWorkerRuns(t *testing.T) {
	r := newRig(t)
	r.env["SYNC_MODE"] = "future-only"
	if out, err := r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	stale := filepath.Join(r.env["DATA_DIR"], "backup-velho.tmp")
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatal(err)
	}
	stop := r.startWorker()
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "bridge.db"))
	if err != nil {
		t.Fatal(err)
	}
	// Not through run: the copy holds tokens on purpose.
	err = dispatch(context.Background(), []string{"backup"}, func(k string) string { return r.env[k] }, f, io.Discard)
	f.Close()
	stop()
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(r.env["DATA_DIR"], "backup-*")); len(left) != 0 {
		t.Fatalf("sobrou %v", left)
	}
	before, err := r.run("status")
	if err != nil {
		t.Fatal(err)
	}
	r.env["DATA_DIR"] = dir // restored: same baseline and grant
	after, err := r.run("status")
	if err != nil || !strings.Contains(after, "baseline: criada") || !strings.Contains(after, "válida até") || !strings.Contains(before, "  baseline: 1") || !strings.Contains(after, "  baseline: 1") {
		t.Fatalf("%v\n%s", err, after)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBackupNeedsADatabase(t *testing.T) {
	r := newRig(t)
	r.env["DATA_DIR"] = t.TempDir()
	if _, err := r.run("backup"); err == nil {
		t.Fatal("aceito sem banco")
	}
	if left, _ := os.ReadDir(r.env["DATA_DIR"]); len(left) != 0 {
		t.Fatal("criou arquivos")
	}
}

func TestWebhookAlert(t *testing.T) {
	r := newRig(t)
	if _, err := r.run("alert-test"); err == nil {
		t.Fatal("aceito sem ALERT_URL")
	}
	got := ""
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		got = string(raw)
	}))
	defer srv.Close()
	r.env["ALERT_URL"] = srv.URL + "/t"
	if out, err := r.run("alert-test"); err != nil || !strings.Contains(got, "funcionando") {
		t.Fatalf("%v %s %q", err, out, got)
	}
}
