package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

type bindingOptions struct {
	profile      int
	account      int64
	name, remove string
}

// bindings prints a BRIDGE_BINDINGS value ready to paste (ADR-0012). It changes
// nothing by itself: the environment stays the only source of truth.
func (a *app) bindings(ctx context.Context, o bindingOptions) error {
	if o.remove != "" && (o.profile != 0 || o.account != 0 || o.name != "") {
		return errors.New("--remove não combina com outras opções")
	}
	if o.remove == "" && o.profile < 1 {
		return errors.New("informe --profile com o INDEX de profiles, ou --remove NOME")
	}
	bs := slices.Clone(a.cfg.Bindings)
	if o.remove != "" {
		i := slices.IndexFunc(bs, func(b config.Binding) bool { return b.Name == o.remove })
		if i < 0 {
			return fmt.Errorf("não há associação %q", o.remove)
		}
		return a.printBindings(slices.Delete(bs, i, i+1), "O estado salvo desse vínculo fica guardado, caso volte.")
	}

	src, err := a.nuvio()
	if err != nil {
		return err
	}
	ps, err := src.Profiles(ctx)
	if err != nil {
		return err
	}
	var found []nuvio.Profile
	for _, p := range ps {
		if p.Index == o.profile {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return fmt.Errorf("o Nuvio tem %d perfis com o índice %d; deveria ter um", len(found), o.profile)
	}
	p := found[0]
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	account, err := pickAccount(ctx, st, bs, p.ID, o.account)
	if err != nil {
		return err
	}
	// Local authorization alone does not say whether SIMKL still accepts it.
	if err := a.cfg.RequireSimkl(); err != nil {
		return err
	}
	if err := a.simkl.Account(account, st, a.owner).VerifyAccount(ctx); err != nil {
		return err
	}

	next := config.Binding{Name: o.name, NuvioAccountID: p.UserID, NuvioProfileIndex: p.Index, NuvioProfileUUID: p.ID, SimklAccountID: account}
	i := slices.IndexFunc(bs, func(b config.Binding) bool { return b.NuvioProfileUUID == p.ID })
	if i < 0 {
		if next.Name == "" {
			next.Name = fmt.Sprintf("perfil-%d", p.Index)
		}
		bs = append(bs, next)
	} else {
		if next.Name == "" {
			next.Name = bs[i].Name
		}
		next.AllowSharedDestination = bs[i].AllowSharedDestination
		bs[i] = next
	}
	saved, err := st.LoadBinding(ctx, next.ID())
	if err != nil {
		return err
	}
	note := fmt.Sprintf("Depois do deploy: sync --binding %s --create-baseline. Até lá, este vínculo não grava em future-only.", next.Name)
	if saved.HasBaseline {
		note = "Este vínculo já tem baseline; o estado salvo continua valendo."
	}
	return a.printBindings(bs, note)
}

// pickAccount chooses the SIMKL account, asking for it whenever there is doubt.
func pickAccount(ctx context.Context, st *store.Store, bs []config.Binding, profile string, asked int64) (int64, error) {
	accounts, err := st.Accounts(ctx)
	if err != nil {
		return 0, err
	}
	if asked != 0 {
		if !slices.Contains(accounts, asked) {
			return 0, fmt.Errorf("a conta SIMKL %d não está autorizada aqui; execute simkl-login", asked)
		}
		return asked, nil
	}
	var free []int64
	for _, id := range accounts {
		i := slices.IndexFunc(bs, func(b config.Binding) bool { return b.SimklAccountID == id })
		if i >= 0 && bs[i].NuvioProfileUUID == profile {
			return id, nil // the profile is already bound to it
		}
		if i < 0 {
			free = append(free, id)
		}
	}
	switch len(free) {
	case 0:
		return 0, errors.New("nenhuma conta SIMKL autorizada está livre; execute simkl-login com a conta deste perfil")
	case 1:
		return free[0], nil
	}
	return 0, fmt.Errorf("há mais de uma conta SIMKL livre %v; escolha com --account", free)
}

func (a *app) printBindings(bs []config.Binding, note string) error {
	if bs == nil {
		bs = []config.Binding{}
	}
	raw, err := json.Marshal(bs)
	if err != nil {
		return err
	}
	// The printed value must pass the same checks it will face at startup.
	if _, err := config.ParseBindings(string(raw)); err != nil {
		return fmt.Errorf("a associação resultante é inválida: %w", err)
	}
	fmt.Fprintf(a.out, "Nada foi alterado. Troque a linha inteira na configuração e faça o deploy:\n\nBRIDGE_BINDINGS=%s\n\n%s\n", raw, note)
	return nil
}
