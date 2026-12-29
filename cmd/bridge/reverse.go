package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
	"github.com/fecristovao/nuvio-sync-bridge/internal/sync"
)

// reverse shows what would go from SIMKL to Nuvio, or writes one item of it.
func (a *app) reverse(ctx context.Context, binding, only string, apply bool) error {
	if apply && only == "" {
		return errors.New("--apply exige --only com um item da simulação")
	}
	if err := a.cfg.RequireSync(); err != nil {
		return err
	}
	b, err := pick(a.cfg.Bindings, binding)
	if err != nil {
		return err
	}
	src, err := a.nuvio()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	rep, err := a.engine(b, src, st).Reverse(ctx, sync.ReverseOptions{Apply: apply, Only: only})
	if err != nil {
		return err
	}
	if only != "" && len(rep.Planned) == 0 {
		return sync.ErrItemNotFound
	}
	if apply {
		fmt.Fprintf(a.out, "Gravados no Nuvio e confirmados: %d\n", rep.Written)
	} else {
		fmt.Fprintf(a.out, "Simulação: nada foi gravado no Nuvio\nfaltam no Nuvio: %d\n", len(rep.Planned)+rep.Remaining)
	}
	for _, it := range rep.Planned {
		fmt.Fprintf(a.out, "  %q <- simkl %d em %s\n", it.Key, it.SimklID, it.WatchedAt.Format(time.RFC3339))
	}
	for _, r := range slices.Sorted(maps.Keys(rep.Skipped)) {
		fmt.Fprintf(a.out, "não levados, %s: %d\n", r, rep.Skipped[r])
	}
	return nil
}
