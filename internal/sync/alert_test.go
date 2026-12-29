package sync

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
)

func TestAlerts(t *testing.T) {
	now := at
	var sent []string
	var refuse error
	r := &Runner{Interval: 5 * time.Minute, Now: func() time.Time { return now }, Log: slog.New(slog.DiscardHandler), AlertAfter: time.Hour,
		Notify: func(_ context.Context, text string) error {
			if refuse == nil {
				sent = append(sent, text)
			}
			return refuse
		}}
	e := &Engine{Binding: config.Binding{Name: "sala"}}
	var s schedule
	step := func(after time.Duration, err error, want int) {
		t.Helper()
		now = now.Add(after)
		s = r.alert(context.Background(), e, s, err)
		if len(sent) != want {
			t.Fatalf("esperado %d avisos: %q", want, sent)
		}
	}
	bad := errors.New("simkl fora")
	step(0, nil, 0)
	step(0, bad, 0)
	step(30*time.Minute, nil, 0) // short failure: silence, and the clock restarts
	step(0, bad, 0)
	step(59*time.Minute, bad, 0)
	refuse = errors.New("webhook fora")
	step(time.Minute, bad, 0)
	refuse = nil
	step(time.Minute, bad, 1) // tried again
	step(5*time.Hour, bad, 1) // once per outage
	if !strings.Contains(sent[0], "sala") || !strings.Contains(sent[0], "simkl fora") || !strings.Contains(sent[0], "1h1m") {
		t.Fatalf("%q", sent[0])
	}
	refuse = errors.New("webhook fora")
	step(time.Minute, nil, 1)
	refuse = nil
	step(time.Minute, nil, 2) // the recovery is tried again too
	step(time.Minute, nil, 2)
	step(0, bad, 2)
	step(time.Hour, bad, 3) // a new outage
	r.Notify = nil
	step(time.Hour, nil, 3)
}
