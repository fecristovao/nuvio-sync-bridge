package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

var ctx = context.Background()

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func movie(id string, at int64) domain.WatchedItem {
	return domain.WatchedItem{ContentID: id, ContentType: "movie", WatchedAtMS: at}
}

func save(t *testing.T, s *Store, b string, baseline bool, items ...domain.WatchedItem) map[string]Item {
	t.Helper()
	if err := s.SaveSnapshot(ctx, b, items, 1, true, baseline); err != nil {
		t.Fatal(err)
	}
	got, err := s.Items(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestLifecycleSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a, b, c := movie("tt1", 1), movie("tt2", 2), movie("tt3", 3)
	save(t, s, "x", true, a)
	save(t, s, "x", false, a, b, c)
	if err := s.MarkSynced(ctx, "x", []string{b.Key()}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	b.WatchedAtMS = 99 // watched again
	got := save(t, s, "x", false, a, b)
	if got[a.Key()].State != Baseline || got[b.Key()].State != Synced || got[c.Key()].State != Withdrawn {
		t.Fatalf("%+v", got)
	}
	if got = save(t, s, "x", false, a, b, c); got[c.Key()].State != Pending {
		t.Fatalf("item remarcado: %+v", got[c.Key()])
	}
	if p, _ := s.LoadBinding(ctx, "x"); !p.HasBaseline || !p.CursorValid {
		t.Fatalf("%+v", p)
	}
	if other, _ := s.Items(ctx, "y"); len(other) != 0 {
		t.Fatal("associações misturadas")
	}
}

func TestNewDataClearsHold(t *testing.T) {
	s := open(t, t.TempDir())
	a := movie("tt1", 0)
	save(t, s, "x", false, a)
	if err := s.SaveHolds(ctx, "x", []Hold{{a.Key(), domain.ReasonUnknownDate, time.Now().Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if got := save(t, s, "x", false, a)[a.Key()]; got.Reason != domain.ReasonUnknownDate || got.Attempts != 1 {
		t.Fatalf("%+v", got)
	}
	a.WatchedAtMS = 5
	if got := save(t, s, "x", false, a)[a.Key()]; got.Reason != "" || got.RetryAt.After(time.Now()) {
		t.Fatalf("%+v", got)
	}
}

func TestLease(t *testing.T) {
	dir := t.TempDir()
	stores := []*Store{open(t, dir), open(t, dir)} // two connections, like two processes
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			ok, err := stores[i%2].AcquireLease(ctx, "l", string(rune('a'+i)), time.Minute)
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d donos", won.Load())
	}
	s := stores[0]
	if err := s.ReleaseLease(ctx, "l", "intruso"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.AcquireLease(ctx, "l", "intruso", time.Minute); ok {
		t.Fatal("intruso liberou o lease alheio")
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if ok, _ := s.AcquireLease(ctx, "l", "novo", time.Minute); !ok {
		t.Fatal("lease vencido não foi retomado")
	}
}

func TestUnavailableStorage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, file); err == nil {
		t.Fatal("caminho inválido aceito")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bridge.db"), []byte("isto não é um banco de dados sqlite, apenas texto solto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, dir); err == nil {
		t.Fatal("arquivo corrompido aceito")
	}
}
