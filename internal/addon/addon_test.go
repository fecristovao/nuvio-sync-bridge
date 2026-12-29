package addon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const secret = "segredo-ficticio-com-mais-de-32-caracteres"

func TestAddon(t *testing.T) {
	var got []Event
	a, b := Key(secret, "perfil-a"), Key(secret, "perfil-b")
	h := Handler("1.2.3", map[string]string{a: "sala", b: "quarto"}, func(e Event) { got = append(got, e) })
	call := func(method, target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		r.Header.Set("User-Agent", "NuvioTV/1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := call("GET", Path(secret, "perfil-a"))
	var m struct {
		ID, Name, Version string
		Types             []string
		Catalogs          []any
		Resources         []struct {
			Name  string
			Types []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Code != 200 || m.ID == "" || m.Version != "1.2.3" || !strings.Contains(m.Name, "sala") ||
		m.Catalogs == nil || len(m.Resources) != 1 || m.Resources[0].Name != "player" || len(m.Resources[0].Types) == 0 {
		t.Fatalf("%v %d %s", err, w.Code, w.Body)
	}

	// Exactly as buildAddonEventUrl encodes it in both apps.
	if w := call("GET", "/"+b+"/player/series/tt0000001%3A2%3A3/action=pause&currentTime=600000&duration=2400000.json"); w.Code != 200 || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want := Event{Binding: "quarto", Action: "pause", Type: "series", ID: "tt0000001:2:3", Position: 10 * time.Minute, Duration: 40 * time.Minute, Device: "NuvioTV/1"}
	if len(got) != 1 || got[0] != want || got[0].Percent() != 25 {
		t.Fatalf("%+v", got)
	}

	const ok = "action=start&currentTime=0&duration=0.json"
	for target, code := range map[string]int{
		"/": 404, "/manifest.json": 404, "/" + strings.Repeat("0", 64) + "/manifest.json": 404, "/" + a: 404, "/" + a + "/stream/movie/tt1.json": 404,
		"/" + a[:63] + "/player/movie/tt1/" + ok:                                            404,
		"/" + a + "/player/movie/tt1/action=play&currentTime=0&duration=0.json":             400,
		"/" + a + "/player/movie/tt1/action=stop&currentTime=-1&duration=0.json":            400,
		"/" + a + "/player/movie/tt1/action=stop&currentTime=0.json":                        400,
		"/" + a + "/player/movie/tt1/action=stop&currentTime=0&duration=9999999999999.json": 400,
		"/" + a + "/player/movie/tt1/action=stop&currentTime=0&duration=0":                  400,
		"/" + a + "/player/movie//" + ok:                                                    400,
		"/" + a + "/player/movie/" + strings.Repeat("x", 300) + "/" + ok:                    400,
	} {
		if w := call("GET", target); w.Code != code {
			t.Errorf("%.90s: %d, esperado %d", target, w.Code, code)
		}
	}
	if call("POST", "/"+a+"/player/movie/tt1/"+ok).Code != 404 || call("HEAD", "/"+a+"/player/movie/tt1/"+ok).Code != 200 {
		t.Error("método")
	}
	if len(got) != 1 {
		t.Fatalf("evento inválido recebido: %+v", got)
	}
	if call("GET", "/"+a+"/player/movie/tt1/"+ok).Code != http.StatusOK || got[1].Percent() != -1 {
		t.Fatalf("%+v", got)
	}
}

func TestKeys(t *testing.T) {
	if Key(secret, "a") == Key(secret, "b") || Key(secret, "a") == Key(secret+"x", "a") || Key(secret, "a") != Key(secret, "a") {
		t.Fatal("chaves")
	}
	if CheckSecret("curto") == nil || CheckSecret("") == nil || CheckSecret(strings.Repeat("a", 40)) == nil || CheckSecret(secret) != nil {
		t.Fatal("segredo")
	}
}
