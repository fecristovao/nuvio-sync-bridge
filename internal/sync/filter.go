package sync

import (
	"errors"
	"slices"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

var (
	ErrFilterRequired = errors.New("sync: para gravar histórico antigo, informe ao menos um filtro")
	ErrPlanChanged    = errors.New("sync: a quantidade planejada difere de --expect; nada foi gravado. Simule de novo")
)

// Filter selects old items, those in the baseline, for one manual run. Zero
// fields do not restrict.
type Filter struct {
	Titles       []string    // content IDs as Nuvio stores them
	Kind         domain.Kind // by the ID stored, so an anime under an IMDb ID is an Episode
	Since, Until time.Time   // watched at or after Since, and before Until
}

func (f *Filter) empty() bool {
	return len(f.Titles) == 0 && f.Kind == "" && f.Since.IsZero() && f.Until.IsZero()
}

func (f *Filter) match(it store.Item, now time.Time) bool {
	if it.State != store.Baseline || len(f.Titles) > 0 && !slices.Contains(f.Titles, it.ContentID) {
		return false
	}
	at := time.UnixMilli(it.WatchedAtMS)
	if !f.Since.IsZero() && at.Before(f.Since) || !f.Until.IsZero() && !at.Before(f.Until) {
		return false
	}
	if f.Kind == "" {
		return true
	}
	t, reason := mapping.Normalize(it.WatchedItem, now)
	return reason == "" && t.Title.Kind == f.Kind
}
