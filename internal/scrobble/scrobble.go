// Package scrobble turns the playback events of the Nuvio apps into the few
// calls SIMKL accepts (ADR-0015). It only complements the history sync, which
// still records what was finished, so an event may be dropped but never guessed.
package scrobble

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
)

const (
	settle   = 3 * time.Second  // lets quick changes of mind cancel out
	gap      = 21 * time.Second // SIMKL locks scrobbles for 20 s per user
	maxAge   = 10 * time.Minute // an older position is no longer true
	maxTries = 4
	maxQueue = 50
	verified = time.Hour // how long the account check is trusted
	forget   = 24 * time.Hour
	// minStop: an item opened and closed at once is not worth a resume point.
	minStop = 1
)

// Dest is the SIMKL side.
type Dest interface {
	VerifyAccount(ctx context.Context) error
	Scrobble(ctx context.Context, action string, p simkl.Play, percent int) (string, error)
}

// Route is one binding: whose events these are and how to read them.
type Route struct {
	Name string
	// Allowed fails when the events might belong to somebody else.
	Allowed  func(ctx context.Context) error
	Identify func(ctx context.Context, contentType, videoID string) (simkl.Play, domain.Reason, error)
}

// Sender serves one SIMKL account. All network calls happen in Run.
type Sender struct {
	Dest  Dest
	Log   *slog.Logger
	Write bool // false only logs what would be sent
	Now   func() time.Time

	mu       sync.Mutex
	queue    []*job
	sessions map[string]*session
	wake     chan struct{}

	next    time.Time // no call before this
	checked time.Time // last successful account check
}

// session is what SIMKL was last told about one item.
type session struct {
	action  string // empty: nothing yet
	percent float64
	seen    float64 // latest known position
	at      time.Time
}

type job struct {
	route   *Route
	key     string
	event   addon.Event
	percent float64
	at, due time.Time
	tries   int
	prev    session
}

// final jobs mark something watched, so later events never replace them.
func (j *job) final() bool { return j.event.Action == "stop" && j.percent >= simkl.WatchedPercent }

// New prepares a sender.
func New(d Dest, log *slog.Logger, write bool) *Sender {
	return &Sender{Dest: d, Log: log, Write: write, Now: time.Now, sessions: map[string]*session{}, wake: make(chan struct{}, 1)}
}

// Receive queues an event. It never blocks on the network: the app is waiting.
func (s *Sender) Receive(r *Route, e addon.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	for k, st := range s.sessions {
		if now.Sub(st.at) > forget {
			delete(s.sessions, k)
		}
	}
	key := r.Name + "|" + e.Type + "|" + e.ID
	st := s.sessions[key]
	if st == nil {
		st = &session{}
		s.sessions[key] = st
	}
	st.at = now
	if p := e.Percent(); p >= 0 {
		st.seen = p
	}
	// What SIMKL will know once the queue's lasting jobs are sent.
	action, percent := st.action, st.percent
	for _, j := range s.queue {
		if j.key == key && j.final() {
			action, percent = "stop", j.percent
		}
	}
	i := slices.IndexFunc(s.queue, func(j *job) bool { return j.key == key && !j.final() })
	current := action
	if i >= 0 {
		current = s.queue[i].event.Action
	}
	if e.Action == current && e.Action != "stop" {
		// The apps repeat the last action after a seek. SIMKL wants no call for
		// that: the next real action carries the position.
		if i >= 0 {
			s.queue[i].percent = st.seen
		}
		return
	}
	if i >= 0 {
		s.queue = slices.Delete(s.queue, i, i+1)
	}
	same := e.Action == action && math.Abs(percent-st.seen) < 1
	switch {
	case e.Action == "start" && action == "start": // paused and resumed before the pause was sent
		return
	case e.Action != "start" && same:
		return
	case e.Action == "stop" && (action == "" || action == "stop") && st.seen < minStop:
		return
	}
	j := &job{route: r, key: key, event: e, percent: st.seen, at: now, due: now.Add(settle)}
	if len(s.queue) >= maxQueue {
		s.Log.Warn("scrobble descartado: fila cheia", "binding", s.queue[0].route.Name)
		s.queue = s.queue[1:]
	}
	s.queue = append(s.queue, j)
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run sends until ctx ends. What is still queued then is dropped.
func (s *Sender) Run(ctx context.Context) {
	for {
		wait := s.step(ctx)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// step handles at most one job and says when to look again.
func (s *Sender) step(ctx context.Context) time.Duration {
	s.mu.Lock()
	now := s.Now()
	if len(s.queue) == 0 {
		s.mu.Unlock()
		return time.Hour
	}
	// Strictly in order: ending one item after the next began would clear it.
	j := s.queue[0]
	ready := j.due
	if s.next.After(ready) {
		ready = s.next
	}
	if wait := ready.Sub(now); wait > 0 {
		s.mu.Unlock()
		return wait
	}
	s.queue = s.queue[1:]
	st := s.sessions[j.key]
	if st == nil {
		st = &session{at: now}
		s.sessions[j.key] = st
	}
	j.prev = *st
	st.action, st.percent = j.event.Action, j.percent // as if sent: events may arrive meanwhile
	s.mu.Unlock()

	err := s.send(ctx, j)
	if err == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st.action == j.event.Action && st.percent == j.percent {
		st.action, st.percent = j.prev.action, j.prev.percent
	}
	if ctx.Err() != nil {
		return time.Hour
	}
	newer := slices.ContainsFunc(s.queue, func(q *job) bool { return q.key == j.key })
	switch {
	case !transient(err):
		s.Log.Warn("scrobble descartado", "binding", j.route.Name, "action", j.event.Action, "error", err)
	case newer && !j.final():
	case j.tries+1 >= maxTries:
		s.Log.Warn("scrobble descartado após tentativas", "binding", j.route.Name, "action", j.event.Action, "error", err)
	default:
		j.tries++
		s.queue = slices.Insert(s.queue, 0, j)
	}
	s.next = later(s.next, s.Now().Add(max(gap, httpx.RetryAfter(err))))
	return 0
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func transient(err error) bool {
	return httpx.IsKind(err, httpx.RateLimited) || httpx.IsKind(err, httpx.Server) || httpx.IsKind(err, httpx.Network)
}

// whole is the percentage rounded down, so that 79.9 never becomes a watched item.
func (j *job) whole() int { return int(math.Floor(j.percent)) }

func (s *Sender) send(ctx context.Context, j *job) error {
	log := s.Log.With("binding", j.route.Name, "action", j.event.Action, "id", j.event.ID, "percent", j.whole())
	if s.Now().Sub(j.at) > maxAge {
		log.Warn("scrobble descartado: antigo demais")
		return nil
	}
	if err := j.route.Allowed(ctx); err != nil {
		if transient(err) {
			return err
		}
		log.Warn("scrobble recusado", "error", err)
		return nil
	}
	play, reason, err := j.route.Identify(ctx, j.event.Type, j.event.ID)
	if err != nil {
		return err
	}
	if reason != "" {
		log.Info("scrobble não enviado", "reason", reason)
		return nil
	}
	log = log.With("simkl_id", play.SimklID, "season", play.Season, "episode", play.Episode)
	if !s.Write {
		log.Info("scrobble simulado: nada foi enviado")
		return nil
	}
	if s.Now().Sub(s.checked) > verified {
		if err := s.Dest.VerifyAccount(ctx); err != nil {
			return err
		}
		s.checked = s.Now()
	}
	result, err := s.Dest.Scrobble(ctx, j.event.Action, play, j.whole())
	if err != nil {
		return err
	}
	s.next = s.Now().Add(gap)
	log.Info("scrobble enviado", "result", result)
	return nil
}

// ErrShared refuses events that could come from another profile.
var ErrShared = errors.New("outro perfil usa, ou pode usar, os addons deste; não dá para saber quem assistiu")
