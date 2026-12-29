// Package config reads and validates the environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
	"github.com/fecristovao/nuvio-sync-bridge/internal/panel"
)

// Mode is the write policy.
type Mode string

const (
	Preview    Mode = "preview"
	FutureOnly Mode = "future-only"
	Backfill   Mode = "backfill"
)

// Binding ties one Nuvio profile to one SIMKL account (ADR-0006).
type Binding struct {
	Name              string `json:"name"`
	NuvioAccountID    string `json:"nuvio_account_id"`
	NuvioProfileIndex int    `json:"nuvio_profile_index"`
	NuvioProfileUUID  string `json:"nuvio_profile_uuid"`
	SimklAccountID    int64  `json:"simkl_account_id"`
	// AllowSharedDestination must be set on every binding that shares a SIMKL account.
	AllowSharedDestination bool `json:"allow_shared_destination,omitempty"`
}

// ID is the state namespace. Changing either side starts a fresh, empty state.
func (b Binding) ID() string {
	return fmt.Sprintf("nuvio:%s:%s>simkl:%d", b.NuvioAccountID, b.NuvioProfileUUID, b.SimklAccountID)
}

// Config is the validated environment.
type Config struct {
	NuvioBaseURL        string
	NuvioEmail          string
	NuvioPassword       string
	NuvioPublishableKey string
	SimklBaseURL        string
	SimklClientID       string
	Bindings            []Binding
	Mode                Mode
	Interval            time.Duration
	MaxWrites           int
	DataDir             string
	LogLevel            slog.Level
	PanelAddr           string // empty: no panel
	PanelPassword       string
	AlertURL            string // empty: no webhook alerts. A credential
	TelegramURL         string
	TelegramToken       string // empty: no Telegram alerts
	TelegramChat        string
	AlertAfter          time.Duration
	ScrobbleAddr        string // empty: playback events are not received
	ScrobbleSecret      string
	ScrobbleMode        ScrobbleMode
	ReverseMode         ReverseMode
}

var (
	uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	botRE  = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	chatRE = regexp.MustCompile(`^-?[0-9]+$`)
	nameRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

// ScrobbleMode says what is done with the playback events received.
type ScrobbleMode string

const (
	ScrobbleLog     ScrobbleMode = "log"     // only write them to the log
	ScrobblePreview ScrobbleMode = "preview" // also log what would be sent
	ScrobbleSend    ScrobbleMode = "send"    // send to SIMKL
)

// ReverseMode says what is done with items watched only at SIMKL.
type ReverseMode string

const (
	ReverseOff     ReverseMode = "off"
	ReversePreview ReverseMode = "preview" // log what would be added to Nuvio
	ReverseSend    ReverseMode = "send"    // add it
)

// Load reads configuration through getenv. NAME_FILE is read when NAME is empty,
// which is how Docker secrets are consumed.
func Load(getenv func(string) string) (*Config, error) {
	var errs []error
	get := func(name, def string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		if path := strings.TrimSpace(getenv(name + "_FILE")); path != "" {
			raw, err := os.ReadFile(path)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s_FILE não pôde ser lido", name))
				return def
			}
			return strings.TrimSpace(string(raw))
		}
		return def
	}

	c := &Config{
		NuvioBaseURL:        strings.TrimRight(get("NUVIO_BASE_URL", "https://api.nuvio.tv"), "/"),
		NuvioEmail:          get("NUVIO_EMAIL", ""),
		NuvioPassword:       get("NUVIO_PASSWORD", ""),
		NuvioPublishableKey: get("NUVIO_PUBLISHABLE_KEY", ""),
		SimklBaseURL:        strings.TrimRight(get("SIMKL_BASE_URL", "https://api.simkl.com"), "/"),
		SimklClientID:       get("SIMKL_CLIENT_ID", ""),
		Mode:                Mode(get("SYNC_MODE", string(Preview))),
		DataDir:             get("DATA_DIR", "/data"),
		PanelAddr:           get("PANEL_ADDR", ""),
		PanelPassword:       get("PANEL_PASSWORD", ""),
		AlertURL:            get("ALERT_URL", ""),
		TelegramURL:         strings.TrimRight(get("TELEGRAM_BASE_URL", "https://api.telegram.org"), "/"),
		TelegramToken:       get("TELEGRAM_BOT_TOKEN", ""),
		TelegramChat:        get("TELEGRAM_CHAT_ID", ""),
		ScrobbleAddr:        get("SCROBBLE_ADDR", ""),
		ScrobbleSecret:      get("SCROBBLE_SECRET", ""),
		ReverseMode:         ReverseMode(get("REVERSE_MODE", string(ReverseOff))),
		ScrobbleMode:        ScrobbleMode(get("SCROBBLE_MODE", string(ScrobbleLog))),
	}

	for name, raw := range map[string]string{"NUVIO_BASE_URL": c.NuvioBaseURL, "SIMKL_BASE_URL": c.SimklBaseURL, "TELEGRAM_BASE_URL": c.TelegramURL} {
		if err := checkURL(raw); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	switch c.Mode {
	case Preview, FutureOnly:
	case Backfill:
		if get("SYNC_BACKFILL_AUTHORIZED", "false") != "true" {
			errs = append(errs, errors.New("SYNC_MODE=backfill exige SYNC_BACKFILL_AUTHORIZED=true"))
		}
	default:
		errs = append(errs, errors.New("SYNC_MODE deve ser preview, future-only ou backfill"))
	}
	var err error
	if c.Interval, err = time.ParseDuration(get("SYNC_INTERVAL", "5m")); err != nil || c.Interval < time.Minute || c.Interval > 24*time.Hour {
		errs = append(errs, errors.New("SYNC_INTERVAL deve estar entre 1m e 24h"))
	}
	if c.MaxWrites, err = strconv.Atoi(get("SYNC_MAX_WRITES", "200")); err != nil || c.MaxWrites < 1 || c.MaxWrites > 1000 {
		errs = append(errs, errors.New("SYNC_MAX_WRITES deve estar entre 1 e 1000"))
	}
	if c.LogLevel, err = logging.ParseLevel(get("LOG_LEVEL", "info")); err != nil {
		errs = append(errs, errors.New("LOG_LEVEL deve ser debug, info, warn ou error"))
	}
	if c.AlertAfter, err = time.ParseDuration(get("ALERT_AFTER", "1h")); err != nil || c.AlertAfter < 5*time.Minute || c.AlertAfter > 24*time.Hour {
		errs = append(errs, errors.New("ALERT_AFTER deve estar entre 5m e 24h"))
	}
	if c.AlertURL != "" {
		if err := checkURL(c.AlertURL); err != nil {
			errs = append(errs, fmt.Errorf("ALERT_URL: %w", err))
		}
	}
	switch {
	case c.TelegramToken != "" && c.AlertURL != "":
		errs = append(errs, errors.New("use ALERT_URL ou TELEGRAM_BOT_TOKEN, não os dois"))
	case c.TelegramToken != "" && !botRE.MatchString(c.TelegramToken):
		errs = append(errs, errors.New("TELEGRAM_BOT_TOKEN inválido: copie o que o BotFather enviou"))
	case c.TelegramChat != "" && c.TelegramToken == "":
		errs = append(errs, errors.New("TELEGRAM_CHAT_ID exige TELEGRAM_BOT_TOKEN"))
	case c.TelegramChat != "" && !chatRE.MatchString(c.TelegramChat):
		errs = append(errs, errors.New("TELEGRAM_CHAT_ID deve ser o número mostrado por telegram-chat"))
	}
	if c.PanelAddr != "" {
		if _, port, err := net.SplitHostPort(c.PanelAddr); err != nil || port == "" {
			errs = append(errs, errors.New("PANEL_ADDR deve ter o formato :8080"))
		}
		if err := panel.CheckPassword(c.PanelPassword); err != nil {
			errs = append(errs, fmt.Errorf("PANEL_PASSWORD: %w", err))
		}
	}
	if c.ScrobbleAddr != "" {
		if _, port, err := net.SplitHostPort(c.ScrobbleAddr); err != nil || port == "" || c.ScrobbleAddr == c.PanelAddr {
			errs = append(errs, errors.New("SCROBBLE_ADDR deve ter o formato :8081 e ser diferente de PANEL_ADDR"))
		}
	}
	switch c.ReverseMode {
	case ReverseOff, ReversePreview, ReverseSend:
	default:
		errs = append(errs, errors.New("REVERSE_MODE deve ser off, preview ou send"))
	}
	switch c.ScrobbleMode {
	case ScrobbleLog:
	case ScrobblePreview, ScrobbleSend:
		if c.ScrobbleAddr == "" {
			errs = append(errs, errors.New("SCROBBLE_MODE exige SCROBBLE_ADDR"))
		}
	default:
		errs = append(errs, errors.New("SCROBBLE_MODE deve ser log, preview ou send"))
	}
	if c.ScrobbleAddr != "" || c.ScrobbleSecret != "" {
		if err := addon.CheckSecret(c.ScrobbleSecret); err != nil {
			errs = append(errs, fmt.Errorf("SCROBBLE_SECRET: %w", err))
		}
	}
	if raw := get("BRIDGE_BINDINGS", ""); raw != "" {
		if c.Bindings, err = ParseBindings(raw); err != nil {
			errs = append(errs, fmt.Errorf("BRIDGE_BINDINGS: %w", err))
		}
	}
	return c, errors.Join(errs...)
}

// RequireNuvio checks the settings needed to read Nuvio.
func (c *Config) RequireNuvio() error {
	if c.NuvioEmail == "" || c.NuvioPassword == "" {
		return errors.New("NUVIO_EMAIL e NUVIO_PASSWORD são obrigatórios")
	}
	return nil
}

// RequireSimkl checks the settings needed to call SIMKL.
func (c *Config) RequireSimkl() error {
	if c.SimklClientID == "" {
		return errors.New("SIMKL_CLIENT_ID é obrigatório")
	}
	return nil
}

// RequireSync checks everything a sync needs.
func (c *Config) RequireSync() error {
	var bindings error
	if len(c.Bindings) == 0 {
		bindings = errors.New("BRIDGE_BINDINGS é obrigatório")
	}
	return errors.Join(c.RequireNuvio(), c.RequireSimkl(), bindings)
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return errors.New("URL inválida")
	}
	if u.Scheme == "https" {
		return nil
	}
	// Plain HTTP is accepted only for local test servers.
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("HTTPS é obrigatório")
}

// ParseBindings reads and checks a BRIDGE_BINDINGS value.
func ParseBindings(raw string) ([]Binding, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var bs []Binding
	if err := dec.Decode(&bs); err != nil {
		return nil, errors.New("JSON inválido ou com campo desconhecido")
	}
	names, profiles := map[string]bool{}, map[string]bool{}
	destinations := map[int64]Binding{}
	for i, b := range bs {
		switch {
		case !nameRE.MatchString(b.Name):
			return nil, fmt.Errorf("item %d: name inválido", i+1)
		case !uuidRE.MatchString(b.NuvioAccountID):
			return nil, fmt.Errorf("%s: nuvio_account_id deve ser um UUID", b.Name)
		case !uuidRE.MatchString(b.NuvioProfileUUID):
			return nil, fmt.Errorf("%s: nuvio_profile_uuid deve ser um UUID", b.Name)
		case b.NuvioProfileIndex < 1:
			return nil, fmt.Errorf("%s: nuvio_profile_index inválido", b.Name)
		case b.SimklAccountID < 1:
			return nil, fmt.Errorf("%s: simkl_account_id inválido", b.Name)
		case names[b.Name]:
			return nil, fmt.Errorf("%s: name repetido", b.Name)
		case profiles[b.NuvioProfileUUID]:
			return nil, fmt.Errorf("%s: perfil Nuvio já associado", b.Name)
		}
		if other, dup := destinations[b.SimklAccountID]; dup && !(b.AllowSharedDestination && other.AllowSharedDestination) {
			return nil, fmt.Errorf("%s e %s apontam para a mesma conta SIMKL sem allow_shared_destination", other.Name, b.Name)
		}
		names[b.Name], profiles[b.NuvioProfileUUID], destinations[b.SimklAccountID] = true, true, b
	}
	return bs, nil
}
