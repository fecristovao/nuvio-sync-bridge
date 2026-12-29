package nuvio

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

// NewWatch is a row to add to a profile's history.
type NewWatch struct {
	domain.WatchedItem
	Title string
}

// AddWatched adds rows to a history, with the function the apps themselves use.
// It REPLACES the date, title and type of a row that already exists, so the
// caller must have just read the history and pass only absent keys. Repeating
// the same rows changes nothing.
func (c *Client) AddWatched(ctx context.Context, profile int, items []NewWatch) error {
	const op = "sync_push_watched_items"
	type row struct {
		ContentID   string `json:"content_id"`
		ContentType string `json:"content_type"`
		Title       string `json:"title"`
		Season      *int   `json:"season"`
		Episode     *int   `json:"episode"`
		WatchedAt   int64  `json:"watched_at"`
	}
	rows := make([]row, len(items))
	for i, w := range items {
		if w.ContentID == "" || w.ContentType == "" || w.WatchedAtMS <= 0 || (w.Season == nil) != (w.Episode == nil) {
			return errors.New("nuvio: item inválido para gravar")
		}
		rows[i] = row{w.ContentID, w.ContentType, w.Title, w.Season, w.Episode, w.WatchedAtMS}
	}
	if len(rows) == 0 || profile < 1 {
		return errors.New("nuvio: nada a gravar")
	}
	var ignored json.RawMessage
	return c.rpc(ctx, op, map[string]any{"p_items": rows, "p_profile_id": profile}, &ignored)
}
