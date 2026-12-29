// Package addon receives the playback events the Nuvio apps send to installed
// addons (ADR-0015). It only reports them: nothing here reaches SIMKL.
package addon

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Event is one playback action reported by an app. The apps do not say which
// profile or device it came from.
type Event struct {
	Binding            string
	Action             string // start, pause or stop
	Type, ID           string
	Position, Duration time.Duration
	Device             string // User-Agent, unverified
}

// Percent is how much was played, or -1 when the duration is unknown.
func (e Event) Percent() float64 {
	if e.Duration <= 0 {
		return -1
	}
	return min(100, float64(e.Position)*100/float64(e.Duration))
}

// MinSecret is the shortest secret accepted: the address is the only protection.
const MinSecret = 32

// CheckSecret refuses secrets that could be guessed.
func CheckSecret(s string) error {
	if len(s) < MinSecret || strings.Count(s, s[:1]) == len(s) {
		return errors.New("use pelo menos 32 caracteres aleatórios")
	}
	return nil
}

// Key is the secret part of a binding's address. Changing the secret revokes
// every address at once.
func Key(secret, bindingID string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("addon:" + bindingID))
	return hex.EncodeToString(m.Sum(nil))
}

// Path is where the binding's addon is installed from.
func Path(secret, bindingID string) string { return "/" + Key(secret, bindingID) + "/manifest.json" }

// Handler answers the addon protocol. keys maps each Key to its binding's name.
// Anything unknown gets the same 404, so probing reveals nothing.
func Handler(version string, keys map[string]string, receive func(Event)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		// The IDs carry escaped separators, so split before unescaping.
		parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
		binding := ""
		for key, name := range keys {
			if subtle.ConstantTimeCompare([]byte(key), []byte(parts[0])) == 1 {
				binding = name
			}
		}
		if binding == "" {
			http.NotFound(w, r)
			return
		}
		h.Set("Access-Control-Allow-Origin", "*")
		switch {
		case len(parts) == 2 && parts[1] == "manifest.json":
			reply(w, manifest(version, binding))
		case len(parts) == 5 && parts[1] == "player":
			e, err := parse(parts[2], parts[3], parts[4])
			if err != nil {
				http.Error(w, "evento inválido", http.StatusBadRequest)
				return
			}
			if r.Method == http.MethodGet {
				e.Binding, e.Device = binding, clip(r.UserAgent())
				receive(e)
			}
			reply(w, struct{}{})
		default:
			http.NotFound(w, r)
		}
	})
}

func manifest(version, binding string) any {
	types := []string{"movie", "series", "anime"}
	return map[string]any{
		"id":          "io.github.fecristovao.nuvio-sync-bridge",
		"version":     version,
		"name":        "Nuvio Sync Bridge (" + binding + ")",
		"description": "Recebe os avisos de play, pausa e fim deste perfil.",
		"types":       types,
		"catalogs":    []string{},
		"resources":   []any{map[string]any{"name": "player", "types": types}},
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v) // the app may have left
}

// parse reads /player/{type}/{id}/action=..&currentTime=..&duration=...json.
func parse(rawType, rawID, extra string) (Event, error) {
	var e Event
	var err error
	if e.Type, err = url.PathUnescape(rawType); err != nil {
		return e, err
	}
	if e.ID, err = url.PathUnescape(rawID); err != nil {
		return e, err
	}
	extra, ok := strings.CutSuffix(extra, ".json")
	q, err := url.ParseQuery(extra)
	if err != nil || !ok || e.Type == "" || len(e.Type) > 32 || e.ID == "" || len(e.ID) > 256 {
		return e, errors.New("addon: evento inválido")
	}
	switch e.Action = q.Get("action"); e.Action {
	case "start", "pause", "stop":
	default:
		return e, errors.New("addon: ação desconhecida")
	}
	if e.Position, err = millis(q.Get("currentTime")); err != nil {
		return e, err
	}
	e.Duration, err = millis(q.Get("duration"))
	return e, err
}

func millis(s string) (time.Duration, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n > (7*24*time.Hour).Milliseconds() {
		return 0, errors.New("addon: tempo inválido")
	}
	return time.Duration(n) * time.Millisecond, nil
}

func clip(s string) string {
	if len(s) > 120 {
		s = strings.ToValidUTF8(s[:120], "")
	}
	return s
}
