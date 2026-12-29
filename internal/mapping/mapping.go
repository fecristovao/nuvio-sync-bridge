// Package mapping validates Nuvio identifiers. It never guesses: anything it
// cannot prove is held with a reason.
package mapping

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

// minWatchedMS is the lower bound the Nuvio backend itself applies (2000-01-01).
const minWatchedMS = 946684800000

var imdbID = regexp.MustCompile(`^tt[0-9]{5,12}$`)

// ParseID splits a Nuvio content ID into a typed external ID.
func ParseID(contentID string) (provider, id string, reason domain.Reason) {
	if imdbID.MatchString(contentID) {
		return "imdb", contentID, ""
	}
	provider, id, found := strings.Cut(contentID, ":")
	if !found {
		return "", "", domain.ReasonInvalidID
	}
	provider = strings.ToLower(provider)
	switch provider {
	case "tmdb", "tvdb", "simkl", "kitsu":
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
			return "", "", domain.ReasonInvalidID
		}
		return provider, id, ""
	case "mal", "anilist", "anidb":
		return "", "", domain.ReasonAnime
	case "trakt", "mdblist":
		return "", "", domain.ReasonUnsupportedID
	}
	return "", "", domain.ReasonInvalidID
}

// Normalize turns a watched row into a Target, or says why it must be held.
func Normalize(w domain.WatchedItem, now time.Time) (domain.Target, domain.Reason) {
	var t domain.Target
	provider, id, reason := ParseID(w.ContentID)
	if reason != "" {
		return t, reason
	}
	t.Title = domain.TitleRef{Provider: provider, ID: id}
	kitsu := provider == "kitsu"

	switch typ := strings.ToLower(strings.TrimSpace(w.ContentType)); typ {
	case "movie", "film":
		if kitsu {
			return t, domain.ReasonAnimeFormat
		}
		if w.Season != nil || w.Episode != nil {
			return t, domain.ReasonInvalidType
		}
		t.Title.Kind = domain.Movie
	case "series", "show", "tv", "anime":
		if typ == "anime" && !kitsu {
			return t, domain.ReasonAnime
		}
		if w.Season == nil || w.Episode == nil {
			return t, domain.ReasonMissingEpisode
		}
		if *w.Season < 0 || *w.Episode < 1 {
			return t, domain.ReasonMissingEpisode
		}
		if *w.Season == 0 {
			return t, domain.ReasonSpecial
		}
		t.Title.Kind = domain.Episode
		if kitsu {
			if *w.Season != 1 {
				return t, domain.ReasonAnimeSeason
			}
			t.Title.Kind = domain.Anime
		}
		t.Season, t.Episode = *w.Season, *w.Episode
	default:
		return t, domain.ReasonInvalidType
	}

	if w.WatchedAtMS < minWatchedMS || w.WatchedAtMS > now.Add(24*time.Hour).UnixMilli() {
		return t, domain.ReasonUnknownDate
	}
	t.WatchedAt = time.UnixMilli(w.WatchedAtMS).UTC()
	return t, ""
}

// ParseVideo splits the video ID of a playback event. Films use the content ID
// itself; episodes append :season:episode, or only :episode at Kitsu. What does
// not fit is left without an episode, which Normalize then holds.
func ParseVideo(contentType, id string) domain.WatchedItem {
	w := domain.WatchedItem{ContentID: id, ContentType: contentType}
	if t := strings.ToLower(strings.TrimSpace(contentType)); t == "movie" || t == "film" {
		return w
	}
	parts := strings.Split(id, ":")
	provider, numbers := 2, 2 // tmdb:1:season:episode
	switch {
	case imdbID.MatchString(parts[0]):
		provider = 1
	case strings.EqualFold(parts[0], "kitsu"):
		numbers = 1
	}
	if len(parts) != provider+numbers {
		return w
	}
	season, episode := 1, 0
	for i, raw := range parts[provider:] {
		n, err := strconv.Atoi(raw)
		if err != nil || strconv.Itoa(n) != raw {
			return w
		}
		if i == numbers-1 {
			episode = n
		} else {
			season = n
		}
	}
	w.ContentID, w.Season, w.Episode = strings.Join(parts[:provider], ":"), &season, &episode
	return w
}
