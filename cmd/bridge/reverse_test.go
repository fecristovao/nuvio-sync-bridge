package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
)

// The worker sets the starting point and never writes in preview; the command
// writes one named item, once.
func TestReverseCommand(t *testing.T) {
	r := newRig(t)
	r.env["SYNC_MODE"], r.env["REVERSE_MODE"] = "future-only", "preview"
	r.s.Catalog["imdb:tt0000010"] = fakes.Series(110, "1000", 5)
	r.n.Add(fakes.Ep("tt0000010", 1, 1, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)))
	must := func(args ...string) string {
		t.Helper()
		out, err := r.run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	must("sync", "--create-baseline")
	if _, err := r.run("reverse"); err == nil {
		t.Fatal("aceitou sem ponto de partida")
	}
	work := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var out strings.Builder
		if err := dispatch(ctx, []string{"run"}, func(k string) string { return r.env[k] }, &out, &out); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
	}
	work()
	r.s.Mark("110:1:2", time.Now())
	work()
	if len(r.n.Rows()) != 2 {
		t.Fatal("preview gravou")
	}
	const key = "tt0000010|1|2"
	if out := must("reverse"); !strings.Contains(out, "nada foi gravado") || !strings.Contains(out, key) {
		t.Fatal(out)
	}
	if _, err := r.run("reverse", "--apply"); err == nil {
		t.Fatal("aceitou --apply sem --only")
	}
	if out := must("reverse", "--apply", "--only", key); !strings.Contains(out, "confirmados: 1") {
		t.Fatal(out)
	}
	if _, err := r.run("reverse", "--apply", "--only", key); err == nil || len(r.n.Rows()) != 3 || r.n.Replaced != 0 {
		t.Fatal("gravou de novo")
	}
	r.env["REVERSE_MODE"] = "send"
	r.s.Mark("110:1:3", time.Now())
	work()
	if len(r.n.Rows()) != 4 {
		t.Fatal("send não gravou")
	}
	r.env["REVERSE_MODE"] = "off"
	r.s.Mark("110:1:4", time.Now())
	work()
	if _, err := r.run("reverse"); err == nil || len(r.n.Rows()) != 4 {
		t.Fatal("desligar não apagou o ponto de partida")
	}
}
