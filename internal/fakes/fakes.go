// Package fakes provides HTTP servers that follow the documented contracts.
// They support tests only and prove nothing about the real services.
package fakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Synthetic identities used across tests.
const (
	Account  = "00000000-0000-4000-8000-000000000001"
	ProfileA = "00000000-0000-4000-8000-00000000000a"
	ProfileB = "00000000-0000-4000-8000-00000000000b"
	Password = "senha-ficticia"
)

// Row is a watched_items row.
type Row struct {
	Profile         int
	ID, Type        string
	Season, Episode *int
	WatchedAt       int64
}

// Int returns a pointer to v.
func Int(v int) *int { return &v }

// Movie and Ep build rows for profile 1.
func Movie(id string, at time.Time) Row {
	return Row{Profile: 1, ID: id, Type: "movie", WatchedAt: at.UnixMilli()}
}
func Ep(id string, s, e int, at time.Time) Row {
	return Row{Profile: 1, ID: id, Type: "series", Season: &s, Episode: &e, WatchedAt: at.UnixMilli()}
}

// Profile is a Nuvio profile.
type Profile struct {
	ID    string
	Index int
}

// Nuvio is a fake Nuvio backend.
type Nuvio struct {
	*httptest.Server
	mu         sync.Mutex
	rows       []Row
	cursor     int64
	generation int
	Calls      map[string]int
	Replaced   int // rows a write found already there
	Profiles   []Profile
	// SharesAddons fills uses_primary_addons by profile ID; absent is not told.
	SharesAddons map[string]bool
	// Hook may answer a request itself by returning true. It runs with the
	// server locked, so it may change Profiles, or call Drop.
	Hook func(w http.ResponseWriter, r *http.Request) bool
	// MaxRows caps pages like PostgREST does.
	MaxRows int
}

// NewNuvio starts the server.
func NewNuvio() *Nuvio {
	n := &Nuvio{Calls: map[string]int{}, MaxRows: 1000, Profiles: []Profile{{ProfileA, 1}, {ProfileB, 2}}}
	n.Server = httptest.NewServer(http.HandlerFunc(n.serve))
	return n
}

// Add appends rows and moves the cursor.
func (n *Nuvio) Add(rows ...Row) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rows = append(n.rows, rows...)
	n.cursor++
}

// Remove deletes every row with the given content ID.
func (n *Nuvio) Remove(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Drop(id)
}

// ClearHook removes the hook even if a dropped request is still being served.
func (n *Nuvio) ClearHook() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Hook = nil
}

// Drop is Remove for use inside Hook.
func (n *Nuvio) Drop(id string) {
	var keep []Row
	for _, r := range n.rows {
		if r.ID != id {
			keep = append(keep, r)
		}
	}
	n.rows = keep
	n.cursor++
}

// Expire invalidates every access token issued so far.
func (n *Nuvio) Expire() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.generation++
}

// Count returns how many times a path suffix was called.
func (n *Nuvio) Count(name string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.Calls[name]
}

func (n *Nuvio) serve(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if name == "token" {
		name = r.URL.Query().Get("grant_type")
	}
	n.Calls[name]++
	if n.Hook != nil && n.Hook(w, r) {
		return
	}
	if r.URL.Path == "/.well-known/nuvio" {
		reply(w, 200, map[string]any{"version": 1, "service": "nuvio", "backend_url": n.URL, "publishable_key": "chave-publica",
			"capabilities": map[string]bool{"email_password_auth": true}})
		return
	}
	if r.Header.Get("Apikey") != "chave-publica" {
		reply(w, 401, map[string]string{"message": "no apikey"})
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	access := fmt.Sprintf("acesso-%d", n.generation)
	switch name {
	case "password", "refresh_token":
		if name == "password" && in["password"] != Password || name == "refresh_token" && in["refresh_token"] != "renovacao" {
			reply(w, 400, map[string]any{"code": 400, "error_code": "invalid_credentials"})
			return
		}
		reply(w, 200, map[string]any{"access_token": access, "refresh_token": "renovacao", "expires_in": 7200, "user": map[string]string{"id": Account}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+access {
		reply(w, 401, map[string]string{"code": "PGRST301"})
		return
	}
	profile, _ := in["p_profile_id"].(float64)
	switch name {
	case "sync_pull_profiles":
		out := []map[string]any{}
		for _, p := range n.Profiles {
			row := map[string]any{"id": p.ID, "user_id": Account, "profile_index": p.Index, "name": "P"}
			if shares, told := n.SharesAddons[p.ID]; told {
				row["uses_primary_addons"] = shares
			}
			out = append(out, row)
		}
		reply(w, 200, out)
	case "sync_push_watched_items":
		n.push(int(profile), in["p_items"].([]any))
		w.WriteHeader(204)
	case "sync_get_watched_items_delta_cursor":
		reply(w, 200, n.cursor)
	case "sync_pull_watched_items":
		var mine []Row
		for _, row := range n.rows {
			if row.Profile == int(profile) {
				mine = append(mine, row)
			}
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].WatchedAt > mine[j].WatchedAt })
		size := int(in["p_page_size"].(float64))
		from := min((int(in["p_page"].(float64))-1)*size, len(mine))
		out := []map[string]any{}
		for _, row := range mine[from:min(from+min(size, n.MaxRows), len(mine))] {
			out = append(out, map[string]any{"id": "x", "user_id": Account, "profile_id": row.Profile, "content_id": row.ID, "content_type": row.Type,
				"title": "", "season": row.Season, "episode": row.Episode, "watched_at": row.WatchedAt, "created_at": "2026-01-01T00:00:00Z"})
		}
		reply(w, 200, out)
	default:
		reply(w, 404, map[string]string{"code": "PGRST202"})
	}
}

// push replaces rows that exist, as the real function does.
func (n *Nuvio) push(profile int, items []any) {
	num := func(v any) *int {
		if f, ok := v.(float64); ok {
			return Int(int(f))
		}
		return nil
	}
	same := func(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, raw := range items {
		m := raw.(map[string]any)
		row := Row{Profile: profile, ID: m["content_id"].(string), Type: m["content_type"].(string), Season: num(m["season"]), Episode: num(m["episode"]), WatchedAt: int64(m["watched_at"].(float64))}
		found := false
		for i, old := range n.rows {
			if old.Profile == row.Profile && old.ID == row.ID && same(old.Season, row.Season) && same(old.Episode, row.Episode) {
				n.rows[i], found = row, true
				n.Replaced++
			}
		}
		if !found {
			n.rows = append(n.rows, row)
		}
		n.cursor++
	}
}

// Rows returns a copy of every row.
func (n *Nuvio) Rows() []Row {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Row(nil), n.rows...)
}

// Show is a SIMKL catalog entry.
type Show struct {
	SimklID  int64
	Catalog  string // movies, tv, anime
	TMDB     string
	IMDB     string
	Kitsu    string
	Format   string             // anime_type
	Specials []int              // anime specials, by their own number
	TVDB     map[int][2]int     // anime number to TVDB number
	Episodes map[[2]int]*[2]int // SIMKL number to TMDB number
}

// Simkl is a fake SIMKL API for one account.
type Simkl struct {
	*httptest.Server
	mu      sync.Mutex
	Account int64
	Catalog map[string]Show   // "imdb:tt1" to entry
	Watched map[string]string // "id", or "id:s:e", to watched_at
	Writes  [][]string        // keys of each accepted history POST, repeats included
	// Scrobbles lists the accepted ones, as "action key percent".
	Scrobbles []string
	Calls     map[string]int
	Access    string
	Refresh   string
	Scope     string
	issued    int
	marks     int
	// Hook may answer a request itself by returning true. record applies a
	// history body as the server would.
	Hook func(w http.ResponseWriter, r *http.Request, record func()) bool
	// Ignore lists keys the server accepts but does not record.
	Ignore map[string]bool
	// Violations collects requests that break documented rules.
	Violations []string
}

// NewSimkl starts the server.
func NewSimkl(account int64) *Simkl {
	s := &Simkl{Account: account, Catalog: map[string]Show{}, Watched: map[string]string{}, Calls: map[string]int{}, Ignore: map[string]bool{},
		Access: "simkl_at_0", Refresh: "simkl_rt_0", Scope: "media:read media:write"}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// ClearHook removes the hook even if a dropped request is still being served.
func (s *Simkl) ClearHook() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Hook = nil
}

// Series builds a show with one season whose TMDB numbers match.
func Series(id int64, tmdb string, episodes int) Show {
	s := Show{SimklID: id, Catalog: "tv", TMDB: tmdb, Episodes: map[[2]int]*[2]int{}}
	for e := 1; e <= episodes; e++ {
		s.Episodes[[2]int{1, e}] = &[2]int{1, e}
	}
	return s
}

// Anime builds an anime title with flat numbering.
func Anime(id int64, kitsu string, episodes int) Show {
	s := Show{SimklID: id, Catalog: "anime", Kitsu: kitsu, Format: "tv", Episodes: map[[2]int]*[2]int{}}
	for e := 1; e <= episodes; e++ {
		s.Episodes[[2]int{1, e}] = nil
	}
	return s
}

// Count returns how many times a path was called.
func (s *Simkl) Count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Calls[path]
}

// Total returns how many requests arrived.
func (s *Simkl) Total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := 0
	for _, n := range s.Calls {
		t += n
	}
	return t
}

// Has reports whether a key is watched.
func (s *Simkl) Has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.Watched[key]
	return ok
}

func (s *Simkl) violate(format string, a ...any) {
	s.Violations = append(s.Violations, fmt.Sprintf(format, a...))
}

func (s *Simkl) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls[r.URL.Path]++
	oauth := strings.HasPrefix(r.URL.Path, "/oauth2/")
	q := r.URL.Query()
	if !oauth && (q.Get("client_id") == "" || q.Get("app-name") == "" || q.Get("app-version") == "") || r.UserAgent() == "" {
		s.violate("%s sem identificação do app", r.URL.Path)
	}
	raw := map[string]any{}
	var list []map[string]any
	if r.URL.Path == "/sync/watched" {
		_ = json.NewDecoder(r.Body).Decode(&list)
	} else if !oauth {
		_ = json.NewDecoder(r.Body).Decode(&raw)
	}
	if s.Hook != nil && s.Hook(w, r, func() { s.record(raw) }) {
		return
	}
	public := r.URL.Path == "/redirect" || strings.HasPrefix(r.URL.Path, "/tv/") || strings.HasPrefix(r.URL.Path, "/anime/")
	if public && r.Header.Get("Authorization") != "" {
		s.violate("%s com Authorization", r.URL.Path)
	}
	if !public && !oauth && r.Header.Get("Authorization") != "Bearer "+s.Access {
		reply(w, 401, map[string]any{"error": "invalid_token", "code": 401})
		return
	}
	switch {
	case r.URL.Path == "/oauth2/device":
		reply(w, 200, map[string]any{"device_code": "codigo", "user_code": "ABCD-EFGH", "verification_uri": "https://simkl.com/pin", "expires_in": 900, "interval": 5})
	case r.URL.Path == "/oauth2/token":
		_ = r.ParseForm()
		if r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") != s.Refresh {
			reply(w, 400, map[string]string{"error": "invalid_grant"})
			return
		}
		s.issued++
		s.Access = "simkl_at_" + strconv.Itoa(s.issued) // the previous one stops working
		reply(w, 200, map[string]any{"access_token": s.Access, "refresh_token": s.Refresh, "expires_in": 604800, "scope": s.Scope, "token_type": "Bearer"})
	case r.URL.Path == "/users/settings":
		reply(w, 200, map[string]any{"account": map[string]any{"id": s.Account, "type": "free"}})
	case r.URL.Path == "/redirect":
		loc := "https://simkl.com/search/"
		for _, p := range []string{"imdb", "tmdb", "tvdb", "simkl", "kitsu"} {
			if show, ok := s.Catalog[p+":"+q.Get(p)]; ok {
				loc = fmt.Sprintf("https://simkl.com/%s/%d/slug", show.Catalog, show.SimklID)
			}
		}
		w.Header().Set("Location", loc)
		w.WriteHeader(301)
	case strings.HasPrefix(r.URL.Path, "/tv/episodes/"):
		out := []map[string]any{}
		for ref, tmdb := range s.byID(r.URL.Path[len("/tv/episodes/"):]).Episodes {
			ep := map[string]any{"season": ref[0], "episode": ref[1], "type": "episode", "tmdb": nil}
			if tmdb != nil {
				ep["tmdb"] = map[string]int{"season": tmdb[0], "episode": tmdb[1]}
			}
			out = append(out, ep)
		}
		reply(w, 200, out)
	case strings.HasPrefix(r.URL.Path, "/tv/"):
		reply(w, 200, map[string]any{"ids": map[string]any{"simkl": 1, "tmdb": s.byID(r.URL.Path[len("/tv/"):]).TMDB, "imdb": s.byID(r.URL.Path[len("/tv/"):]).IMDB}})
	case strings.HasPrefix(r.URL.Path, "/anime/episodes/"):
		sh := s.byID(r.URL.Path[len("/anime/episodes/"):])
		out := []map[string]any{}
		for ref, tmdb := range sh.Episodes {
			ep := map[string]any{"episode": ref[1], "type": "episode", "tmdb": nil} // no season
			if tmdb != nil {
				ep["tmdb"] = map[string]int{"season": tmdb[0], "episode": tmdb[1]}
			}
			if tvdb, ok := sh.TVDB[ref[1]]; ok {
				ep["tvdb"] = map[string]int{"season": tvdb[0], "episode": tvdb[1]}
			}
			out = append(out, ep)
		}
		for _, n := range sh.Specials {
			out = append(out, map[string]any{"season": 0, "episode": n, "type": "special", "tmdb": map[string]int{"season": 1, "episode": n}, "tvdb": map[string]int{"season": 1, "episode": n}})
		}
		reply(w, 200, out)
	case strings.HasPrefix(r.URL.Path, "/anime/"):
		sh := s.byID(r.URL.Path[len("/anime/"):])
		reply(w, 200, map[string]any{"type": "anime", "anime_type": sh.Format, "ids": map[string]any{"simkl": sh.SimklID, "kitsu": sh.Kitsu, "imdb": sh.IMDB}})
	case r.URL.Path == "/sync/watched":
		reply(w, 200, s.lookup(list))
	case r.URL.Path == "/sync/activities":
		reply(w, 200, map[string]any{"all": s.activity()})
	case r.URL.Path == "/sync/all-items":
		if q.Get("date_from") == "" || q.Get("extended") != "full" {
			s.violate("biblioteca inteira pedida em um ciclo")
		}
		reply(w, 200, s.changes())
	case strings.HasPrefix(r.URL.Path, "/scrobble/"):
		s.scrobble(w, r.URL.Path[len("/scrobble/"):], raw)
	case r.URL.Path == "/sync/history":
		s.record(raw)
		reply(w, 201, map[string]any{"added": map[string]int{}, "not_found": map[string]any{}})
	default:
		reply(w, 404, map[string]any{"error": "id_err", "code": 404})
	}
}

func (s *Simkl) scrobble(w http.ResponseWriter, action string, body map[string]any) {
	key, titles := "", 0
	for _, kind := range []string{"movie", "show", "anime"} {
		t, ok := body[kind].(map[string]any)
		if !ok {
			continue
		}
		titles++
		key = strconv.FormatInt(int64(t["ids"].(map[string]any)["simkl"].(float64)), 10)
		ep, _ := body["episode"].(map[string]any)
		if (ep == nil) != (kind == "movie") {
			s.violate("scrobble de %s com episódio %v", kind, ep)
		}
		if ep != nil {
			key += fmt.Sprintf(":%v:%v", ep["season"], ep["number"])
		}
	}
	p, ok := body["progress"].(float64)
	if titles != 1 || !ok || p != float64(int(p)) || p < 0 || p > 100 {
		s.violate("scrobble malformado: %v", body)
		reply(w, 400, map[string]any{"error": "empty_field", "code": 400})
		return
	}
	s.Scrobbles = append(s.Scrobbles, fmt.Sprintf("%s %s %v", action, key, p))
	if action == "stop" {
		action = "pause"
		if p >= 80 {
			action = "scrobble"
			if _, dup := s.Watched[key]; !dup {
				s.Watched[key] = time.Now().UTC().Format(time.RFC3339)
			}
		}
	}
	reply(w, 201, map[string]any{"id": 0, "action": action, "progress": p})
}

// Mark makes something watched as a person would on the site. key is "id" or
// "id:s:e"; every mark moves the last activity.
func (s *Simkl) Mark(key string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Watched[key] = at.UTC().Format(time.RFC3339)
	s.marks++
}

func (s *Simkl) activity() string {
	return time.Date(2026, 1, 1, 0, 0, s.marks, 0, time.UTC).Format(time.RFC3339)
}

// changes lists everything watched: more than a real delta would, which a
// client has to tolerate.
func (s *Simkl) changes() map[string]any {
	out := map[string][]map[string]any{}
	done := map[int64]bool{}
	for _, sh := range s.Catalog {
		if done[sh.SimklID] {
			continue
		}
		done[sh.SimklID] = true
		id := strconv.FormatInt(sh.SimklID, 10)
		ids := map[string]any{"simkl": sh.SimklID, "slug": "x"}
		for name, v := range map[string]string{"tmdb": sh.TMDB, "imdb": sh.IMDB, "kitsu": sh.Kitsu} {
			if v != "" {
				ids[name] = v
			}
		}
		for other, same := range s.Catalog {
			if same.SimklID == sh.SimklID {
				provider, ext, _ := strings.Cut(other, ":")
				ids[provider] = ext
			}
		}
		title := map[string]any{"title": "T" + id, "ids": ids}
		if sh.Catalog == "movies" {
			if at, ok := s.Watched[id]; ok {
				out["movies"] = append(out["movies"], map[string]any{"status": "completed", "last_watched_at": at, "movie": title})
			}
			continue
		}
		seasons := map[int][]map[string]any{}
		for key, at := range s.Watched {
			var show int64
			var se, ep int
			if n, _ := fmt.Sscanf(key, "%d:%d:%d", &show, &se, &ep); n == 3 && show == sh.SimklID {
				seasons[se] = append(seasons[se], map[string]any{"number": ep, "watched_at": at})
			}
		}
		list := []map[string]any{}
		for n, eps := range seasons {
			list = append(list, map[string]any{"number": n, "episodes": eps})
		}
		key := "shows"
		if sh.Catalog == "anime" {
			key = "anime"
		}
		out[key] = append(out[key], map[string]any{"status": "watching", "last_watched_at": nil, "show": title, "seasons": list})
	}
	res := map[string]any{}
	for k, v := range out {
		res[k] = v
	}
	return res
}

// Scrobbled returns a copy of Scrobbles.
func (s *Simkl) Scrobbled() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Scrobbles...)
}

func (s *Simkl) byID(id string) Show {
	for _, sh := range s.Catalog {
		if strconv.FormatInt(sh.SimklID, 10) == id {
			return sh
		}
	}
	return Show{}
}

func (s *Simkl) lookup(items []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, it := range items {
		id := strconv.FormatInt(int64(it["ids"].(map[string]any)["simkl"].(float64)), 10)
		sh := s.byID(id)
		if sh.SimklID == 0 {
			out = append(out, map[string]any{"result": "not_found"})
			continue
		}
		row := map[string]any{"result": false, "simkl": sh.SimklID, "list": nil, "last_watched_at": nil}
		if at, ok := s.Watched[id]; ok {
			row["result"], row["list"], row["last_watched_at"] = true, "completed", at
		}
		if sh.Catalog != "movies" {
			seasons := map[int][]map[string]any{}
			for ref := range sh.Episodes {
				_, seen := s.Watched[fmt.Sprintf("%s:%d:%d", id, ref[0], ref[1])]
				if seen {
					row["result"], row["list"] = true, "watching"
				}
				seasons[ref[0]] = append(seasons[ref[0]], map[string]any{"number": ref[1], "watched": seen, "aired": true})
			}
			list := []map[string]any{}
			for n, eps := range seasons {
				list = append(list, map[string]any{"number": n, "episodes": eps})
			}
			row["seasons"] = list
		}
		out = append(out, row)
	}
	return out
}

func (s *Simkl) record(body map[string]any) {
	var keys []string
	add := func(key string, at any) {
		date, _ := at.(string)
		if date == "" {
			s.violate("%s sem watched_at", key)
		}
		keys = append(keys, key)
		if _, dup := s.Watched[key]; !dup && !s.Ignore[key] {
			s.Watched[key] = date
		}
	}
	list := func(v any) []map[string]any {
		var out []map[string]any
		raw, _ := v.([]any)
		for _, x := range raw {
			out = append(out, x.(map[string]any))
		}
		return out
	}
	id := func(m map[string]any) string {
		return strconv.FormatInt(int64(m["ids"].(map[string]any)["simkl"].(float64)), 10)
	}
	for _, m := range list(body["movies"]) {
		add(id(m), m["watched_at"])
	}
	for _, sh := range list(body["shows"]) {
		if len(list(sh["seasons"])) == 0 {
			s.violate("série %s sem temporadas marcaria tudo", id(sh))
		}
		for _, se := range list(sh["seasons"]) {
			if len(list(se["episodes"])) == 0 {
				s.violate("temporada sem episódios marcaria tudo")
			}
			for _, ep := range list(se["episodes"]) {
				add(fmt.Sprintf("%s:%v:%v", id(sh), se["number"], ep["number"]), ep["watched_at"])
			}
		}
	}
	for _, a := range list(body["anime"]) {
		if a["seasons"] != nil || a["use_tvdb_anime_seasons"] != nil {
			s.violate("anime com temporada")
		}
		if len(list(a["episodes"])) == 0 {
			s.violate("anime %s sem episódios marcaria tudo", id(a))
		}
		for _, ep := range list(a["episodes"]) {
			add(fmt.Sprintf("%s:1:%v", id(a), ep["number"]), ep["watched_at"])
		}
	}
	s.Writes = append(s.Writes, keys)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
