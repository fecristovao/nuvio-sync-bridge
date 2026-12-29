package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
)

// startWorker runs the worker and returns a function that stops it and gives
// back its log.
func (r *rig) startWorker() func() string {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer // read only after the worker has stopped
	done := make(chan error, 1)
	go func() {
		done <- dispatch(ctx, []string{"run"}, func(k string) string { return r.env[k] }, &out, &out)
	}()
	return func() string {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				r.t.Errorf("worker: %v", err)
			}
		case <-time.After(10 * time.Second):
			r.t.Fatal("worker não parou")
		}
		return out.String()
	}
}

func TestWorkerServesPanel(t *testing.T) {
	const password = "senha-do-painel-ficticia"
	r := newRig(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	r.env["PANEL_ADDR"], r.env["PANEL_PASSWORD"] = addr, password
	stop := r.startWorker()
	var body string
	for range 100 {
		req, _ := http.NewRequest("GET", "http://"+addr, nil)
		req.SetBasicAuth("x", password)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if body = string(raw); resp.StatusCode == 200 && strings.Contains(body, "Worker ativo") {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	log := stop()
	if !strings.Contains(body, "Worker ativo") || !strings.Contains(body, "<h2>a</h2>") {
		t.Fatalf("página: %s\nlog: %s", body, log)
	}
	for _, secret := range []string{password, fakes.Password, "pessoa@example.com", "simkl_at_", "simkl_rt_", "cliente", fakes.Account, fakes.ProfileA} {
		if strings.Contains(body, secret) || (secret == password && strings.Contains(log, secret)) {
			t.Errorf("exposto: %q", secret)
		}
	}
}

func TestPanelFailureDoesNotStopTheWorker(t *testing.T) {
	r := newRig(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	r.env["PANEL_ADDR"], r.env["PANEL_PASSWORD"] = ln.Addr().String(), "senha-do-painel-ficticia"
	stop := r.startWorker()
	for range 100 {
		if r.n.Count("sync_pull_watched_items") > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	log := stop()
	if r.n.Count("sync_pull_watched_items") == 0 || !strings.Contains(log, "painel indisponível") {
		t.Fatalf("log: %s", log)
	}
}
