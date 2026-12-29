// Package domain holds the types shared by the adapters and the sync engine.
package domain

import (
	"errors"
	"strconv"
	"time"
)

// ErrTokenMissing means no SIMKL credentials are stored for an account.
var ErrTokenMissing = errors.New("nenhuma credencial SIMKL salva para a conta; execute simkl-login")

// WatchedItem is one finished movie or episode as Nuvio stores it.
// Season and Episode are nil when absent; season 0 is a real value (specials).
type WatchedItem struct {
	ContentID   string
	ContentType string
	Season      *int
	Episode     *int
	WatchedAtMS int64 // epoch milliseconds, 0 when unknown
}

// Key mirrors Nuvio's own uniqueness rule: content, season and episode.
func (w WatchedItem) Key() string {
	return w.ContentID + "|" + optional(w.Season) + "|" + optional(w.Episode)
}

func optional(v *int) string {
	if v == nil {
		return "-"
	}
	return strconv.Itoa(*v)
}

// Kind separates movies, episodes and anime episodes.
type Kind string

const (
	Movie   Kind = "movie"
	Episode Kind = "episode"
	// Anime is an episode in flat numbering, without a season (ADR-0009, ADR-0010).
	Anime Kind = "anime"
)

// TitleRef names a movie or a show by one typed external ID.
type TitleRef struct {
	Provider string // imdb, tmdb, tvdb, simkl or kitsu
	ID       string
	Kind     Kind
}

// Target is a validated item, ready to be looked up at the destination.
type Target struct {
	Title     TitleRef
	Season    int
	Episode   int
	WatchedAt time.Time
}

// Reason says why an item is held instead of written. Empty means it is not held.
type Reason string

const (
	ReasonInvalidID      Reason = "invalid_id"
	ReasonUnsupportedID  Reason = "unsupported_id"
	ReasonInvalidType    Reason = "invalid_type"
	ReasonMissingEpisode Reason = "missing_episode"
	ReasonSpecial        Reason = "special_unmapped"
	ReasonAnime          Reason = "anime_unmapped"
	// ReasonAnimeSeason: only season 1 of a Kitsu title has a known meaning.
	ReasonAnimeSeason Reason = "anime_season"
	// ReasonAnimeFormat: a film, special or music video, not a series.
	ReasonAnimeFormat       Reason = "anime_format"
	ReasonUnknownDate       Reason = "unknown_date"
	ReasonTitleUnresolved   Reason = "title_unresolved"
	ReasonTypeMismatch      Reason = "type_mismatch"
	ReasonIDMismatch        Reason = "id_mismatch"
	ReasonEpisodeUnknown    Reason = "episode_unknown"
	ReasonNumberingDiverges Reason = "numbering_divergent"
	// ReasonNumberingUnverified: SIMKL links no TMDB episode to compare with, or
	// reports an anime in a shape whose numbering is not known.
	ReasonNumberingUnverified Reason = "numbering_unverified"
	// ReasonCatalogError: SIMKL answered this title in an unusable way.
	ReasonCatalogError Reason = "catalog_error"
	ReasonUnconfirmed  Reason = "write_unconfirmed"
	ReasonRejected     Reason = "write_rejected"
)

// Token is a SIMKL grant.
type Token struct {
	Access    string
	Refresh   string
	Scope     string
	ExpiresAt time.Time
}

// Title is the destination catalog entry a TitleRef resolved to.
type Title struct {
	SimklID int64
	Catalog string // movies, tv or anime; empty when unresolved
}
