package main

import (
	"context"
	gosync "sync"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/scrobble"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
	"github.com/fecristovao/nuvio-sync-bridge/internal/sync"
)

// profilesTTL is how long a check of who shares the addons is trusted.
const profilesTTL = 10 * time.Minute

// scrobbler starts one sender per SIMKL account and returns where the events
// go. Each binding has an address of its own, so its events reach its account.
func (a *app) scrobbler(ctx context.Context, src *nuvio.Client, st *store.Store) (receive func(addon.Event), stop func()) {
	if a.cfg.ScrobbleMode == config.ScrobbleLog {
		return func(addon.Event) {}, func() {}
	}
	write := a.cfg.ScrobbleMode == config.ScrobbleSend && a.cfg.Mode != config.Preview
	a.log.Info("scrobble ligado", "mode", a.cfg.ScrobbleMode, "writes", write)
	if a.cfg.ScrobbleMode == config.ScrobbleSend && !write {
		a.log.Warn("scrobble apenas simulado: SYNC_MODE=preview não permite escrita")
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg gosync.WaitGroup
	senders := map[int64]*scrobble.Sender{}
	targets := map[string]func(addon.Event){}
	for _, b := range a.cfg.Bindings {
		// A client and an owner of its own: the history cycle runs at the same
		// time, and only different owners exclude each other when renewing.
		e := a.engine(b, src, st)
		dest := a.simkl.Account(b.SimklAccountID, st, a.owner+"-scrobble")
		e.Dest = dest
		s := senders[b.SimklAccountID]
		if s == nil {
			s = scrobble.New(dest, a.log, write)
			senders[b.SimklAccountID] = s
			wg.Add(1)
			go func() { defer wg.Done(); s.Run(ctx) }()
		}
		r := &scrobble.Route{Name: b.Name, Allowed: exclusive(src, b), Identify: a.remember(e, st)}
		targets[b.Name] = func(ev addon.Event) { s.Receive(r, ev) }
	}
	return func(e addon.Event) { targets[e.Binding](e) }, func() { cancel(); wg.Wait() }
}

// remember keeps which content ID the app uses for each title played, so that
// the title can be found when SIMKL reports it as watched (ADR-0016).
func (a *app) remember(e *sync.Engine, st *store.Store) func(context.Context, string, string) (simkl.Play, domain.Reason, error) {
	return func(ctx context.Context, typ, id string) (simkl.Play, domain.Reason, error) {
		p, reason, err := e.Identify(ctx, typ, id)
		if err == nil && reason == "" && a.cfg.ReverseMode != config.ReverseOff {
			play := store.Play{ContentID: mapping.ParseVideo(typ, id).ContentID, ContentType: typ, SimklID: p.SimklID}
			if err := st.SavePlay(ctx, e.Binding.ID(), play); err != nil {
				a.log.Warn("título em reprodução não registrado", "error", err)
			}
		}
		return p, reason, err
	}
}

// exclusive fails unless the bound profile is still the same one and nobody
// else uses its addons, since the events do not say who is watching.
func exclusive(src *nuvio.Client, b config.Binding) func(context.Context) error {
	var until time.Time
	return func(ctx context.Context) error {
		if time.Now().Before(until) {
			return nil
		}
		if err := src.VerifyProfile(ctx, b.NuvioAccountID, b.NuvioProfileIndex, b.NuvioProfileUUID); err != nil {
			return err
		}
		ps, err := src.Profiles(ctx)
		if err != nil {
			return err
		}
		if shared, unknown := sharing(ps, b.NuvioProfileUUID); shared+unknown > 0 {
			return scrobble.ErrShared
		}
		until = time.Now().Add(profilesTTL)
		return nil
	}
}
