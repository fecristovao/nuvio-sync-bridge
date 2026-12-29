package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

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
