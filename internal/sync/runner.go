package sync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

const (
	cycleTimeout = 15 * time.Minute
	maxBackoff   = time.Hour
	beatMargin   = time.Minute
)

// Runner repeats cycles for every binding until its context ends.
type Runner struct {
	Engines  []*Engine
	Interval time.Duration
	Log      *slog.Logger
	// Beat promises the loop will be heard from again before deadline.
	Beat func(deadline time.Time) error
	Now  func() time.Time
	// Notify, when set, tells a person that a binding has failed for AlertAfter,
	// and later that it works again.
	Notify     func(ctx context.Context, text string) error
	AlertAfter time.Duration
}

type schedule struct {
	next     time.Time
	failures int

	failingSince time.Time
	alerted      bool // the last message said it was failing
}

// Run returns nil on a clean shutdown.
func (r *Runner) Run(ctx context.Context) error {
	plan := make([]schedule, len(r.Engines))
	for {
		for i, e := range r.Engines {
			if ctx.Err() != nil {
				return nil
			}
			if r.Now().Before(plan[i].next) {
				continue
			}
			if err := r.Beat(r.Now().Add(cycleTimeout + writeDeadline + beatMargin)); err != nil {
				return err
			}
			err := r.once(ctx, e)
			if ctx.Err() != nil {
				return nil
			}
			plan[i] = r.after(r.alert(ctx, e, plan[i], err), err)
		}
		wake := plan[0].next
		for _, s := range plan[1:] {
			if s.next.Before(wake) {
				wake = s.next
			}
		}
		if err := r.Beat(wake.Add(beatMargin)); err != nil {
			return err
		}
		if httpx.Sleep(ctx, wake.Sub(r.Now())) != nil {
			return nil
		}
	}
}

// after spaces the next cycle. Repeated failures back off, and a service that
// said how long to stay away is obeyed.
func (r *Runner) after(s schedule, err error) schedule {
	wait := r.Interval
	if err == nil {
		s.failures = 0
	} else {
		s.failures++
		wait = max(wait, httpx.Backoff(s.failures, r.Interval, max(maxBackoff, r.Interval)))
		wait = max(wait, min(httpx.RetryAfter(err), 25*time.Hour))
	}
	s.next = r.Now().Add(wait)
	return s
}

// alert sends at most one message per outage and one when it ends. A message
// that could not be delivered is tried again after the next cycle.
func (r *Runner) alert(ctx context.Context, e *Engine, s schedule, err error) schedule {
	text := ""
	if err == nil {
		s.failingSince = time.Time{}
		if s.alerted {
			text = fmt.Sprintf("%s voltou a sincronizar. O que ficou pendente é enviado sozinho.", e.Binding.Name)
		}
	} else {
		if s.failingSince.IsZero() {
			s.failingSince = r.Now()
		}
		if down := r.Now().Sub(s.failingSince); !s.alerted && down >= r.AlertAfter {
			text = fmt.Sprintf("%s está sem sincronizar há %s. O worker continua tentando. Último erro: %v", e.Binding.Name, down.Round(time.Second), err)
		}
	}
	if text == "" || r.Notify == nil {
		return s
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if sendErr := r.Notify(ctx, text); sendErr != nil {
		r.Log.Warn("aviso não enviado", "binding", e.Binding.Name, "error", sendErr)
		return s
	}
	s.alerted = err != nil
	return s
}

func (r *Runner) once(ctx context.Context, e *Engine) error {
	ctx, cancel := context.WithTimeout(ctx, cycleTimeout)
	defer cancel()
	log := r.Log.With("binding", e.Binding.Name, "mode", e.Mode)
	start := r.Now()
	rep, err := e.Cycle(ctx, Options{Apply: e.Mode != config.Preview, Loop: true})
	switch {
	case errors.Is(err, context.Canceled):
		log.Info("ciclo interrompido pelo encerramento")
	case err != nil:
		log.Error("ciclo falhou", "error", err)
	}
	if rep != nil {
		log.Info("ciclo", "ok", err == nil, "unchanged", rep.Unchanged, "candidates", rep.Candidates,
			"already_watched", rep.AlreadyWatched, "planned", len(rep.Planned), "written", rep.Written,
			"deferred", rep.Deferred, "held", rep.Held, "duration_ms", r.Now().Sub(start).Milliseconds())
	}
	return err
}
