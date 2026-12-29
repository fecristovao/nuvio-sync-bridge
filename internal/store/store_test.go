package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

var ctx = context.Background()

func openTest(t *testing.T, dir string) *Store {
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
	s := openTest(t, dir)
	a, b, c := movie("tt1", 1), movie("tt2", 2), movie("tt3", 3)
	save(t, s, "x", true, a)
	save(t, s, "x", false, a, b, c)
	if err := s.MarkSynced(ctx, "x", []string{b.Key()}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, dir)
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
	s := openTest(t, t.TempDir())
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
	stores := []*Store{openTest(t, dir), openTest(t, dir)} // two connections, like two processes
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

func TestStorageIsBounded(t *testing.T) {
	t.Parallel()
	const limit = 256 << 10
	dir := t.TempDir()
	s, err := open(ctx, dir, limit)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	small, many := history(100), history(5000)
	save(t, s, "x", true, small...)
	if err := s.SaveSnapshot(ctx, "x", many, 2, true, false); err == nil {
		t.Fatal("o banco passou do limite")
	}
	// The refused snapshot must leave the previous state intact and usable.
	b, err := s.LoadBinding(ctx, "x")
	items, err2 := s.Items(ctx, "x")
	if err != nil || err2 != nil || !b.HasBaseline || b.Cursor != 1 || len(items) != 100 {
		t.Fatalf("%v %v %+v itens=%d", err, err2, b, len(items))
	}
	if err := s.MarkSynced(ctx, "x", []string{small[0].Key()}); err != nil {
		t.Fatal(err)
	}
	if size, err := s.Size(ctx); err != nil || size > limit {
		t.Fatalf("%d %v", size, err)
	}
}

func history(n int) []domain.WatchedItem {
	out := make([]domain.WatchedItem, n)
	for i := range out {
		out[i] = movie(fmt.Sprintf("tt%07d", i), 1)
	}
	return out
}

func TestLargeHistoryFitsAndStaleDataIsPruned(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTest(t, dir)
	const binding = "nuvio:00000000-0000-4000-8000-000000000001:00000000-0000-4000-8000-00000000000a>simkl:1234567"
	items := history(20000)
	save(t, s, binding, false, items...)
	size, err := s.Size(ctx)
	if err != nil || size > MaxBytes/4 {
		t.Fatalf("20000 itens ocupam %d bytes (%v)", size, err)
	}
	t.Logf("20000 itens: %.1f MiB", float64(size)/(1<<20))

	ref := domain.TitleRef{Provider: "imdb", ID: "tt1", Kind: domain.Movie}
	if err := s.SaveTitle(ctx, ref, domain.Title{SimklID: 1, Catalog: "movies"}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	save(t, s, binding, false, items[:10]...) // the others become withdrawn
	s.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if got := save(t, s, binding, false, items[:10]...); len(got) != 10 {
		t.Fatalf("restaram %d itens", len(got))
	}
	var titles int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM titles").Scan(&titles); err != nil || titles != 0 {
		t.Fatalf("%d títulos vencidos (%v)", titles, err)
	}
}

// Every round replaces the whole history with new items. Without pruning the
// file would grow about tenfold; page layout alone varies by a few pages.
func TestReplacedHistoryDoesNotAccumulate(t *testing.T) {
	t.Parallel()
	s := openTest(t, t.TempDir())
	const rounds, perRound = 10, 1000
	all, now := history(rounds*perRound), time.Now()
	s.now = func() time.Time { return now }
	var sizes []int64
	for i := range rounds {
		save(t, s, "x", false, all[i*perRound:(i+1)*perRound]...)
		size, err := s.Size(ctx)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, size)
		now = now.Add(31 * 24 * time.Hour)
	}
	// Two rounds coexist: the current one and the one just withdrawn.
	if last := sizes[rounds-1]; last > sizes[0]*3 {
		t.Fatalf("o arquivo acumula dados: %v", sizes)
	}
	t.Log(sizes)
}

func TestMigrationKeepsState(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	a := movie("tt1", 1)
	save(t, s, "x", true, a)
	// Back to the layout of the first version.
	if _, err := s.db.ExecContext(ctx, "DROP TABLE activity; PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s = openTest(t, dir)
	if got, _ := s.Items(ctx, "x"); got[a.Key()].State != Baseline {
		t.Fatalf("%+v", got)
	}
	if err := s.SaveActivity(ctx, "x", Activity{Success: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(ctx, dir); err == nil {
		t.Fatal("schema de versão futura aceito")
	}
}

// crash copies the files of a live database, as they would be found after the
// process was killed, keeping only part of the log.
func crash(t *testing.T, dir string, cutWAL int) string {
	t.Helper()
	to := t.TempDir()
	for _, name := range []string{"bridge.db", "bridge.db-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "bridge.db-wal" {
			b = b[:max(0, len(b)-cutWAL)]
		}
		if err := os.WriteFile(filepath.Join(to, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return to
}

func TestKilledProcess(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	a, b := movie("tt1", 1), movie("tt2", 2)
	save(t, s, "x", true, a)
	save(t, s, "x", false, a, b)
	if err := s.MarkSynced(ctx, "x", []string{b.Key()}); err != nil {
		t.Fatal(err)
	}
	check := func(name, dir string, want State) {
		t.Helper()
		c := openTest(t, dir)
		items, err := c.Items(ctx, "x")
		binding, err2 := c.LoadBinding(ctx, "x")
		if err != nil || err2 != nil || c.Check(ctx) != nil {
			t.Fatalf("%s: %v %v", name, err, err2)
		}
		if !binding.HasBaseline || items[a.Key()].State != Baseline || items[b.Key()].State != want || len(items) != 2 {
			t.Fatalf("%s: %+v", name, items)
		}
	}
	check("após commit", crash(t, dir, 0), Synced)
	// A torn last write loses that transaction whole, and nothing before it.
	// The engine then finds the item at SIMKL instead of sending it again.
	check("último commit incompleto", crash(t, dir, 10), Pending)

	var during string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM items"); err != nil {
			return err
		}
		during = crash(t, dir, 0)
		return errors.New("interrompida")
	})
	if err == nil {
		t.Fatal("esperado erro")
	}
	check("durante transação", during, Synced)
	check("após rollback", crash(t, dir, 0), Synced)
}

func TestWALStaysBounded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTest(t, dir)
	items := history(2000)
	for i := range 15 { // several times walBytes in total
		for j := range items {
			items[j].WatchedAtMS = int64(i + 1)
		}
		if err := s.SaveSnapshot(ctx, "x", items, int64(i), true, false); err != nil {
			t.Fatal(err)
		}
	}
	wal, err := os.Stat(filepath.Join(dir, "bridge.db-wal"))
	if err != nil || wal.Size() > 3*walBytes {
		t.Fatalf("%v %d", err, wal.Size())
	}
}

func TestDedupStateIsNeverPruned(t *testing.T) {
	s := openTest(t, t.TempDir())
	base, done, open := movie("tt1", 1), movie("tt2", 2), movie("tt3", 3)
	save(t, s, "x", true, base)
	save(t, s, "x", false, base, done, open)
	if err := s.MarkSynced(ctx, "x", []string{done.Key()}); err != nil {
		t.Fatal(err)
	}
	save(t, s, "x", false) // everything disappears from Nuvio
	s.now = func() time.Time { return time.Now().AddDate(5, 0, 0) }
	got := save(t, s, "x", false)
	if len(got) != 2 || got[done.Key()].State != Synced || got[base.Key()].State != Withdrawn {
		t.Fatalf("%+v", got)
	}
	if got = save(t, s, "x", false, base, done); got[base.Key()].State != Baseline || got[done.Key()].State != Synced {
		t.Fatalf("%+v", got)
	}
}
