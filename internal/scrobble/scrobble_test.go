package scrobble

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
)

type bench struct {
	t        *testing.T
	s        *Sender
	r        *Route
	now      time.Time
	sent     []string
	times    []time.Time
	fail     []error // answers to the next calls; nil accepts
	account  error
	allowed  error
	reason   domain.Reason
	log      bytes.Buffer
	onCall   func()
	verifies int
}

func (b *bench) VerifyAccount(context.Context) error { b.verifies++; return b.account }
func (b *bench) Scrobble(_ context.Context, action string, p simkl.Play, percent int) (string, error) {
	b.times = append(b.times, b.now)
	if b.onCall != nil {
		b.onCall()
	}
	if len(b.fail) > 0 {
		err := b.fail[0]
		b.fail = b.fail[1:]
		if err != nil {
			return "", err
		}
	}
	b.sent = append(b.sent, fmt.Sprintf("%s %d %d", action, p.SimklID, percent))
	return action, nil
}

func newBench(t *testing.T) *bench {
	b := &bench{t: t, now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	b.s = New(b, slog.New(slog.NewTextHandler(&b.log, nil)), true)
	b.s.Now = func() time.Time { return b.now }
	b.r = &Route{Name: "a", Allowed: func(context.Context) error { return b.allowed },
		Identify: func(_ context.Context, _, id string) (simkl.Play, domain.Reason, error) {
			return simkl.Play{SimklID: int64(len(id)), Kind: domain.Movie}, b.reason, nil
		}}
	return b
}

func (b *bench) ev(action, id string, percent float64) {
	b.s.Receive(b.r, addon.Event{Action: action, Type: "movie", ID: id, Position: time.Duration(percent * float64(time.Minute)), Duration: 100 * time.Minute})
}

// pass lets time go by, running the sender when it is due.
func (b *bench) pass(d time.Duration) {
	end := b.now.Add(d)
	for range 1000 {
		wait := b.s.step(context.Background())
		if b.now.Add(wait).After(end) {
			b.now = end
			return
		}
		b.now = b.now.Add(wait)
	}
	b.t.Fatal("laço sem espera")
}

func (b *bench) want(sent ...string) {
	b.t.Helper()
	if !slices.Equal(b.sent, sent) {
		b.t.Fatalf("enviado %q, esperado %q\n%s", b.sent, sent, b.log.String())
	}
	for i := 1; i < len(b.times); i++ {
		if d := b.times[i].Sub(b.times[i-1]); d < 20*time.Second {
			b.t.Fatalf("chamadas com %s de intervalo", d)
		}
	}
}

// The real sequence a PC sent on 2026-12-29, with its timing.
func TestRealSequence(t *testing.T) {
	b := newBench(t)
	for _, e := range []struct {
		action  string
		percent float64
		after   int
	}{{"start", 0, 23}, {"pause", 0.3, 5}, {"start", 0.3, 3}, {"stop", 0.3, 24}, {"start", 0.3, 8}, {"start", 30.5, 9}, {"pause", 30.6, 3},
		{"pause", 14.8, 2}, {"start", 14.8, 6}, {"start", 2.4, 4}, {"stop", 2.4, 60}} {
		b.ev(e.action, "x", e.percent)
		b.pass(time.Duration(e.after) * time.Second)
	}
	b.want("start 1 0", "pause 1 0", "stop 1 0", "start 1 30", "stop 1 2")
}

func TestSeekSendsNothing(t *testing.T) {
	b := newBench(t)
	b.ev("start", "x", 0)
	b.pass(time.Minute)
	for p := range 20 {
		b.ev("start", "x", float64(p*5))
		b.pass(30 * time.Second)
	}
	b.want("start 1 0")
	b.ev("pause", "x", 40)
	b.pass(time.Minute)
	b.ev("pause", "x", 10) // seek while paused: carried by the next action
	b.pass(time.Minute)
	b.ev("stop", "x", 10)
	b.pass(time.Minute)
	b.want("start 1 0", "pause 1 40", "stop 1 10")
}

func TestQuickChangesCancelOut(t *testing.T) {
	b := newBench(t)
	b.ev("start", "x", 0) // opened by mistake
	b.ev("stop", "x", 0.2)
	b.pass(time.Minute)
	b.want()
	b.ev("start", "x", 5)
	b.pass(time.Minute)
	b.ev("pause", "x", 6)
	b.ev("start", "x", 6)
	b.pass(time.Minute)
	b.want("start 1 5")
}

func TestWatchedThreshold(t *testing.T) {
	b := newBench(t)
	b.ev("start", "x", 0)
	b.pass(time.Minute)
	b.ev("stop", "x", 79.99)
	b.pass(time.Minute)
	b.want("start 1 0", "stop 1 79")
}

func TestFinishedIsNeverReplaced(t *testing.T) {
	b := newBench(t)
	b.ev("start", "x", 70)
	b.pass(5 * time.Second)
	b.ev("stop", "x", 95)
	b.ev("start", "x", 0) // watching again right away
	b.ev("stop", "x", 95)
	b.ev("start", "yy", 0) // next one
	b.pass(3 * time.Minute)
	b.want("start 1 70", "stop 1 95", "start 2 0")
}

func TestNextEpisodeKeepsOrder(t *testing.T) {
	b := newBench(t)
	b.ev("start", "x", 0)
	b.pass(time.Minute)
	b.ev("stop", "x", 98)
	b.ev("start", "yy", 0)
	b.fail = []error{&httpx.Error{Kind: httpx.Network}, &httpx.Error{Kind: httpx.RateLimited, RetryAfter: 2 * time.Second}}
	b.pass(5 * time.Minute)
	b.want("start 1 0", "stop 1 98", "start 2 0")
}

func TestFailures(t *testing.T) {
	down := &httpx.Error{Kind: httpx.Server}
	b := newBench(t)
	b.fail = []error{down, down, down, down, down}
	b.ev("start", "x", 0)
	b.pass(5 * time.Minute)
	if len(b.times) != maxTries {
		t.Fatalf("%d tentativas", len(b.times))
	}
	b.fail = nil
	b.ev("stop", "x", 50) // SIMKL never heard of the start
	b.pass(time.Minute)
	b.want("stop 1 50")

	b = newBench(t) // a refusal is not repeated
	b.fail = []error{&httpx.Error{Kind: httpx.Invalid}}
	b.ev("start", "x", 0)
	b.pass(time.Hour)
	if len(b.times) != 1 {
		t.Fatalf("%d tentativas", len(b.times))
	}

	b = newBench(t) // quota: stay away, then what waited is too old
	b.fail = []error{&httpx.Error{Kind: httpx.Quota, RetryAfter: time.Hour}}
	b.ev("start", "x", 0)
	b.pass(time.Minute)
	b.ev("stop", "x", 90)
	b.pass(2 * time.Hour)
	b.want()
	if len(b.times) != 1 || !strings.Contains(b.log.String(), "antigo demais") {
		t.Fatalf("%d %s", len(b.times), b.log.String())
	}
}

func TestNewerStateReplacesAFailedOne(t *testing.T) {
	b := newBench(t)
	b.fail = []error{&httpx.Error{Kind: httpx.Server}}
	b.onCall = func() { b.onCall = nil; b.ev("pause", "x", 7) } // arrives during the call
	b.ev("start", "x", 5)
	b.pass(2 * time.Minute)
	b.want("pause 1 7")
}

func TestDoubtSendsNothing(t *testing.T) {
	for name, set := range map[string]func(*bench){
		"perfil compartilhado": func(b *bench) { b.allowed = ErrShared },
		"título incerto":       func(b *bench) { b.reason = domain.ReasonNumberingDiverges },
		"outra conta":          func(b *bench) { b.account = errors.New("outra conta") },
		"simulação":            func(b *bench) { b.s.Write = false },
	} {
		b := newBench(t)
		set(b)
		b.ev("start", "x", 0)
		b.pass(time.Minute)
		b.ev("stop", "x", 95)
		b.pass(time.Minute)
		if len(b.times) != 0 {
			t.Errorf("%s: enviou %v", name, b.sent)
		}
		if name == "simulação" && strings.Count(b.log.String(), "simulado") != 2 {
			t.Errorf("%s", b.log.String())
		}
	}
}

func TestStopAfterRestart(t *testing.T) {
	b := newBench(t)
	b.ev("stop", "x", 60)
	b.pass(time.Minute)
	b.want("stop 1 60")
	b.s.Receive(b.r, addon.Event{Action: "stop", Type: "movie", ID: "zzz"}) // no duration
	b.pass(time.Minute)
	b.want("stop 1 60")
}

func TestQueueIsBounded(t *testing.T) {
	b := newBench(t)
	for i := range 200 {
		b.ev("start", strings.Repeat("x", i+1), 0)
	}
	if len(b.s.queue) != maxQueue {
		t.Fatal(len(b.s.queue))
	}
}

func TestRunStops(t *testing.T) {
	b := newBench(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.s.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("não parou")
	}
}
