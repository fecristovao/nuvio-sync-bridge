package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/fakes"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

var bindingLine = regexp.MustCompile(`(?m)^BRIDGE_BINDINGS=(.*)$`)

func (r *rig) bindings(args ...string) (string, []config.Binding) {
	r.t.Helper()
	out, err := r.run(append([]string{"bindings"}, args...)...)
	if err != nil {
		r.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	m := bindingLine.FindStringSubmatch(out)
	if m == nil {
		r.t.Fatalf("sem a linha: %s", out)
	}
	bs, err := config.ParseBindings(m[1])
	if err != nil {
		r.t.Fatal(err)
	}
	return out, bs
}

func TestBindingsFirstProfile(t *testing.T) {
	r := newRig(t)
	want, err := config.ParseBindings(r.env["BRIDGE_BINDINGS"])
	if err != nil {
		t.Fatal(err)
	}
	delete(r.env, "BRIDGE_BINDINGS")
	out, bs := r.bindings("--profile", "1", "--name", "a")
	if len(bs) != 1 || bs[0] != want[0] || !strings.Contains(out, "--binding a --create-baseline") {
		t.Fatalf("%+v\n%s", bs, out)
	}
	// What it prints is usable as is.
	r.env["BRIDGE_BINDINGS"] = bindingLine.FindStringSubmatch(out)[1]
	r.env["SYNC_MODE"] = "future-only"
	if out, err := r.run("sync", "--create-baseline"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, _ := r.bindings("--profile", "1"); !strings.Contains(out, "já tem baseline") {
		t.Fatalf("%s", out)
	}
	if r.s.Count("/sync/history") != 0 {
		t.Fatal("gravou no SIMKL")
	}
}

func TestBindingsRefusesDoubt(t *testing.T) {
	r := newRig(t)
	for name, args := range map[string][]string{
		"sem opções":            {},
		"perfil inexistente":    {"--profile", "9"},
		"conta sem autorização": {"--profile", "1", "--account", "8"},
		"nenhuma conta livre":   {"--profile", "2"},
		"conta de outro perfil": {"--profile", "2", "--account", "7"},
		"nome inválido":         {"--profile", "1", "--name", "com espaço"},
		"remover o que não há":  {"--remove", "x"},
		"remover e acrescentar": {"--remove", "a", "--profile", "1"},
	} {
		if out, err := r.run(append([]string{"bindings"}, args...)...); err == nil || bindingLine.MatchString(out) {
			t.Errorf("%s: aceito\n%s", name, out)
		}
	}
	r.n.Profiles = []fakes.Profile{{ID: fakes.ProfileA, Index: 1}, {ID: fakes.ProfileB, Index: 1}}
	if _, err := r.run("bindings", "--profile", "1"); err == nil {
		t.Error("índice ambíguo aceito")
	}
}

func TestBindingsKeepsTheOthers(t *testing.T) {
	r := newRig(t)
	st, err := store.Open(context.Background(), r.env["DATA_DIR"])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{8, 9} {
		if err := st.SaveToken(context.Background(), id, domain.Token{Access: r.s.Access, Refresh: r.s.Refresh, ExpiresAt: time.Now().Add(6 * 24 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	before, _ := config.ParseBindings(r.env["BRIDGE_BINDINGS"])
	if out, err := r.run("bindings", "--profile", "2"); err == nil || !strings.Contains(err.Error(), "--account") {
		t.Fatalf("%v\n%s", err, out)
	}
	// The saved token answers for account 7, not 8: a mix-up must be refused.
	if out, err := r.run("bindings", "--profile", "2", "--account", "8"); err == nil {
		t.Fatalf("token de outra conta aceito\n%s", out)
	}
	r.s.Account = 8
	out, bs := r.bindings("--profile", "2", "--account", "8")
	if len(bs) != 2 || bs[0] != before[0] || bs[1].Name != "perfil-2" || bs[1].NuvioProfileUUID != fakes.ProfileB || bs[1].SimklAccountID != 8 {
		t.Fatalf("%+v", bs)
	}
	r.env["BRIDGE_BINDINGS"] = bindingLine.FindStringSubmatch(out)[1]
	if _, bs := r.bindings("--remove", "perfil-2"); len(bs) != 1 || bs[0] != before[0] {
		t.Fatalf("%+v", bs)
	}
	// Reordered at Nuvio: same UUID, new index, same name and saved state.
	r.s.Account = 7
	r.n.Profiles = []fakes.Profile{{ID: fakes.ProfileA, Index: 3}, {ID: fakes.ProfileB, Index: 2}}
	if _, bs := r.bindings("--profile", "3"); bs[0].NuvioProfileIndex != 3 || bs[0].Name != "a" || bs[0].ID() != before[0].ID() || len(bs) != 2 {
		t.Fatalf("%+v", bs)
	}
}
