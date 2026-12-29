# Nuvio Sync Bridge

[![CI](https://github.com/fecristovao/nuvio-sync-bridge/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fecristovao/nuvio-sync-bridge/actions/workflows/ci.yml)

Envia ao [SIMKL](https://simkl.com) os filmes e episódios que você termina de assistir no Nuvio, em qualquer aparelho.

Os aplicativos do Nuvio já se conectam ao SIMKL, mas é preciso configurar cada TV, celular e computador. O bridge roda em um servidor e faz isso **uma vez só**: basta o aparelho estar conectado à sua conta do Nuvio.

> **Pré-lançamento.** Já sincroniza filmes, séries e anime com contas reais, mas há pouco tempo. O que foi e o que não foi testado está em [IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md). Projeto independente, sem vínculo com o Nuvio ou o SIMKL.

## Como funciona

```mermaid
flowchart LR
    A[TV, celular, PC] --> B[Nuvio Sync]
    B -->|a cada 5 min| C[Bridge]
    C -->|só o que falta| D[SIMKL]
    C --- E[(SQLite)]
```

1. Verifica se o histórico do perfil mudou no Nuvio. Se não mudou, não chama o SIMKL.
2. Identifica cada item novo no catálogo do SIMKL por ID, nunca por título.
3. Consulta o que já está assistido e grava só o que falta, com a data original.
4. Relê o SIMKL e só considera enviado o que ele confirma.

Como opção experimental, o [scrobble](docs/scrobble.md) mostra no SIMKL o que você está assistindo e guarda o ponto em que parou. Os avisos chegam do PC (`0.1.45-beta`) e da TV (a partir da `1.2.0-beta.2`; a `1.1.1` não os envia). O envio ao SIMKL já funcionou com um episódio em uma TV real; [falta testar](docs/scrobble.md) filme, anime e a marcação automática a partir de 80%.

A sincronização é do Nuvio para o SIMKL. O [caminho de volta](docs/reverse.md) é experimental e vem desligado: acrescenta ao Nuvio o que foi assistido só no SIMKL, sem alterar nem apagar nada. **Ainda não gravou em uma conta real.** Na dúvida sobre um item, o bridge o retém e registra o motivo, em vez de arriscar marcar o episódio errado.

| Sincroniza | Não sincroniza |
|---|---|
| Filmes concluídos | Progresso parcial e reassistidas |
| Episódios concluídos, inclusive [anime](docs/adr/0010-anime-imdb.md) | Exclusões e listas |
| Vários perfis, cada um com sua conta SIMKL | Especiais, filmes de anime e anime cuja numeração não pode ser confirmada |

## Começar

Você precisa de Docker, de uma conta Nuvio com senha e de um [app SIMKL](docs/authentication.md#simkl) do tipo "TV, devices & command line".

1. Crie um arquivo `bridge.env` fora do repositório:

```
NUVIO_EMAIL=
NUVIO_PASSWORD=
SIMKL_CLIENT_ID=
```

2. Descubra os identificadores e autorize o SIMKL:

```sh
b() { docker run --rm -it --env-file bridge.env -v bridge-data:/data ghcr.io/fecristovao/nuvio-sync-bridge:0.1.0-rc.6 "$@"; }
b profiles
b simkl-login
```

3. Acrescente a linha [`BRIDGE_BINDINGS`](docs/authentication.md#associação), que liga o perfil à conta.
4. Verifique e simule. Nada é gravado:

```sh
b doctor
b sync
```

Para gravar de verdade, siga a [validação real](docs/live-validation.md). Para deixar rodando em um servidor, o [guia de deploy](docs/deployment.md).

## Modos

| `SYNC_MODE` | Efeito |
|---|---|
| `preview` (padrão) | Só mostra o que faria |
| `future-only` | Envia apenas o que for assistido depois da baseline, criada com `sync --create-baseline` |
| `backfill` | Envia também o histórico antigo. Exige `SYNC_BACKFILL_AUTHORIZED=true` |

## Configuração

| Variável | Padrão | Uso |
|---|---|---|
| `NUVIO_EMAIL`, `NUVIO_PASSWORD` | | Conta Nuvio |
| `SIMKL_CLIENT_ID` | | App registrado no SIMKL |
| `BRIDGE_BINDINGS` | | Qual perfil vai para qual conta |
| `SYNC_MODE` | `preview` | Ver acima |
| `SYNC_INTERVAL` | `5m` | Intervalo entre verificações, de `1m` a `24h` |
| `SYNC_MAX_WRITES` | `200` | Máximo de itens tratados por ciclo |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` ou `error` |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | | [Aviso no Telegram](docs/operations.md#receber-avisos-no-telegram) quando a sincronização falha |
| `ALERT_URL` | | O mesmo aviso no Discord ou ntfy, em vez do Telegram |
| `ALERT_AFTER` | `1h` | Tempo sem sincronizar até avisar, de `5m` a `24h` |
| `SCROBBLE_ADDR`, `SCROBBLE_SECRET` | | [Scrobble](docs/scrobble.md): receber play, pausa e fim do Nuvio. Desligado se vazio |
| `SCROBBLE_MODE` | `log` | `log` só registra, `preview` simula, `send` envia ao SIMKL |
| `REVERSE_MODE` | `off` | [SIMKL para o Nuvio](docs/reverse.md): `preview` simula, `send` grava no Nuvio |
| `PANEL_ADDR`, `PANEL_PASSWORD` | | [Painel](docs/panel.md) somente leitura, desligado se vazio |

Toda variável aceita a forma `NOME_FILE`, com o caminho de um arquivo, para uso com Docker secrets.

## Comandos

| Comando | O que faz | Grava no SIMKL? |
|---|---|---|
| `doctor` | Testa configuração, contas, leitura e armazenamento | Não |
| `status [--pending]` | Mostra a situação salva e os itens pendentes | Não |
| `profiles` | Lista os perfis do Nuvio | Não |
| `inspect-history --profile N` | Mostra o histórico de um perfil | Não |
| `simkl-login` | Autoriza uma conta SIMKL | Não |
| `sync` | Simula um ciclo | Não |
| `sync --anime` | Simula todos os animes do Kitsu, inclusive os antigos | Não |
| `compare` | Mostra o que o SIMKL tem e o Nuvio não | Não |
| `bindings --profile N` | Monta a linha `BRIDGE_BINDINGS` | Não |
| `sync --backfill [filtros]` | Simula o envio de parte do [histórico antigo](docs/operations.md#enviar-parte-do-histórico-antigo) | Não |
| `sync --backfill FILTROS --apply --expect N` | Envia exatamente o que a simulação mostrou | **Sim** |
| `sync --apply [--only CHAVE]` | Executa um ciclo, ou envia um único item | **Sim** |
| `backup > arquivo.db` | Copia o banco com o worker em execução. A cópia contém credenciais | Não |
| `alert-test` | Envia um aviso de teste | Não |
| `addon --url URL` | Mostra o endereço do addon de cada vínculo | Não |
| `telegram-chat` | Mostra o `TELEGRAM_CHAT_ID` da sua conversa com o bot | Não |
| `run` | Roda continuamente; é o padrão da imagem | Conforme `SYNC_MODE` |

## Segurança
- Sem porta aberta por padrão, sem root e com sistema de arquivos somente leitura.
- Senhas e tokens não aparecem nos logs. Os tokens do SIMKL ficam no volume `/data`: trate-o como segredo.
- O perfil e a conta são conferidos de novo antes de cada gravação. Um perfil sem vínculo nunca é enviado.

## Documentação

| Quero | Documento |
|---|---|
| Configurar contas e vínculos | [authentication.md](docs/authentication.md) |
| Testar com minha conta | [live-validation.md](docs/live-validation.md) |
| Instalar no Dokploy | [deployment.md](docs/deployment.md) |
| Adicionar perfis, atualizar, fazer backup | [operations.md](docs/operations.md) |
| Validar o suporte a anime | [anime-validation.md](docs/anime-validation.md) |
| Testar o scrobble | [scrobble.md](docs/scrobble.md) |
| Resolver um problema | [troubleshooting.md](docs/troubleshooting.md) |
| Entender as decisões e as APIs | [ADRs](docs/adr/README.md), [contratos](docs/api-contracts.md) |
| Ver o que vem depois | [ROADMAP.md](docs/ROADMAP.md) |

## Desenvolvimento
Requer Go 1.27.5 ou mais novo.

```sh
go vet ./... && go test -timeout 60s ./...
docker build -t bridge .
```

Os testes usam servidores simulados e não acessam contas reais. Leia [AGENTS.md](AGENTS.md) antes de contribuir.
