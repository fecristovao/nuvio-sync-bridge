package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// reverseSchema holds what ADR-0016 needs. It is versioned apart from the main
// schema, which releases before v0.1.0-rc.6 refuse when it is newer than theirs:
// they ignore these tables, so going back to one needs no restore.
const (
	reverseVersion = 1
	reverseSchema  = `
CREATE TABLE IF NOT EXISTS extensions (
  name TEXT PRIMARY KEY,
  version INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS reverse (
  binding TEXT PRIMARY KEY,
  since TEXT NOT NULL,
  started_at INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS plays (
  binding TEXT NOT NULL,
  content_id TEXT NOT NULL,
  content_type TEXT NOT NULL,
  simkl_id INTEGER NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (binding, content_id, simkl_id)
) STRICT;
`
	playsTTL = 30 * 24 * time.Hour
)

func extend(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, reverseSchema); err != nil {
		return err
	}
	var v int
	err := tx.QueryRowContext(ctx, "SELECT version FROM extensions WHERE name = 'reverse'").Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, "INSERT INTO extensions (name, version) VALUES ('reverse', ?)", reverseVersion)
		return err
	case err != nil:
		return err
	case v != reverseVersion:
		return fmt.Errorf("versão %d da extensão reverse não suportada", v)
	}
	return nil
}

// Reverse is how far the changes made at SIMKL were read for a binding.
type Reverse struct {
	Since     string    // exactly as SIMKL wrote it; empty before the first read
	StartedAt time.Time // nothing watched before this is ever brought over
}

// LoadReverse returns the zero value when the binding was never read.
func (s *Store) LoadReverse(ctx context.Context, binding string) (Reverse, error) {
	var r Reverse
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT since, started_at FROM reverse WHERE binding = ?", binding).Scan(&r.Since, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("store: %w", err)
	}
	r.StartedAt = time.UnixMilli(at)
	return r, nil
}

// SaveReverse records progress. The starting point, once set, does not move.
func (s *Store) SaveReverse(ctx context.Context, binding string, r Reverse) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO reverse (binding, since, started_at) VALUES (?,?,?)
		ON CONFLICT (binding) DO UPDATE SET since = excluded.since`, binding, r.Since, r.StartedAt.UnixMilli()); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// ClearReverse forgets the starting points, so that turning the feature on
// again does not bring over what happened while it was off.
func (s *Store) ClearReverse(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM reverse"); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Play ties a title the profile played to the ID the app uses for it.
type Play struct {
	ContentID, ContentType string
	SimklID                int64
}

// SavePlay remembers a play for a month.
func (s *Store) SavePlay(ctx context.Context, binding string, p Play) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		if _, err := tx.ExecContext(ctx, "DELETE FROM plays WHERE at <= ?", now.Add(-playsTTL).UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO plays (binding, content_id, content_type, simkl_id, at) VALUES (?,?,?,?,?)
			ON CONFLICT (binding, content_id, simkl_id) DO UPDATE SET content_type = excluded.content_type, at = excluded.at`,
			binding, p.ContentID, p.ContentType, p.SimklID, now.UnixMilli())
		return err
	})
}

// Plays returns what the profile played lately.
func (s *Store) Plays(ctx context.Context, binding string) ([]Play, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT content_id, content_type, simkl_id FROM plays WHERE binding = ?", binding)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()
	var out []Play
	for rows.Next() {
		var p Play
		if err := rows.Scan(&p.ContentID, &p.ContentType, &p.SimklID); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
