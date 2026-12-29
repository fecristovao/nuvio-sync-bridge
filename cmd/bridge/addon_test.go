package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
)

func TestScrobbleReceiver(t *testing.T) {
	const secret = "segredo-ficticio-com-mais-de-32-caracteres"
	r := newRig(t)
	if _, err := r.run("addon", "--url", "https://bridge.example.com"); err == nil {
		t.Fatal("aceito sem segredo")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	r.env["SCROBBLE_ADDR"], r.env["SCROBBLE_SECRET"] = addr, secret
	for _, bad := range []string{"", "http://bridge.example.com", "https://bridge.example.com/x", "bridge.example.com"} {
		if _, err := r.run("addon", "--url", bad); err == nil {
			t.Errorf("aceito: %q", bad)
		}
	}
	out, err := r.run("addon", "--url", "https://bridge.example.com/")
	if err != nil || strings.Contains(out, secret) {
		t.Fatalf("%v %s", err, out)
	}
	_, path, _ := strings.Cut(out, "https://bridge.example.com")
	path, _, _ = strings.Cut(path, "/manifest.json")

	stop := r.startWorker()
	code := 0
	for range 100 {
		if resp, err := http.Get("http://" + addr + path + "/player/movie/tt0000009/action=stop&currentTime=95&duration=100.json"); err == nil {
			resp.Body.Close()
			code = resp.StatusCode
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	log := stop()
	if code != 200 || strings.Count(log, `"msg":"reprodução"`) != 1 || !strings.Contains(log, `"percent":95`) || !strings.Contains(log, `"binding":"a"`) || strings.Contains(log, path[1:]) || strings.Contains(log, secret) {
		t.Fatalf("%d %s", code, log)
	}
	if n := len(r.s.Writes); n != 0 {
		t.Fatalf("%d gravações", n)
	}
}

func TestSharedAddons(t *testing.T) {
	yes, no := true, false
	ps := []nuvio.Profile{{ID: "a", Index: 1}, {ID: "b", Index: 2, UsesPrimaryAddons: &yes}, {ID: "c", Index: 3, UsesPrimaryAddons: &no}, {ID: "d", Index: 4}}
	for id, want := range map[string][2]int{"a": {1, 1}, "b": {}, "c": {}, "x": {}} {
		if shared, unknown := sharing(ps, id); shared != want[0] || unknown != want[1] {
			t.Errorf("%s: %d %d", id, shared, unknown)
		}
	}
}

// Each profile has its own address and reaches only its own account, and a
// profile whose addons others use reaches none.
func TestScrobbleModes(t *testing.T) {
	const secret = "segredo-ficticio-com-mais-de-32-caracteres"
	for name, c := range map[string]struct {
		mode, sync string
		shares     map[string]bool
		sent       int
		log        string
	}{
		"envia":          {"send", "future-only", map[string]bool{fakes.ProfileB: false}, 1, `"msg":"scrobble enviado"`},
		"simula":         {"preview", "future-only", map[string]bool{fakes.ProfileB: false}, 0, "scrobble simulado"},
		"sync em teste":  {"send", "preview", map[string]bool{fakes.ProfileB: false}, 0, "scrobble simulado"},
		"compartilhado":  {"send", "future-only", map[string]bool{fakes.ProfileB: true}, 0, "scrobble recusado"},
		"não informado":  {"send", "future-only", nil, 0, "scrobble recusado"},
		"apenas escutar": {"log", "future-only", map[string]bool{fakes.ProfileB: false}, 0, `"msg":"reprodução"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.n.SharesAddons = c.shares
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			ln.Close()
			r.env["SCROBBLE_ADDR"], r.env["SCROBBLE_SECRET"], r.env["SCROBBLE_MODE"], r.env["SYNC_MODE"] = addr, secret, c.mode, c.sync
			cfg, err := config.Load(func(k string) string { return r.env[k] })
			if err != nil {
				t.Fatal(err)
			}
			url := "http://" + addr + "/" + addon.Key(secret, cfg.Bindings[0].ID()) + "/player/movie/tt0000001/action=stop&currentTime=95&duration=100.json"
			stop := r.startWorker()
			for range 100 {
				if resp, err := http.Get(url); err == nil {
					resp.Body.Close()
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			time.Sleep(5 * time.Second) // the queue waits 3 s
			log := stop()
			if got := r.s.Scrobbled(); len(got) != c.sent || c.sent > 0 && got[0] != "stop 101 95" {
				t.Errorf("%v\n%s", got, log)
			}
			if !strings.Contains(log, c.log) || strings.Contains(log, secret) {
				t.Errorf("log: %s", log)
			}
		})
	}
}
