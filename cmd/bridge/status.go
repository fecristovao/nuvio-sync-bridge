package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/health"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
	"github.com/fecristovao/nuvio-sync-bridge/internal/panel"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// view reads the local state only, so it also works while a service is down.
// The status command and the panel both show it.
func (a *app) view(ctx context.Context, st *store.Store) (*panel.View, error) {
	now := time.Now()
	v := &panel.View{Version: version, Mode: string(a.cfg.Mode), Limit: store.MaxBytes, At: now}
	if err := health.Check(a.cfg.DataDir, now); err != nil {
		v.Worker = err.Error()
	}
	var err error
	if v.Size, err = st.Size(ctx); err != nil {
		return nil, err
	}
	for _, b := range a.cfg.Bindings {
		saved, err := st.LoadBinding(ctx, b.ID())
		if err != nil {
			return nil, err
		}
		act, err := st.LoadActivity(ctx, b.ID())
		if err != nil {
			return nil, err
		}
		items, err := st.Items(ctx, b.ID())
		if err != nil {
			return nil, err
		}
		tok, err := st.LoadToken(ctx, b.SimklAccountID)
		if err != nil && !errors.Is(err, domain.ErrTokenMissing) {
			return nil, err
		}
		pb := panel.Binding{
			Name: b.Name, HasBaseline: saved.HasBaseline, NuvioOK: act.NuvioOK, SimklOK: act.SimklOK, Success: act.Success,
			TokenMissing: err != nil, TokenUntil: tok.ExpiresAt,
			Failure: logging.Scrub(act.Failure), FailureAt: act.FailureAt, Total: len(items),
		}
		counts := map[string]int{}
		for _, key := range slices.Sorted(maps.Keys(items)) {
			it := items[key]
			name := string(it.State)
			if it.State == store.Pending {
				if it.Reason != "" {
					name += " (" + string(it.Reason) + ")"
				}
				p := panel.Pending{Key: key, Reason: string(it.Reason), Attempts: it.Attempts}
				if it.RetryAt.After(now) {
					p.Next = it.RetryAt
				}
				pb.Pending = append(pb.Pending, p)
			}
			counts[name]++
		}
		for _, name := range slices.Sorted(maps.Keys(counts)) {
			pb.Counts = append(pb.Counts, panel.Count{Name: name, N: counts[name]})
		}
		v.Bindings = append(v.Bindings, pb)
	}
	return v, nil
}

func (a *app) status(ctx context.Context, listPending bool) error {
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	v, err := a.view(ctx, st)
	if err != nil {
		return err
	}
	alive := v.Worker
	if alive == "" {
		alive = "ativo"
	}
	fmt.Fprintf(a.out, "worker: %s\nmodo: %s\nbanco: %.1f de %d MiB\n", alive, v.Mode, float64(v.Size)/(1<<20), v.Limit>>20)
	for _, b := range v.Bindings {
		baseline := "ausente"
		if b.HasBaseline {
			baseline = "criada"
		}
		fmt.Fprintf(a.out, "\n%s\n  baseline: %s\n  Nuvio respondeu: %s\n  SIMKL respondeu: %s\n  última sincronização completa: %s\n",
			b.Name, baseline, ago(b.NuvioOK), ago(b.SimklOK), ago(b.Success))
		if b.TokenMissing {
			fmt.Fprintln(a.out, "  autorização SIMKL: ausente; execute simkl-login")
		} else {
			// The worker renews it a day early, so a past date means it could not.
			state := "válida até"
			if !v.At.Before(b.TokenUntil) {
				state = "VENCIDA em"
			}
			fmt.Fprintf(a.out, "  autorização SIMKL: %s %s\n", state, b.TokenUntil.UTC().Format(time.RFC3339))
		}
		if b.Failure != "" {
			fmt.Fprintf(a.out, "  FALHA no último ciclo, %s: %s\n", ago(b.FailureAt), b.Failure)
		}
		fmt.Fprintf(a.out, "  itens: %d\n", b.Total)
		for _, c := range b.Counts {
			fmt.Fprintf(a.out, "  %s: %d\n", c.Name, c.N)
		}
		if listPending {
			if err := printPending(a.out, b.Pending); err != nil {
				return err
			}
		}
	}
	return nil
}

func printPending(out io.Writer, items []panel.Pending) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "  PENDENTE\tMOTIVO\tTENTATIVAS\tPRÓXIMA TENTATIVA")
	for _, it := range items {
		reason, next := "aguardando envio", "próximo ciclo"
		if it.Reason != "" {
			reason = it.Reason
		}
		if !it.Next.IsZero() {
			next = it.Next.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(w, "  %q\t%s\t%d\t%s\n", it.Key, reason, it.Attempts, next)
	}
	return w.Flush()
}
