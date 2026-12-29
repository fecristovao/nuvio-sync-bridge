// Command bridge syncs finished items from Nuvio Sync to SIMKL.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/config"
	"github.com/fecristovao/nuvio-sync-bridge/internal/domain"
	"github.com/fecristovao/nuvio-sync-bridge/internal/health"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
	"github.com/fecristovao/nuvio-sync-bridge/internal/mapping"
	"github.com/fecristovao/nuvio-sync-bridge/internal/nuvio"
	"github.com/fecristovao/nuvio-sync-bridge/internal/simkl"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
	"github.com/fecristovao/nuvio-sync-bridge/internal/sync"
)

// version is set at build time.
var version = "dev"

const usage = `uso: bridge <comando> [opções]

  doctor            verifica configuração, contas, perfis e armazenamento
  profiles          lista os perfis Nuvio e seus identificadores
  inspect-history   resume o histórico assistido de um perfil
  simkl-login       autoriza uma conta SIMKL pelo device flow
  bindings          monta a linha BRIDGE_BINDINGS, sem alterar nada
  sync              executa um ciclo; sem --apply apenas mostra o plano
  run               executa continuamente conforme SYNC_MODE
  status            mostra o estado salvo de cada associação, sem usar a rede
  healthcheck       verifica se o worker está vivo, não as integrações
  version           mostra a versão
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := dispatch(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "erro:", logging.Scrub(err.Error()))
		}
		stop()
		os.Exit(1)
	}
}

type app struct {
	cfg   *config.Config
	log   *slog.Logger
	out   io.Writer
	owner string
	simkl *simkl.App
}

func dispatch(ctx context.Context, args []string, getenv func(string) string, out, errOut io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return errors.New("informe um comando")
	}
	name, args := args[0], args[1:]
	switch name {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	case "version":
		fmt.Fprintln(out, version)
		return nil
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)

	var cmd func(context.Context, *app) error
	switch name {
	case "healthcheck":
		cmd = func(_ context.Context, a *app) error { return health.Check(a.cfg.DataDir, time.Now()) }
	case "doctor":
		cmd = func(ctx context.Context, a *app) error { return a.doctor(ctx) }
	case "status":
		pending := fs.Bool("pending", false, "lista os itens pendentes, com motivo e próxima tentativa")
		cmd = func(ctx context.Context, a *app) error { return a.status(ctx, *pending) }
	case "profiles":
		cmd = func(ctx context.Context, a *app) error { return a.profiles(ctx) }
	case "simkl-login":
		cmd = func(ctx context.Context, a *app) error { return a.login(ctx) }
	case "run":
		cmd = func(ctx context.Context, a *app) error { return a.run(ctx) }
	case "bindings":
		var o bindingOptions
		fs.IntVar(&o.profile, "profile", 0, "INDEX do perfil Nuvio a vincular")
		fs.Int64Var(&o.account, "account", 0, "simkl_account_id; dispensável se houver uma só conta livre")
		fs.StringVar(&o.name, "name", "", "nome do vínculo; por padrão, o atual ou perfil-N")
		fs.StringVar(&o.remove, "remove", "", "retira o vínculo com este nome")
		cmd = func(ctx context.Context, a *app) error { return a.bindings(ctx, o) }
	case "inspect-history":
		profile := fs.Int("profile", 0, "profile_index do Nuvio (obrigatório)")
		limit := fs.Int("limit", 20, "quantidade de itens exibidos")
		cmd = func(ctx context.Context, a *app) error { return a.inspect(ctx, *profile, *limit) }
	case "sync":
		var o syncOptions
		fs.StringVar(&o.binding, "binding", "", "nome da associação (obrigatório se houver mais de uma)")
		fs.StringVar(&o.only, "only", "", "sincroniza somente a chave informada, como 'tt0111161|-|-'")
		fs.BoolVar(&o.apply, "apply", false, "grava no SIMKL; sem esta opção apenas mostra o plano")
		fs.BoolVar(&o.anime, "anime", false, "simula todos os episódios do Kitsu, inclusive os antigos; nunca grava")
		fs.BoolVar(&o.backfill, "backfill", false, "considera só o histórico antigo, da baseline; combine com os filtros abaixo")
		fs.StringVar(&o.titles, "title", "", "com --backfill: IDs de títulos do Nuvio, separados por vírgula")
		fs.StringVar(&o.kind, "type", "", "com --backfill: movie, series ou anime (só ID do Kitsu)")
		fs.StringVar(&o.since, "since", "", "com --backfill: assistidos a partir de AAAA-MM-DD (UTC)")
		fs.StringVar(&o.until, "until", "", "com --backfill: assistidos até AAAA-MM-DD, inclusive (UTC)")
		fs.IntVar(&o.expect, "expect", 0, "com --backfill --apply: quantidade planejada na simulação; se mudar, nada é gravado")
		fs.BoolVar(&o.baseline, "create-baseline", false, "marca o histórico atual como antigo; não grava no SIMKL")
		fs.BoolVar(&o.replace, "replace-baseline", false, "com --create-baseline, substitui a baseline existente")
		cmd = func(ctx context.Context, a *app) error { return a.sync(ctx, o) }
	default:
		fmt.Fprint(errOut, usage)
		return fmt.Errorf("comando desconhecido: %q", name)
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento inesperado: %q", fs.Arg(0))
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	a := &app{cfg: cfg, out: out, log: logging.New(errOut, cfg.LogLevel), owner: rand.Text()}
	a.simkl = simkl.NewApp(cfg.SimklBaseURL, cfg.SimklClientID, version, 60*time.Second)
	if name == "run" { // commands print to the terminal instead
		a.simkl.Log = a.log
	}
	return cmd(ctx, a)
}

func (a *app) nuvio() (*nuvio.Client, error) {
	if err := a.cfg.RequireNuvio(); err != nil {
		return nil, err
	}
	h := httpx.New("nuvio", "nuvio-sync-bridge/"+version, 60*time.Second)
	return nuvio.New(a.cfg.NuvioBaseURL, a.cfg.NuvioEmail, a.cfg.NuvioPassword, a.cfg.NuvioPublishableKey, h), nil
}

func (a *app) profiles(ctx context.Context) error {
	n, err := a.nuvio()
	if err != nil {
		return err
	}
	ps, err := n.Profiles(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "INDEX\tNOME\tPROFILE_UUID\tACCOUNT_ID")
	for _, p := range ps {
		fmt.Fprintf(w, "%d\t%q\t%s\t%s\n", p.Index, p.Name, p.ID, p.UserID)
	}
	return w.Flush()
}

func (a *app) inspect(ctx context.Context, profile, limit int) error {
	if profile < 1 || limit < 0 {
		return errors.New("informe --profile com um profile_index válido")
	}
	n, err := a.nuvio()
	if err != nil {
		return err
	}
	snap, err := n.History(ctx, profile)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	w := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CHAVE\tTIPO\tASSISTIDO EM\tSITUAÇÃO LOCAL")
	for i, it := range snap.Items {
		_, reason := mapping.Normalize(it, time.Now())
		status := string(reason)
		if status == "" {
			status = "ok"
		}
		counts[status]++
		if i < limit {
			at := "desconhecido"
			if it.WatchedAtMS > 0 {
				at = time.UnixMilli(it.WatchedAtMS).UTC().Format(time.RFC3339)
			}
			fmt.Fprintf(w, "%q\t%q\t%s\t%s\n", it.Key(), it.ContentType, at, status)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "\ntotal: %d\n", len(snap.Items))
	printCounts(a.out, counts)
	return nil
}

func printCounts[K ~string](out io.Writer, m map[K]int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(out, "  %s: %d\n", k, m[K(k)])
	}
}

func (a *app) login(ctx context.Context) error {
	if err := a.cfg.RequireSimkl(); err != nil {
		return err
	}
	// Open first: approving a grant we cannot save would be wasted.
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	c := a.simkl.Login()
	d, err := c.StartDevice(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Abra %s e informe o código %s\n", d.URI, d.UserCode)
	if d.URIComplete != "" {
		fmt.Fprintf(a.out, "ou abra diretamente: %s\n", d.URIComplete)
	}
	fmt.Fprintf(a.out, "Aguardando aprovação por até %d minutos...\n", d.ExpiresIn/60)
	tok, err := c.WaitDevice(ctx, d)
	if err != nil {
		return err
	}
	id, err := c.WithToken(tok).AccountID(ctx)
	if err != nil {
		return err
	}
	if err := st.SaveToken(ctx, id, tok); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Conta SIMKL autorizada. simkl_account_id: %d\n", id)
	for _, b := range a.cfg.Bindings {
		if b.SimklAccountID == id {
			return nil
		}
	}
	fmt.Fprintln(a.out, "Aviso: nenhuma associação em BRIDGE_BINDINGS usa esta conta.")
	return nil
}

func (a *app) engine(b config.Binding, src sync.Source, st *store.Store) *sync.Engine {
	return &sync.Engine{
		Binding: b, Mode: a.cfg.Mode, MaxWrites: a.cfg.MaxWrites, Source: src,
		Dest:  a.simkl.Account(b.SimklAccountID, st, a.owner),
		Store: st, Log: a.log, Owner: a.owner, Now: time.Now,
	}
}

type syncOptions struct {
	binding, only                             string
	titles, kind, since, until                string
	expect                                    int
	anime, apply, backfill, baseline, replace bool
}

func (a *app) sync(ctx context.Context, o syncOptions) error {
	filter, err := o.filter()
	if err != nil {
		return err
	}
	if o.anime && (o.apply || o.baseline || o.only != "") {
		return errors.New("--anime só simula; não combina com --apply, --only ou --create-baseline")
	}
	if o.baseline && (o.apply || o.only != "") || o.replace && !o.baseline {
		return errors.New("--create-baseline não combina com --apply ou --only; --replace-baseline exige --create-baseline")
	}
	if err := a.cfg.RequireSync(); err != nil {
		return err
	}
	b, err := pick(a.cfg.Bindings, o.binding)
	if err != nil {
		return err
	}
	src, err := a.nuvio()
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	e := a.engine(b, src, st)
	if o.baseline {
		n, err := e.CreateBaseline(ctx, o.replace)
		if err != nil {
			return err
		}
		fmt.Fprintf(a.out, "Baseline criada com %d itens. Nada foi gravado no SIMKL.\n", n)
		return nil
	}
	rep, err := e.Cycle(ctx, sync.Options{Apply: o.apply, Only: o.only, Anime: o.anime, Backfill: filter, Expect: o.expect})
	if rep != nil {
		printReport(a.out, rep, o.apply)
		if filter != nil {
			printBackfill(a.out, rep, o.apply)
		}
		if o.anime {
			for _, key := range slices.Sorted(maps.Keys(rep.HeldKeys)) {
				fmt.Fprintf(a.out, "  %q retido: %s\n", key, rep.HeldKeys[key])
			}
		}
	}
	return err
}

// filter reads the backfill options, or returns nil when they are not in use.
func (o syncOptions) filter() (*sync.Filter, error) {
	if !o.backfill {
		if o.titles != "" || o.kind != "" || o.since != "" || o.until != "" || o.expect != 0 {
			return nil, errors.New("--title, --type, --since, --until e --expect exigem --backfill")
		}
		return nil, nil
	}
	if o.only != "" || o.anime || o.baseline || o.replace {
		return nil, errors.New("--backfill não combina com --only, --anime ou --create-baseline")
	}
	if o.apply != (o.expect > 0) {
		return nil, errors.New("para gravar com --backfill, use --apply e --expect N juntos, com N da simulação")
	}
	f := &sync.Filter{}
	if o.titles != "" {
		for _, id := range strings.Split(o.titles, ",") {
			if id = strings.TrimSpace(id); id == "" {
				return nil, errors.New("--title tem um ID vazio")
			}
			f.Titles = append(f.Titles, id)
		}
	}
	switch o.kind {
	case "":
	case "movie":
		f.Kind = domain.Movie
	case "series":
		f.Kind = domain.Episode
	case "anime":
		f.Kind = domain.Anime
	default:
		return nil, errors.New("--type deve ser movie, series ou anime")
	}
	var err error
	if o.since != "" {
		if f.Since, err = time.Parse(time.DateOnly, o.since); err != nil {
			return nil, errors.New("--since deve estar no formato AAAA-MM-DD")
		}
	}
	if o.until != "" {
		if f.Until, err = time.Parse(time.DateOnly, o.until); err != nil {
			return nil, errors.New("--until deve estar no formato AAAA-MM-DD")
		}
		f.Until = f.Until.AddDate(0, 0, 1) // the whole day
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && !f.Since.Before(f.Until) {
		return nil, errors.New("--since é posterior a --until")
	}
	return f, nil
}

// printBackfill sums the plan by title and says how to go on.
func printBackfill(out io.Writer, r *sync.Report, applied bool) {
	perTitle := map[string]int{}
	for _, p := range r.Planned {
		id, _, _ := strings.Cut(p.Key, "|")
		perTitle[id]++
	}
	if len(perTitle) > 0 {
		fmt.Fprintln(out, "planejados por título:")
		printCounts(out, perTitle)
	}
	held := map[string]int{}
	for key, reason := range r.HeldKeys {
		id, _, _ := strings.Cut(key, "|")
		held[id+" ("+string(reason)+")"]++
	}
	if len(held) > 0 {
		fmt.Fprintln(out, "retidos por título:")
		printCounts(out, held)
	}
	switch {
	case applied && r.Deferred > 0:
		// The worker never sends old items by itself.
		fmt.Fprintln(out, "Parte do plano não foi enviada: passou do limite por execução ou o histórico mudou. Simule de novo e repita.")
	case applied:
	case r.Deferred > 0:
		fmt.Fprintln(out, "Há itens não avaliados ou acima do limite por execução. Repita a simulação antes de gravar.")
	case len(r.Planned) > 0:
		fmt.Fprintf(out, "Para gravar exatamente este plano, repita com: --apply --expect %d\n", len(r.Planned))
	}
}

func pick(bs []config.Binding, name string) (config.Binding, error) {
	if name == "" && len(bs) == 1 {
		return bs[0], nil
	}
	for _, b := range bs {
		if b.Name == name {
			return b, nil
		}
	}
	return config.Binding{}, errors.New("informe --binding com o nome de uma associação existente")
}

func printReport(out io.Writer, r *sync.Report, applied bool) {
	if applied {
		fmt.Fprintln(out, "Execução com escrita")
	} else {
		fmt.Fprintln(out, "Simulação: nada foi gravado no SIMKL")
	}
	fmt.Fprintf(out, "candidatos: %d\njá assistidos no SIMKL: %d\nplanejados: %d\nadiados para outro ciclo: %d\n",
		r.Candidates, r.AlreadyWatched, len(r.Planned), r.Deferred)
	if applied {
		fmt.Fprintf(out, "gravados e confirmados: %d\n", r.Written)
	}
	if len(r.Held) > 0 {
		fmt.Fprintln(out, "retidos:")
		printCounts(out, r.Held)
	}
	for _, p := range r.Planned {
		fmt.Fprintf(out, "  %q -> simkl %d em %s\n", p.Key, p.SimklID, p.WatchedAt.Format(time.RFC3339))
	}
}

func (a *app) run(ctx context.Context) error {
	if err := a.cfg.RequireSync(); err != nil {
		return err
	}
	src, err := a.nuvio()
	if err != nil {
		return err
	}
	src.Log = a.log
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	r := &sync.Runner{
		Interval: a.cfg.Interval, Log: a.log, Now: time.Now,
		Beat: func(d time.Time) error { return health.Beat(a.cfg.DataDir, d) },
	}
	for _, b := range a.cfg.Bindings {
		r.Engines = append(r.Engines, a.engine(b, src, st))
	}
	a.log.Info("worker iniciado", "version", version, "mode", a.cfg.Mode, "bindings", len(r.Engines), "interval", a.cfg.Interval.String())
	defer a.log.Info("worker encerrado")
	return r.Run(ctx)
}

// doctor reports every check instead of stopping at the first failure.
func (a *app) doctor(ctx context.Context) error {
	failed := false
	check := func(name string, err error) bool {
		if err != nil {
			failed = true
			fmt.Fprintf(a.out, "FALHA  %s: %s\n", name, logging.Scrub(err.Error()))
			return false
		}
		fmt.Fprintf(a.out, "OK     %s\n", name)
		return true
	}
	check("configuração", a.cfg.RequireSync())
	st, err := store.Open(ctx, a.cfg.DataDir)
	stOK := check("armazenamento", err)
	if stOK {
		defer st.Close()
		if size, err := st.Size(ctx); check("tamanho do banco", err) {
			fmt.Fprintf(a.out, "       %.1f de %d MiB\n", float64(size)/(1<<20), store.MaxBytes>>20)
			if size > store.MaxBytes*8/10 {
				fmt.Fprintln(a.out, "AVISO  banco acima de 80% do limite; ao atingi-lo, a sincronização para")
			}
		}
		check("integridade do banco", st.Check(ctx))
	}
	n, err := a.nuvio()
	nOK := err == nil
	if nOK {
		var ps []nuvio.Profile
		ps, err = n.Profiles(ctx)
		nOK = check(fmt.Sprintf("Nuvio: autenticação e perfis (%d)", len(ps)), err)
	} else {
		check("Nuvio", err)
	}
	for _, b := range a.cfg.Bindings {
		if nOK {
			if check(b.Name+": conta e perfil Nuvio", n.VerifyProfile(ctx, b.NuvioAccountID, b.NuvioProfileIndex, b.NuvioProfileUUID)) {
				snap, err := n.History(ctx, b.NuvioProfileIndex)
				if check(b.Name+": leitura completa do histórico Nuvio", err) {
					fmt.Fprintf(a.out, "       %d itens\n", len(snap.Items))
					if !snap.Cursor.Valid {
						fmt.Fprintf(a.out, "AVISO  %s: backend sem cursor; o histórico completo será lido a cada ciclo\n", b.Name)
					}
				}
			}
		}
		if !stOK {
			continue
		}
		if a.cfg.RequireSimkl() == nil {
			c := a.simkl.Account(b.SimklAccountID, st, a.owner)
			if check(b.Name+": conta SIMKL", c.VerifyAccount(ctx)) {
				check(b.Name+": consulta ao histórico SIMKL", c.CheckRead(ctx))
			}
		}
		saved, err := st.LoadBinding(ctx, b.ID())
		if err == nil && a.cfg.Mode == config.FutureOnly && !saved.HasBaseline {
			err = sync.ErrBaselineMissing
		}
		check(b.Name+": estado", err)
	}
	if failed {
		return errors.New("há verificações com falha")
	}
	return nil
}

// status reads only the local state, so it also works while a service is down.
func (a *app) status(ctx context.Context, listPending bool) error {
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	alive := "ativo"
	if err := health.Check(a.cfg.DataDir, time.Now()); err != nil {
		alive = err.Error()
	}
	size, err := st.Size(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "worker: %s\nmodo: %s\nbanco: %.1f de %d MiB\n", alive, a.cfg.Mode, float64(size)/(1<<20), store.MaxBytes>>20)
	for _, b := range a.cfg.Bindings {
		saved, err := st.LoadBinding(ctx, b.ID())
		if err != nil {
			return err
		}
		act, err := st.LoadActivity(ctx, b.ID())
		if err != nil {
			return err
		}
		items, err := st.Items(ctx, b.ID())
		if err != nil {
			return err
		}
		baseline := "ausente"
		if saved.HasBaseline {
			baseline = "criada"
		}
		fmt.Fprintf(a.out, "\n%s\n  baseline: %s\n  Nuvio respondeu: %s\n  SIMKL respondeu: %s\n  última sincronização completa: %s\n",
			b.Name, baseline, ago(act.NuvioOK), ago(act.SimklOK), ago(act.Success))
		switch tok, err := st.LoadToken(ctx, b.SimklAccountID); {
		case errors.Is(err, domain.ErrTokenMissing):
			fmt.Fprintln(a.out, "  autorização SIMKL: ausente; execute simkl-login")
		case err != nil:
			return err
		default:
			// The worker renews it a day early, so a past date means it could not.
			state := "válida até"
			if !time.Now().Before(tok.ExpiresAt) {
				state = "VENCIDA em"
			}
			fmt.Fprintf(a.out, "  autorização SIMKL: %s %s\n", state, tok.ExpiresAt.UTC().Format(time.RFC3339))
		}
		if act.Failure != "" {
			fmt.Fprintf(a.out, "  FALHA no último ciclo, %s: %s\n", ago(act.FailureAt), logging.Scrub(act.Failure))
		}
		counts := map[string]int{}
		for _, it := range items {
			name := string(it.State)
			if it.State == store.Pending && it.Reason != "" {
				name += " (" + string(it.Reason) + ")"
			}
			counts[name]++
		}
		fmt.Fprintf(a.out, "  itens: %d\n", len(items))
		printCounts(a.out, counts)
		if listPending {
			if err := printPending(a.out, items); err != nil {
				return err
			}
		}
	}
	return nil
}

func printPending(out io.Writer, items map[string]store.Item) error {
	var keys []string
	for key, it := range items {
		if it.State == store.Pending {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "  PENDENTE\tMOTIVO\tTENTATIVAS\tPRÓXIMA TENTATIVA")
	for _, key := range keys {
		it := items[key]
		reason, next := "aguardando envio", "próximo ciclo"
		if it.Reason != "" {
			reason = string(it.Reason)
		}
		if it.RetryAt.After(time.Now()) {
			next = it.RetryAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(w, "  %q\t%s\t%d\t%s\n", key, reason, it.Attempts, next)
	}
	return w.Flush()
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "nunca"
	}
	return fmt.Sprintf("%s (há %s)", t.UTC().Format(time.RFC3339), time.Since(t).Round(time.Second))
}
