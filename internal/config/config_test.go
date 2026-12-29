package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	acc = "00000000-0000-4000-8000-000000000001"
	pa  = "00000000-0000-4000-8000-00000000000a"
	pb  = "00000000-0000-4000-8000-00000000000b"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func binding(name, profile string, index int, dest int, shared bool) string {
	return fmt.Sprintf(`{"name":%q,"nuvio_account_id":%q,"nuvio_profile_index":%d,"nuvio_profile_uuid":%q,"simkl_account_id":%d,"allow_shared_destination":%t}`,
		name, acc, index, profile, dest, shared)
}

func TestDefaultsAreSafe(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != Preview || c.Interval.Minutes() != 5 {
		t.Fatalf("padrões inesperados: %+v", c)
	}
	if c.RequireSync() == nil {
		t.Fatal("sync sem credenciais deveria falhar")
	}
}

func TestInvalid(t *testing.T) {
	for name, e := range map[string]map[string]string{
		"modo":                    {"SYNC_MODE": "tudo"},
		"backfill sem aval":       {"SYNC_MODE": "backfill"},
		"intervalo curto":         {"SYNC_INTERVAL": "5s"},
		"http remoto":             {"NUVIO_BASE_URL": "http://api.nuvio.tv"},
		"url com credencial":      {"SIMKL_BASE_URL": "https://u:p@api.simkl.com"},
		"aviso sem https":         {"ALERT_URL": "http://ntfy.sh/x"},
		"telegram e webhook":      {"ALERT_URL": "https://ntfy.sh/x", "TELEGRAM_BOT_TOKEN": "1:a"},
		"telegram malformado":     {"TELEGRAM_BOT_TOKEN": "1:a/../b"},
		"conversa sem bot":        {"TELEGRAM_CHAT_ID": "42"},
		"conversa inválida":       {"TELEGRAM_BOT_TOKEN": "1:a", "TELEGRAM_CHAT_ID": "ana"},
		"scrobble sem segredo":    {"SCROBBLE_ADDR": ":8081"},
		"reverso modo":            {"REVERSE_MODE": "on"},
		"scrobble modo":           {"SCROBBLE_MODE": "sim"},
		"scrobble modo sem porta": {"SCROBBLE_MODE": "send"},
		"scrobble segredo curto":  {"SCROBBLE_ADDR": ":8081", "SCROBBLE_SECRET": "curto"},
		"scrobble sem porta":      {"SCROBBLE_ADDR": "8081", "SCROBBLE_SECRET": "segredo-ficticio-com-mais-de-32-caracteres"},
		"aviso cedo demais":       {"ALERT_AFTER": "10s"},
		"painel sem senha":        {"PANEL_ADDR": ":8080"},
		"painel, senha curta":     {"PANEL_ADDR": ":8080", "PANEL_PASSWORD": "curta"},
		"painel sem porta":        {"PANEL_ADDR": "8080", "PANEL_PASSWORD": "senha-de-teste-longa"},
		"json":                    {"BRIDGE_BINDINGS": "{"},
		"campo desconhecido":      {"BRIDGE_BINDINGS": `[{"nome":"x"}]`},
		"arquivo inexistente":     {"NUVIO_PASSWORD_FILE": "/nao/existe"},
		"destino compartilhado":   {"BRIDGE_BINDINGS": "[" + binding("a", pa, 1, 7, false) + "," + binding("b", pb, 2, 7, true) + "]"},
		"perfil repetido":         {"BRIDGE_BINDINGS": "[" + binding("a", pa, 1, 7, false) + "," + binding("b", pa, 1, 8, false) + "]"},
		"nome repetido":           {"BRIDGE_BINDINGS": "[" + binding("a", pa, 1, 7, false) + "," + binding("a", pb, 2, 8, false) + "]"},
	} {
		if _, err := Load(env(e)); err == nil {
			t.Errorf("%s: esperado erro", name)
		}
	}
}

func TestSharedDestinationNeedsBothSides(t *testing.T) {
	c, err := Load(env(map[string]string{"BRIDGE_BINDINGS": "[" + binding("a", pa, 1, 7, true) + "," + binding("b", pb, 2, 7, true) + "]"}))
	if err != nil || len(c.Bindings) != 2 || c.Bindings[0].ID() == c.Bindings[1].ID() {
		t.Fatalf("%v %+v", err, c.Bindings)
	}
}

func TestSecretFileAndErrorsDoNotLeak(t *testing.T) {
	f := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(f, []byte("segredo-ficticio\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{"NUVIO_PASSWORD_FILE": f, "SYNC_MODE": "x"}))
	if c.NuvioPassword != "segredo-ficticio" {
		t.Error("arquivo de segredo não foi lido")
	}
	if err == nil || strings.Contains(err.Error(), "segredo-ficticio") {
		t.Errorf("erro inesperado: %v", err)
	}
}
