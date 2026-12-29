package mapping

import (
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
)

func TestNormalize(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ok := now.Add(-time.Hour).UnixMilli()
	n := func(v int) *int { return &v }
	tests := []struct {
		name            string
		id, typ         string
		season, episode *int
		at              int64
		want            domain.Reason
	}{
		{"filme imdb", "tt0111161", "movie", nil, nil, ok, ""},
		{"filme tmdb", "tmdb:278", "movie", nil, nil, ok, ""},
		{"episódio", "tt0903747", "series", n(1), n(2), ok, ""},
		{"temporada zero não é ausência", "tt0903747", "series", n(0), n(2), ok, domain.ReasonSpecial},
		{"série sem temporada", "tt0903747", "series", nil, n(2), ok, domain.ReasonMissingEpisode},
		{"série inteira", "tt0903747", "series", nil, nil, ok, domain.ReasonMissingEpisode},
		{"episódio zero", "tt0903747", "series", n(1), n(0), ok, domain.ReasonMissingEpisode},
		{"filme com episódio", "tt0111161", "movie", n(1), n(1), ok, domain.ReasonInvalidType},
		{"tipo desconhecido", "tt0111161", "channel", nil, nil, ok, domain.ReasonInvalidType},
		{"anime do kitsu", "kitsu:7442", "series", n(1), n(1), ok, ""},
		{"anime do kitsu, tipo anime", "kitsu:7442", "anime", n(1), n(1), ok, ""},
		{"kitsu temporada 2", "kitsu:7442", "series", n(2), n(1), ok, domain.ReasonAnimeSeason},
		{"kitsu especial", "kitsu:7442", "series", n(0), n(1), ok, domain.ReasonSpecial},
		{"kitsu sem temporada", "kitsu:7442", "series", nil, n(1), ok, domain.ReasonMissingEpisode},
		{"kitsu episódio zero", "kitsu:7442", "series", n(1), n(0), ok, domain.ReasonMissingEpisode},
		{"kitsu filme", "kitsu:7442", "movie", nil, nil, ok, domain.ReasonAnimeFormat},
		{"kitsu inválido", "kitsu:7442:1", "series", n(1), n(1), ok, domain.ReasonInvalidID},
		{"kitsu sem data", "kitsu:7442", "series", n(1), n(1), 0, domain.ReasonUnknownDate},
		{"outro ID de anime", "mal:21", "series", n(1), n(1), ok, domain.ReasonAnime},
		{"anime por tipo", "tt2560140", "anime", n(1), n(1), ok, domain.ReasonAnime},
		{"trakt", "trakt:12", "movie", nil, nil, ok, domain.ReasonUnsupportedID},
		{"numérico sem prefixo", "12345", "movie", nil, nil, ok, domain.ReasonInvalidID},
		{"título", "The Matrix", "movie", nil, nil, ok, domain.ReasonInvalidID},
		{"imdb com sufixo", "tt0903747:1:2", "series", n(1), n(2), ok, domain.ReasonInvalidID},
		{"tmdb com zero à esquerda", "tmdb:0278", "movie", nil, nil, ok, domain.ReasonInvalidID},
		{"tmdb negativo", "tmdb:-1", "movie", nil, nil, ok, domain.ReasonInvalidID},
		{"vazio", "", "movie", nil, nil, ok, domain.ReasonInvalidID},
		{"data zero", "tt0111161", "movie", nil, nil, 0, domain.ReasonUnknownDate},
		{"data em segundos", "tt0111161", "movie", nil, nil, ok / 1000, domain.ReasonUnknownDate},
		{"data futura", "tt0111161", "movie", nil, nil, now.Add(48 * time.Hour).UnixMilli(), domain.ReasonUnknownDate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Normalize(domain.WatchedItem{ContentID: tt.id, ContentType: tt.typ, Season: tt.season, Episode: tt.episode, WatchedAtMS: tt.at}, now)
			if reason != tt.want {
				t.Fatalf("motivo = %q, esperado %q", reason, tt.want)
			}
			if reason == "" && got.WatchedAt.UnixMilli() != tt.at {
				t.Errorf("data alterada: %v", got.WatchedAt)
			}
		})
	}
}

func TestKeyDistinguishesSeasonZeroFromAbsence(t *testing.T) {
	zero, one := 0, 1
	a := domain.WatchedItem{ContentID: "tt1", Season: &zero, Episode: &one}
	b := domain.WatchedItem{ContentID: "tt1", Episode: &one}
	if a.Key() == b.Key() {
		t.Fatal("chaves iguais")
	}
}
