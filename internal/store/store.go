// Package store keeps sync state in a local SQLite file (ADR-0007).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // CGO-free driver

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

// State of an item within one binding.
type State string

const (
	Baseline  State = "baseline"  // existed before future-only started; never written
	Pending   State = "pending"   // to be written, possibly held with a reason
	Synced    State = "synced"    // confirmed at the destination
	Withdrawn State = "withdrawn" // unmarked in Nuvio before being written
)

// wasBaseline marks a withdrawn item that came from the baseline.
const wasBaseline domain.Reason = "was_baseline"

// Item is a watched item plus its sync state.
type Item struct {
	domain.WatchedItem
	State    State
	Reason   domain.Reason
	Attempts int
	RetryAt  time.Time
}

// StateWhenSeen is the state of an item found in Nuvio, given what was saved
// about it; the zero Item means nothing was. A withdrawn baseline item that
// returns with its old date is the old row coming back, not a new watch.
func (it Item) StateWhenSeen(w domain.WatchedItem) State {
	switch {
	case it.State == Withdrawn && it.Reason == wasBaseline && it.WatchedAtMS == w.WatchedAtMS:
		return Baseline
	case it.State == "" || it.State == Withdrawn:
		return Pending
	}
	return it.State
}

// Binding is the saved progress of one association.
type Binding struct {
	HasBaseline bool
	Cursor      int64
	CursorValid bool
	SnapshotAt  time.Time
}

// Store is a SQLite database.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

const schemaVersion = 2

const (
	pageBytes = 4096
	// MaxBytes caps the database file. Past it SQLite refuses to grow, and the
	// cycle fails before anything is sent to SIMKL.
	MaxBytes = 64 << 20
	// walBytes is what the write-ahead log is cut back to after a checkpoint.
	walBytes = 4 << 20
	// withdrawnTTL is how long items unmarked in Nuvio are remembered.
	withdrawnTTL = 30 * 24 * time.Hour
)

const schema = `
CREATE TABLE bindings (
  id TEXT PRIMARY KEY,
  baseline_at INTEGER,
  cursor INTEGER,
  snapshot_at INTEGER NOT NULL
) STRICT;
CREATE TABLE items (
  binding TEXT NOT NULL,
  key TEXT NOT NULL,
  content_id TEXT NOT NULL,
  content_type TEXT NOT NULL,
  season INTEGER,
  episode INTEGER,
  watched_at INTEGER NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('baseline','pending','synced','withdrawn')),
  reason TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  retry_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (binding, key)
) STRICT;
CREATE INDEX items_state ON items (binding, state);
CREATE TABLE titles (
  provider TEXT NOT NULL,
  ext_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  simkl_id INTEGER NOT NULL,
  catalog TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  PRIMARY KEY (provider, ext_id, kind)
) STRICT;
CREATE TABLE leases (
  name TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE TABLE tokens (
  account INTEGER PRIMARY KEY,
  access TEXT NOT NULL,
  refresh TEXT NOT NULL,
  scope TEXT NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
`

// schemaV2 adds what the status command shows. It takes no part in decisions.
const schemaV2 = `
CREATE TABLE activity (
  binding TEXT PRIMARY KEY,
  nuvio_ok_at INTEGER,
  simkl_ok_at INTEGER,
  success_at INTEGER,
  failure_at INTEGER,
  failure TEXT NOT NULL DEFAULT ''
) STRICT;
`

// Open creates or opens the database inside dir. The file holds credentials
// and personal history, so it is readable by the owner only.
func Open(ctx context.Context, dir string) (*Store, error) { return open(ctx, dir, MaxBytes) }

func open(ctx context.Context, dir string, limit int64) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: diretório de dados indisponível: %w", err)
	}
	path := filepath.Join(dir, "bridge.db")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	q := url.Values{
		"_pragma": {"busy_timeout(10000)", "journal_mode(WAL)", "synchronous(FULL)",
			fmt.Sprintf("page_size(%d)", pageBytes),
			fmt.Sprintf("max_page_count(%d)", limit/pageBytes),
			fmt.Sprintf("journal_size_limit(%d)", walBytes)},
		"_txlock": {"immediate"},
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// Size returns the bytes used by the database file.
func (s *Store) Size(ctx context.Context) (int64, error) {
	var pages, size int64
	if err := s.db.QueryRowContext(ctx, "SELECT page_count, page_size FROM pragma_page_count, pragma_page_size").Scan(&pages, &size); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	return pages * size, nil
}

// Check reports damage in the database file.
func (s *Store) Check(ctx context.Context) error {
	var result string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if result != "ok" {
		return errors.New("store: banco danificado; restaure um backup")
	}
	return nil
}

// Backup writes a consistent copy to a new file while others use the database,
// and checks it before returning.
func (s *Store) Backup(ctx context.Context, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // VACUUM INTO accepts an empty file
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return err
	}
	return errors.Join((&Store{db: db}).Check(ctx), db.Close())
}

// prune drops data that no longer affects any decision. SQLite reuses the
// freed pages, so the file stops growing. Synced and baseline items, current or
// withdrawn, are never dropped: they prevent repeated or unwanted writes.
func prune(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM titles WHERE expires_at <= ?", now.UnixMilli()); err != nil {
		return err
	}
	// With the reverse direction on, forgetting an unmarked item could bring it back.
	_, err := tx.ExecContext(ctx, `DELETE FROM items WHERE state = 'withdrawn' AND reason <> ? AND updated_at <= ?
		AND binding NOT IN (SELECT binding FROM reverse)`,
		wasBaseline, now.Add(-withdrawnTTL).UnixMilli())
	return err
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // no-op after a commit
	if err := fn(tx); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var v int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		steps := []string{schema, schemaV2}
		if v < 0 || v > len(steps) {
			return fmt.Errorf("versão de schema %d não suportada", v)
		}
		for _, step := range steps[v:] {
			if _, err := tx.ExecContext(ctx, step); err != nil {
				return err
			}
		}
		if v != schemaVersion {
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
				return err
			}
		}
		return extend(ctx, tx)
	})
}

// LoadBinding returns the saved progress; a missing binding is all zeroes.
func (s *Store) LoadBinding(ctx context.Context, id string) (Binding, error) {
	var baseline, cursor sql.NullInt64
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT baseline_at, cursor, snapshot_at FROM bindings WHERE id = ?", id).Scan(&baseline, &cursor, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Binding{}, nil
	}
	if err != nil {
		return Binding{}, fmt.Errorf("store: %w", err)
	}
	return Binding{HasBaseline: baseline.Valid, Cursor: cursor.Int64, CursorValid: cursor.Valid, SnapshotAt: time.UnixMilli(at)}, nil
}

// Items returns every item of a binding, by key.
func (s *Store) Items(ctx context.Context, binding string) (map[string]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT content_id, content_type, season, episode, watched_at, state, reason, attempts, retry_at
		FROM items WHERE binding = ?`, binding)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()
	out := map[string]Item{}
	for rows.Next() {
		var it Item
		var retry int64
		if err := rows.Scan(&it.ContentID, &it.ContentType, &it.Season, &it.Episode, &it.WatchedAtMS,
			&it.State, &it.Reason, &it.Attempts, &retry); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		it.RetryAt = time.UnixMilli(retry)
		out[it.Key()] = it
	}
	return out, rows.Err()
}

// SaveSnapshot merges a complete history into the binding in one transaction.
// Unknown items enter as pending, or as baseline when asBaseline is set.
// Confirmed items never go back.
func (s *Store) SaveSnapshot(ctx context.Context, binding string, items []domain.WatchedItem, cursor int64, cursorValid, asBaseline bool) error {
	known, err := s.Items(ctx, binding)
	if err != nil {
		return err
	}
	now := s.now().UnixMilli()
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := prune(ctx, tx, s.now()); err != nil {
			return err
		}
		present := make(map[string]bool, len(items))
		for _, w := range items {
			key := w.Key()
			present[key] = true
			old, exists := known[key]
			state := old.StateWhenSeen(w)
			if asBaseline && state != Synced {
				state = Baseline
			}
			if exists && state == old.State && w.WatchedAtMS == old.WatchedAtMS && w.ContentType == old.ContentType {
				continue
			}
			// New data may cure a hold, so reason and schedule are reset.
			if _, err := tx.ExecContext(ctx, `INSERT INTO items
				(binding, key, content_id, content_type, season, episode, watched_at, state, updated_at)
				VALUES (?,?,?,?,?,?,?,?,?)
				ON CONFLICT (binding, key) DO UPDATE SET content_type = excluded.content_type, watched_at = excluded.watched_at,
				state = excluded.state, reason = '', attempts = 0, retry_at = 0, updated_at = excluded.updated_at`,
				binding, key, w.ContentID, w.ContentType, w.Season, w.Episode, w.WatchedAtMS, state, now); err != nil {
				return err
			}
		}
		for key, old := range known {
			if present[key] || (old.State != Pending && old.State != Baseline) {
				continue
			}
			reason := domain.Reason("")
			if old.State == Baseline {
				reason = wasBaseline
			}
			if err := setState(ctx, tx, binding, key, Withdrawn, reason, now); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO bindings (id, baseline_at, cursor, snapshot_at) VALUES (?,?,?,?)
			ON CONFLICT (id) DO UPDATE SET baseline_at = COALESCE(excluded.baseline_at, baseline_at),
			cursor = excluded.cursor, snapshot_at = excluded.snapshot_at`,
			binding, sql.NullInt64{Int64: now, Valid: asBaseline}, sql.NullInt64{Int64: cursor, Valid: cursorValid}, now)
		return err
	})
}

func setState(ctx context.Context, tx *sql.Tx, binding, key string, st State, reason domain.Reason, now int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE items SET state = ?, reason = ?, retry_at = 0, updated_at = ? WHERE binding = ? AND key = ?`,
		st, reason, now, binding, key)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, errors.New("item inexistente"))
	}
	return nil
}

// MarkSynced records items proven to be at the destination.
func (s *Store) MarkSynced(ctx context.Context, binding string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	now := s.now().UnixMilli()
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, k := range keys {
			if err := setState(ctx, tx, binding, k, Synced, "", now); err != nil {
				return err
			}
		}
		return nil
	})
}

// Hold is an item that could not be written, and when to look at it again.
type Hold struct {
	Key     string
	Reason  domain.Reason
	RetryAt time.Time
}

// SaveHolds records why items were not written.
func (s *Store) SaveHolds(ctx context.Context, binding string, holds []Hold) error {
	if len(holds) == 0 {
		return nil
	}
	now := s.now().UnixMilli()
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, h := range holds {
			if _, err := tx.ExecContext(ctx, `UPDATE items SET reason = ?, attempts = attempts + 1, retry_at = ?, updated_at = ?
				WHERE binding = ? AND key = ? AND state IN ('pending','baseline')`, h.Reason, h.RetryAt.UnixMilli(), now, binding, h.Key); err != nil {
				return err
			}
		}
		return nil
	})
}

// Activity is when things last worked for a binding. Zero times mean never.
type Activity struct {
	NuvioOK, SimklOK time.Time
	Success          time.Time // last completed cycle that was allowed to write
	FailureAt        time.Time
	Failure          string // empty once a later cycle completes
}

// SaveActivity merges the outcome of one cycle: zero times keep the saved ones.
func (s *Store) SaveActivity(ctx context.Context, binding string, a Activity) error {
	ms := func(t time.Time) sql.NullInt64 { return sql.NullInt64{Int64: t.UnixMilli(), Valid: !t.IsZero()} }
	_, err := s.db.ExecContext(ctx, `INSERT INTO activity (binding, nuvio_ok_at, simkl_ok_at, success_at, failure_at, failure) VALUES (?,?,?,?,?,?)
		ON CONFLICT (binding) DO UPDATE SET nuvio_ok_at = COALESCE(excluded.nuvio_ok_at, nuvio_ok_at),
		simkl_ok_at = COALESCE(excluded.simkl_ok_at, simkl_ok_at), success_at = COALESCE(excluded.success_at, success_at),
		failure_at = COALESCE(excluded.failure_at, failure_at), failure = excluded.failure`,
		binding, ms(a.NuvioOK), ms(a.SimklOK), ms(a.Success), ms(a.FailureAt), a.Failure)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// LoadActivity returns the saved activity; a missing binding is all zeroes.
func (s *Store) LoadActivity(ctx context.Context, binding string) (Activity, error) {
	var a Activity
	var nuvio, simkl, success, failure sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT nuvio_ok_at, simkl_ok_at, success_at, failure_at, failure FROM activity WHERE binding = ?`, binding).
		Scan(&nuvio, &simkl, &success, &failure, &a.Failure)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, fmt.Errorf("store: %w", err)
	}
	for _, f := range []struct {
		from sql.NullInt64
		to   *time.Time
	}{{nuvio, &a.NuvioOK}, {simkl, &a.SimklOK}, {success, &a.Success}, {failure, &a.FailureAt}} {
		if f.from.Valid {
			*f.to = time.UnixMilli(f.from.Int64)
		}
	}
	return a, nil
}

// LoadTitle returns a cached, unexpired title resolution.
func (s *Store) LoadTitle(ctx context.Context, r domain.TitleRef) (domain.Title, bool, error) {
	var t domain.Title
	err := s.db.QueryRowContext(ctx, `SELECT simkl_id, catalog FROM titles WHERE provider = ? AND ext_id = ? AND kind = ? AND expires_at > ?`,
		r.Provider, r.ID, r.Kind, s.now().UnixMilli()).Scan(&t.SimklID, &t.Catalog)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	if err != nil {
		return t, false, fmt.Errorf("store: %w", err)
	}
	return t, true, nil
}

// SaveTitle caches a title resolution until expires.
func (s *Store) SaveTitle(ctx context.Context, r domain.TitleRef, t domain.Title, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO titles (provider, ext_id, kind, simkl_id, catalog, expires_at) VALUES (?,?,?,?,?,?)`,
		r.Provider, r.ID, r.Kind, t.SimklID, t.Catalog, expires.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// AcquireLease takes or renews a named lock. It fails while another owner's
// lease has not expired.
func (s *Store) AcquireLease(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	now := s.now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO leases (name, owner, expires_at) VALUES (?,?,?)
		ON CONFLICT (name) DO UPDATE SET owner = excluded.owner, expires_at = excluded.expires_at
		WHERE leases.owner = excluded.owner OR leases.expires_at <= ?`,
		name, owner, now.Add(ttl).UnixMilli(), now.UnixMilli())
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ReleaseLease drops the lock only if owner still holds it.
func (s *Store) ReleaseLease(ctx context.Context, name, owner string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM leases WHERE name = ? AND owner = ?`, name, owner)
	return err
}

// LoadToken returns the grant saved for a SIMKL account.
func (s *Store) LoadToken(ctx context.Context, account int64) (domain.Token, error) {
	var t domain.Token
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT access, refresh, scope, expires_at FROM tokens WHERE account = ?`, account).
		Scan(&t.Access, &t.Refresh, &t.Scope, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return t, domain.ErrTokenMissing
	}
	if err != nil {
		return t, fmt.Errorf("store: %w", err)
	}
	t.ExpiresAt = time.UnixMilli(exp)
	return t, nil
}

// Accounts lists the SIMKL accounts with a saved grant.
func (s *Store) Accounts(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT account FROM tokens ORDER BY account")
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SaveToken stores the grant of a SIMKL account.
func (s *Store) SaveToken(ctx context.Context, account int64, t domain.Token) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO tokens (account, access, refresh, scope, expires_at) VALUES (?,?,?,?,?)`,
		account, t.Access, t.Refresh, t.Scope, t.ExpiresAt.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}
