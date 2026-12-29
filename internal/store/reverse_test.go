package store

import (
	"testing"
	"time"
)

func TestReverseState(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir)
	start := time.UnixMilli(1_700_000_000_000)
	for _, since := range []string{"2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"} {
		if err := s.SaveReverse(ctx, "a", Reverse{Since: since, StartedAt: start}); err != nil {
			t.Fatal(err)
		}
		start = start.Add(time.Hour)
	}
	got, err := s.LoadReverse(ctx, "a")
	if err != nil || got.Since != "2026-01-02T00:00:00Z" || !got.StartedAt.Equal(start.Add(-2*time.Hour)) {
		t.Fatalf("%+v %v", got, err)
	}

	// An unmarked item is remembered for as long as the direction is on.
	save(t, s, "a", false, movie("tt1", 1))
	save(t, s, "b", false, movie("tt1", 1))
	save(t, s, "a", false)
	save(t, s, "b", false)
	s.now = func() time.Time { return time.Now().Add(2 * withdrawnTTL) }
	if a, b := save(t, s, "a", false), save(t, s, "b", false); len(a) != 1 || len(b) != 0 {
		t.Fatalf("%v %v", a, b)
	}

	// Releases before this one refuse a newer user_version.
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil || v != 2 {
		t.Fatalf("%d %v", v, err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE extensions SET version = 99"); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(ctx, dir); err == nil {
		_ = other.Close()
		t.Fatal("aceitou extensão mais nova")
	}
}
