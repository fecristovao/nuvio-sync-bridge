package sync

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
)

func isCall(r *http.Request, name string) bool { return strings.HasSuffix(r.URL.Path, "/"+name) }

// Findings 3.1: what the user unmarked must never be written.

func TestUnmarkedBaselineIsNotBackfilled(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at))
	if _, err := w.engine(config.FutureOnly).CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.n.Remove("tt0000001")
	w.cycle(w.engine(config.Backfill), apply)
	if w.s.Has("101") || !w.s.Has("102") {
		t.Fatalf("%v", w.s.Watched)
	}
}

func TestBaselineSurvivesATemporarilyEmptyHistory(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	e := w.engine(config.FutureOnly)
	if _, err := e.CreateBaseline(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.n.Remove("tt0000001")
	w.cycle(e, apply)
	w.n.Add(fakes.Movie("tt0000001", at)) // same date: the old row is back
	if w.cycle(e, apply); w.s.Has("101") {
		t.Fatal("a baseline voltou como item novo")
	}
	w.n.Remove("tt0000001")
	w.cycle(e, apply)
	w.n.Add(fakes.Movie("tt0000001", at.Add(time.Hour))) // marked again by the user
	if w.cycle(e, apply); !w.s.Has("101") {
		t.Fatal("nova marcação ignorada")
	}
}

func TestItemUnmarkedDuringTheCycleIsNotWritten(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at))
	w.s.Hook = func(_ http.ResponseWriter, r *http.Request, _ func()) bool {
		if r.URL.Path == "/sync/watched" { // just before the write
			w.n.Remove("tt0000001")
			w.s.Hook = nil
		}
		return false
	}
	e := w.engine(config.Backfill)
	if rep := w.cycle(e, apply); len(w.s.Writes) != 0 || rep.Deferred != 1 {
		t.Fatalf("%+v %v", rep, w.s.Writes)
	}
	if rep := w.cycle(e, apply); !rep.Unchanged {
		t.Fatalf("%+v", rep)
	}
}

// Finding 3.2: a failed preview must be repeated.

func TestLoopedPreviewRetriesAfterFailure(t *testing.T) {
	fail := func(status int, body string) func(http.ResponseWriter) {
		return func(rw http.ResponseWriter) { rw.WriteHeader(status); _, _ = rw.Write([]byte(body)) }
	}
	for name, tt := range map[string]struct {
		path  string // SIMKL path, or a Nuvio RPC when it has no slash
		reply func(http.ResponseWriter)
	}{
		"conexão perdida":   {"/sync/watched", func(http.ResponseWriter) { panic(http.ErrAbortHandler) }},
		"429":               {"/sync/watched", fail(429, `{"error":"rate_limit","code":429}`)},
		"cota":              {"/users/settings", fail(429, `{"error":"user_limit_exceeded","code":429}`)},
		"5xx":               {"/redirect", fail(503, "")},
		"credencial SIMKL":  {"/users/settings", fail(401, `{"error":"invalid_token"}`)},
		"formato inválido":  {"/sync/watched", fail(200, `{`)},
		"Nuvio 5xx":         {"sync_pull_watched_items", fail(500, "")},
		"Nuvio desconectou": {"sync_pull_watched_items", func(http.ResponseWriter) { panic(http.ErrAbortHandler) }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.n.Add(fakes.Movie("tt0000001", at))
			w.s.Hook = func(rw http.ResponseWriter, r *http.Request, _ func()) bool {
				if r.URL.Path == tt.path {
					tt.reply(rw)
					return true
				}
				return false
			}
			w.n.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
				if isCall(r, tt.path) {
					tt.reply(rw)
					return true
				}
				return false
			}
			e, loop := w.engine(config.Preview), Options{Loop: true}
			if _, err := e.Cycle(ctx, loop); err == nil {
				t.Fatal("falha ignorada")
			}
			w.s.ClearHook()
			w.n.ClearHook()
			if rep := w.cycle(e, loop); len(rep.Planned) != 1 {
				t.Fatalf("não tentou de novo: %+v", rep)
			}
			if rep := w.cycle(e, loop); !rep.Unchanged {
				t.Fatal("sucesso não foi lembrado")
			}
		})
	}
}

func TestLoopedPreviewContinuesDeferredLookups(t *testing.T) {
	w := newWorld(t)
	for i := range newTitles + 3 {
		id := "tt00004" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		w.s.Catalog["imdb:"+id] = fakes.Show{SimklID: int64(400 + i), Catalog: "movies"}
		w.n.Add(fakes.Movie(id, at))
	}
	e, loop := w.engine(config.Preview), Options{Loop: true}
	w.cycle(e, loop)
	if rep := w.cycle(e, loop); len(rep.Planned) != newTitles+3 {
		t.Fatalf("%+v", rep)
	}
	if rep := w.cycle(e, loop); !rep.Unchanged {
		t.Fatal("continua consultando o SIMKL")
	}
}

// Finding 3.3: a profile never feeds another profile's SIMKL account.

func TestProfileChangedWhileReading(t *testing.T) {
	changes := map[string][]fakes.Profile{
		"recriado":        {{ID: "00000000-0000-4000-8000-0000000000ff", Index: 1}, {ID: fakes.ProfileB, Index: 2}},
		"excluído":        {{ID: fakes.ProfileB, Index: 2}},
		"trocados":        {{ID: fakes.ProfileB, Index: 1}, {ID: fakes.ProfileA, Index: 2}},
		"índice repetido": {{ID: fakes.ProfileA, Index: 1}, {ID: fakes.ProfileB, Index: 1}},
		"UUID repetido":   {{ID: fakes.ProfileA, Index: 1}, {ID: fakes.ProfileA, Index: 2}},
	}
	for name, after := range changes {
		for _, moment := range []string{"antes", "leitura", "escrita"} {
			t.Run(name+"/"+moment, func(t *testing.T) {
				w := newWorld(t)
				w.n.Add(fakes.Movie("tt0000001", at))
				switch moment {
				case "antes":
					w.n.Profiles = after
				case "leitura":
					w.n.Hook = func(_ http.ResponseWriter, r *http.Request) bool {
						if isCall(r, "sync_pull_watched_items") {
							w.n.Profiles = after
						}
						return false
					}
				case "escrita":
					w.s.Hook = func(_ http.ResponseWriter, r *http.Request, _ func()) bool {
						if r.URL.Path == "/sync/watched" {
							w.n.Profiles = after
						}
						return false
					}
				}
				e := w.engine(config.Backfill)
				if _, err := e.Cycle(ctx, apply); err == nil {
					t.Error("identidade ambígua aceita")
				}
				if len(w.s.Writes) != 0 {
					t.Error("gravou na conta vinculada a outro perfil")
				}
				if items, _ := w.st.Items(ctx, e.Binding.ID()); moment != "escrita" && len(items) != 0 {
					t.Error("persistiu histórico de identidade incerta")
				}
				if moment == "leitura" {
					w.n.Profiles = []fakes.Profile{{ID: fakes.ProfileA, Index: 1}}
					if _, err := e.CreateBaseline(ctx, false); err == nil {
						t.Error("baseline criada com identidade incerta")
					}
				}
			})
		}
	}
}

func TestBindingsAreIndependent(t *testing.T) {
	w := newWorld(t)
	other := fakes.Movie("tt0000001", at)
	other.Profile = 2
	third := fakes.Movie("tt0000002", at)
	third.Profile = 3 // a profile with no binding
	w.n.Profiles = append(w.n.Profiles, fakes.Profile{ID: "00000000-0000-4000-8000-00000000000c", Index: 3})
	w.n.Add(fakes.Movie("tt0000001", at), other, third)

	a, b := w.engine(config.Backfill), w.engine(config.Backfill)
	b.Binding.NuvioProfileIndex, b.Binding.NuvioProfileUUID, b.Binding.SimklAccountID = 2, fakes.ProfileB, 8
	b.Dest = w.app.Account(8, w.st, b.Owner) // never authorized
	if _, err := b.Cycle(ctx, apply); !errors.Is(err, domain.ErrTokenMissing) {
		t.Fatalf("usou a credencial de outra associação: %v", err)
	}
	w.cycle(a, apply)
	ia, _ := w.st.Items(ctx, a.Binding.ID())
	ib, _ := w.st.Items(ctx, b.Binding.ID())
	if ia["tt0000001|-|-"].State != "synced" || ib["tt0000001|-|-"].State != "pending" || len(ia) != 1 || len(ib) != 1 {
		t.Fatalf("a=%+v b=%+v", ia, ib)
	}
	if w.s.Has("102") {
		t.Fatal("perfil sem vínculo foi sincronizado")
	}
}

// Finding 3.4: numbers are written only when confirmed.

func TestEpisodeWithoutTMDBLinkIsHeld(t *testing.T) {
	w := newWorld(t)
	w.s.Catalog["imdb:tt0000010"].Episodes[[2]int{1, 2}] = nil
	w.n.Add(fakes.Ep("tt0000010", 1, 2, at), fakes.Ep("tt0000010", 1, 3, at))
	rep := w.cycle(w.engine(config.Backfill), apply)
	if w.s.Has("110:1:2") || !w.s.Has("110:1:3") || rep.Held["numbering_unverified"] != 1 {
		t.Fatalf("%+v %v", rep, w.s.Watched)
	}
}

func TestShowWithAnotherIMDbIDIsHeld(t *testing.T) {
	w := newWorld(t)
	show := fakes.Series(130, "3000", 3)
	show.IMDB = "tt0000031"
	w.s.Catalog["imdb:tt0000030"] = show // redirects to a show that says it is tt0000031
	w.n.Add(fakes.Ep("tt0000030", 1, 1, at))
	if rep := w.cycle(w.engine(config.Backfill), apply); rep.Held[domain.ReasonIDMismatch] != 1 || len(w.s.Writes) != 0 {
		t.Fatalf("%+v", rep)
	}
}

func TestOneBrokenTitleDoesNotBlockTheRest(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Ep("tt0000010", 1, 1, at.Add(time.Hour)), fakes.Movie("tt0000001", at))
	w.s.Hook = func(rw http.ResponseWriter, r *http.Request, _ func()) bool {
		if r.URL.Path == "/tv/episodes/110" {
			_, _ = rw.Write([]byte(`{"formato":"inesperado"}`))
			return true
		}
		return false
	}
	if rep := w.cycle(w.engine(config.Backfill), apply); rep.Written != 1 || rep.Held["catalog_error"] != 1 {
		t.Fatalf("%+v", rep)
	}
}

// Finding 3.5: with storage failing for good, nothing is sent twice.

type readOnlyStore struct{ Store }

func (readOnlyStore) MarkSynced(_ context.Context, _ string, keys []string) error {
	if len(keys) > 0 {
		return errors.New("database or disk is full")
	}
	return nil
}

func TestPersistentStorageFailureDoesNotRepeatWrites(t *testing.T) {
	w := newWorld(t)
	w.n.Add(fakes.Movie("tt0000001", at), fakes.Movie("tt0000002", at))
	e := w.engine(config.Backfill)
	e.Store = readOnlyStore{w.st}
	for range 4 {
		if _, err := e.Cycle(ctx, apply); err == nil {
			t.Fatal("falha de armazenamento ignorada")
		}
	}
	if len(w.s.Writes) != 1 {
		t.Fatalf("%d envios", len(w.s.Writes))
	}
	e.Store = w.st
	if rep := w.cycle(e, apply); rep.AlreadyWatched != 2 || len(w.s.Writes) != 1 {
		t.Fatalf("%+v", rep)
	}
}
