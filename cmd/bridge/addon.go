package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/fecristovao/nuvio-sync-bridge/internal/addon"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
)

func (a *app) addonHandler(receive func(addon.Event)) http.Handler {
	keys := map[string]string{}
	for _, b := range a.cfg.Bindings {
		keys[addon.Key(a.cfg.ScrobbleSecret, b.ID())] = b.Name
	}
	return addon.Handler(version, keys, func(e addon.Event) {
		a.log.Info("reprodução", "binding", e.Binding, "action", e.Action, "type", e.Type, "id", e.ID,
			"percent", math.Round(e.Percent()*10)/10, "duration_s", int(e.Duration.Seconds()), "device", e.Device)
		receive(e)
	})
}

// addonURLs prints the secret install address of each binding.
func (a *app) addonURLs(ctx context.Context, base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("informe --url com o domínio público, como https://bridge.example.com")
	}
	if a.cfg.ScrobbleSecret == "" {
		return errors.New("SCROBBLE_SECRET não está configurado")
	}
	if err := a.cfg.RequireSync(); err != nil {
		return err
	}
	src, err := a.nuvio()
	if err != nil {
		return err
	}
	ps, err := src.Profiles(ctx)
	if err != nil {
		return err
	}
	for _, b := range a.cfg.Bindings {
		fmt.Fprintf(a.out, "%s (perfil %d)\n  https://%s%s\n", b.Name, b.NuvioProfileIndex, u.Host, addon.Path(a.cfg.ScrobbleSecret, b.ID()))
		shared, unknown := sharing(ps, b.NuvioProfileUUID)
		if shared > 0 {
			fmt.Fprintf(a.out, "  ATENÇÃO: %d outro(s) perfil(is) usam os addons deste. O que eles assistirem chegaria como se fosse dele, então nada é enviado ao SIMKL.\n", shared)
		}
		if unknown > 0 {
			fmt.Fprintln(a.out, "  ATENÇÃO: o Nuvio não informou se outros perfis usam os addons deste. Nada é enviado ao SIMKL enquanto isso.")
		}
	}
	fmt.Fprintln(a.out, "\nCada endereço é uma senha. Instale só no perfil indicado. Trocar SCROBBLE_SECRET cancela todos.")
	return nil
}

// sharing counts the profiles that use the addons of this one, and those whose
// setting is unknown. The apps offer that only for profile 1, and the events do
// not say who is watching.
func sharing(ps []nuvio.Profile, id string) (shared, unknown int) {
	if !slices.ContainsFunc(ps, func(p nuvio.Profile) bool { return p.ID == id && p.Index == 1 }) {
		return 0, 0
	}
	for _, p := range ps {
		switch {
		case p.ID == id:
		case p.UsesPrimaryAddons == nil:
			unknown++
		case *p.UsesPrimaryAddons:
			shared++
		}
	}
	return shared, unknown
}
