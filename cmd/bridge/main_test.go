package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
	"github.com/fecristovao/nuvio-sync-bridge/internal/sync"
)

type rig struct {
	t   *testing.T
	n   *fakes.Nuvio
	s   *fakes.Simkl
	env map[string]string
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, n: fakes.NewNuvio(), s: fakes.NewSimkl(7)}
	t.Cleanup(r.n.Close)
	t.Cleanup(r.s.Close)
	r.s.Catalog["imdb:tt0000001"] = fakes.Show{SimklID: 101, Catalog: "movies"}
	r.n.Add(fakes.Movie("tt0000001", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)))
	dir := t.TempDir()
	r.env = map[string]string{
		"NUVIO_BASE_URL": r.n.URL, "NUVIO_EMAIL": "pessoa@example.com", "NUVIO_PASSWORD": fakes.Password,
		"SIMKL_BASE_URL": r.s.URL, "SIMKL_CLIENT_ID": "cliente", "DATA_DIR": dir,
		"BRIDGE_BINDINGS": fmt.Sprintf(`[{"name":"a","nuvio_account_id":%q,"nuvio_profile_index":1,"nuvio_profile_uuid":%q,"simkl_account_id":7}]`, fakes.Account, fakes.ProfileA),
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveToken(context.Background(), 7, domain.Token{Access: r.s.Access, Refresh: r.s.Refresh, ExpiresAt: time.Now().Add(6 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return r
}

// run executes a command and fails if any credential reaches the output.
func (r *rig) run(args ...string) (string, error) {
	r.t.Helper()
	var out bytes.Buffer
	err := dispatch(context.Background(), args, func(k string) string { return r.env[k] }, &out, &out)
	all := out.String() + fmt.Sprint(err)
	for _, secret := range []string{fakes.Password, "pessoa@example.com", "simkl_at_", "simkl_rt_", "acesso-", "chave-publica"} {
		if strings.Contains(all, secret) {
			r.t.Errorf("%v expõe %q:\n%s", args, secret, all)
		}
	}
	return out.String(), err
}

func TestReadOnlyCommandsNeverWrite(t *testing.T) {
	r := newRig(t)
	for _, args := range [][]string{{"doctor"}, {"profiles"}, {"status"}, {"inspect-history", "--profile", "1"}, {"sync"}} {
		if out, err := r.run(args...); err != nil {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if r.s.Count("/sync/history") != 0 {
		t.Fatal("comando de leitura gravou no SIMKL")
	}
	if out, err := r.run("sync", "--apply"); err == nil {
		t.Fatalf("preview gravou: %s", out)
	}
}

func TestEndToEndAgainstFakes(t *testing.T) {
	r := newRig(t)
	r.env["SYNC_MODE"], r.env["SYNC_BACKFILL_AUTHORIZED"] = "backfill", "true"
	out, err := r.run("sync", "--apply", "--only", "tt0000001|-|-")
	if err != nil || !strings.Contains(out, "gravados e confirmados: 1") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = r.run("sync", "--apply"); err != nil || len(r.s.Writes) != 1 {
		t.Fatalf("repetição gravou de novo: %v\n%s", err, out)
	}
	r.env["SYNC_MODE"] = "future-only"
	if _, err = r.run("doctor"); err == nil {
		t.Fatal("doctor ignorou baseline ausente")
	}
	if out, err = r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = r.run("doctor"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestDoctorReportsFailures(t *testing.T) {
	r := newRig(t)
	r.env["NUVIO_PASSWORD"], r.s.Account = "errada", 8
	out, err := r.run("doctor")
	if err == nil || strings.Count(out, "FALHA") != 2 {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestUsageErrors(t *testing.T) {
	r := newRig(t)
	for _, args := range [][]string{{}, {"apagar"}, {"sync", "sobra"}, {"inspect-history"}, {"sync", "--binding", "x"},
		{"sync", "--apply", "--create-baseline"}, {"sync", "--replace-baseline"}, {"healthcheck"}} {
		if _, err := r.run(args...); err == nil {
			t.Errorf("%v: esperado erro", args)
		}
	}
}

func TestDoctorReadsHistoryNotOnlyTheCursor(t *testing.T) {
	r := newRig(t)
	r.n.Hook = func(w http.ResponseWriter, req *http.Request) bool {
		if strings.HasSuffix(req.URL.Path, "/sync_pull_watched_items") {
			w.WriteHeader(403)
			return true
		}
		return false
	}
	if out, err := r.run("doctor"); err == nil || !strings.Contains(out, "FALHA  a: leitura completa do histórico Nuvio") {
		t.Fatalf("%v\n%s", err, out)
	}
	r.n.Hook = nil
	r.s.Hook = func(w http.ResponseWriter, req *http.Request, _ func()) bool {
		if req.URL.Path == "/sync/watched" {
			w.WriteHeader(403)
			return true
		}
		return false
	}
	if out, err := r.run("doctor"); err == nil || !strings.Contains(out, "FALHA  a: consulta ao histórico SIMKL") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestStatusSeparatesIntegrations(t *testing.T) {
	r := newRig(t)
	r.env["SYNC_MODE"], r.env["SYNC_BACKFILL_AUTHORIZED"] = "backfill", "true"
	expect := func(parts ...string) {
		t.Helper()
		out, err := r.run("status")
		for _, p := range parts {
			if err != nil || !strings.Contains(out, p) {
				t.Fatalf("falta %q (%v):\n%s", p, err, out)
			}
		}
	}
	expect("worker sem heartbeat", "Nuvio respondeu: nunca", "última sincronização completa: nunca")
	r.s.Hook = func(w http.ResponseWriter, _ *http.Request, _ func()) bool { w.WriteHeader(403); return true }
	if _, err := r.run("sync", "--apply"); err == nil {
		t.Fatal("esperada falha do SIMKL")
	}
	expect("Nuvio respondeu: 20", "SIMKL respondeu: nunca", "última sincronização completa: nunca", "FALHA no último ciclo")
	r.s.Hook = nil
	if out, err := r.run("sync", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	expect("SIMKL respondeu: 20", "última sincronização completa: 20", "synced: 1")
	if out, _ := r.run("status"); strings.Contains(out, "FALHA") {
		t.Fatalf("falha antiga ainda exibida:\n%s", out)
	}
}

func TestStatusListsPendingItems(t *testing.T) {
	r := newRig(t)
	r.n.Add(fakes.Ep("mal:1", 1, 1, time.Now()))
	r.env["SYNC_MODE"], r.env["SYNC_BACKFILL_AUTHORIZED"] = "backfill", "true"
	if out, err := r.run("sync", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := r.run("status", "--pending")
	if err != nil || !strings.Contains(out, `"mal:1|1|1"`) || !strings.Contains(out, "anime_unmapped") || strings.Contains(out, "tt0000001") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestAnimeAnalysisIsReadOnly(t *testing.T) {
	r := newRig(t)
	r.s.Catalog["kitsu:1"] = fakes.Anime(501, "1", 1)
	r.n.Add(fakes.Ep("kitsu:1", 1, 1, time.Now()), fakes.Ep("kitsu:1", 1, 2, time.Now()))
	r.env["SYNC_MODE"] = "future-only"
	out, err := r.run("sync", "--anime")
	if err != nil || !strings.Contains(out, `"kitsu:1|1|1" -> simkl 501`) || !strings.Contains(out, `"kitsu:1|1|2" retido: episode_unknown`) || strings.Contains(out, "tt0000001") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := r.run("sync", "--anime", "--apply"); err == nil || r.s.Count("/sync/history") != 0 {
		t.Fatal("a análise aceitou gravar")
	}
}

func TestSelectiveBackfill(t *testing.T) {
	r := newRig(t)
	r.s.Catalog["imdb:tt0000002"] = fakes.Show{SimklID: 102, Catalog: "movies"}
	r.n.Add(fakes.Movie("tt0000002", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)))
	r.n.Add(fakes.Row{Profile: 1, ID: "tt0000003", Type: "series", WatchedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).UnixMilli()})
	r.env["SYNC_MODE"] = "future-only"
	if _, err := r.run("sync", "--backfill"); err == nil {
		t.Fatal("aceito sem baseline")
	}
	if out, err := r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, bad := range [][]string{
		{"--title", "tt0000001"}, {"--apply", "--expect", "1"}, {"--backfill", "--apply"}, {"--backfill", "--expect", "1"},
		{"--backfill", "--apply", "--expect", "2"}, // no filter
		{"--backfill", "--only", "x"}, {"--backfill", "--anime"}, {"--backfill", "--create-baseline"}, {"--backfill", "--type", "filme"},
		{"--backfill", "--since", "01/10/2026"}, {"--backfill", "--since", "2026-10-02", "--until", "2026-10-01"}, {"--backfill", "--title", "a,,b"},
		{"--backfill", "--title", "tt9999999"},
	} {
		if out, err := r.run(append([]string{"sync"}, bad...)...); err == nil {
			t.Errorf("aceito: %v\n%s", bad, out)
		}
	}
	args := []string{"sync", "--backfill", "--since", "2026-10-01", "--until", "2026-10-01"}
	out, err := r.run(args...)
	if err != nil || !strings.Contains(out, "--apply --expect 1") || !strings.Contains(out, "tt0000002: 1") || !strings.Contains(out, "tt0000003 (missing_episode): 1") || strings.Contains(out, "tt0000001") {
		t.Fatalf("%v\n%s", err, out)
	}
	if r.s.Count("/sync/history") != 0 {
		t.Fatal("a simulação gravou")
	}
	if out, err := r.run(append(args, "--apply", "--expect", "2")...); err == nil || r.s.Count("/sync/history") != 0 {
		t.Fatalf("gravou um plano diferente: %s", out)
	}
	if out, err := r.run(append(args, "--apply", "--expect", "1")...); err != nil || !r.s.Has("102") || r.s.Has("101") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestBackfillSaysWhatItLeftOut(t *testing.T) {
	const warning = "Parte do plano não foi enviada"
	for _, tt := range []struct {
		deferred int
		applied  bool
		want     bool
	}{{3, true, true}, {0, true, false}, {3, false, false}} {
		var out strings.Builder
		printBackfill(&out, &sync.Report{Deferred: tt.deferred}, tt.applied)
		if strings.Contains(out.String(), warning) != tt.want {
			t.Errorf("%+v: %q", tt, out.String())
		}
	}
}

// A plan above the limit can still be written, one part at a time.
func TestBackfillAboveTheLimit(t *testing.T) {
	r := newRig(t)
	r.s.Catalog["imdb:tt0000002"] = fakes.Show{SimklID: 102, Catalog: "movies"}
	r.n.Add(fakes.Movie("tt0000002", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)))
	r.env["SYNC_MODE"], r.env["SYNC_MAX_WRITES"] = "future-only", "1"
	if out, err := r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for part := range 2 {
		out, err := r.run("sync", "--backfill", "--type", "movie")
		if err != nil || !strings.Contains(out, "--apply --expect 1") || strings.Contains(out, "Ficam mais 1") != (part == 0) {
			t.Fatalf("parte %d: %v\n%s", part, err, out)
		}
		if out, err := r.run("sync", "--backfill", "--type", "movie", "--apply", "--expect", "1"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if !r.s.Has("101") || !r.s.Has("102") {
		t.Fatal("faltou enviar")
	}
}

func TestBackfillAsksToRepeatWhileTitlesAreUnknown(t *testing.T) {
	r := newRig(t)
	for i := 100; i < 125; i++ { // more than one run looks up
		id := fmt.Sprintf("tt0000%d", i)
		r.s.Catalog["imdb:"+id] = fakes.Show{SimklID: int64(1000 + i), Catalog: "movies"}
		r.n.Add(fakes.Movie(id, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)))
	}
	if out, err := r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := r.run("sync", "--backfill"); err != nil || strings.Contains(out, "--expect") || !strings.Contains(out, "Repita a simulação") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := r.run("sync", "--backfill"); err != nil || !strings.Contains(out, "--expect 26") {
		t.Fatalf("%v\n%s", err, out)
	}
}
