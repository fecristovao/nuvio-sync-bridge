# Checkpoints de avaliação

Roteiro do que foi desenvolvido e ainda não foi mesclado nem publicado. Tudo roda no computador, sem tocar no servidor. Cada branch inclui o anterior.

| Branch | Conteúdo | Decisão |
|---|---|---|
| `feat/selective-backfill` | Backfill seletivo | |
| `feat/stability` | Renovação da autorização, validade no `status` | |
| `feat/bindings-command` | Gerador de `BRIDGE_BINDINGS` | [ADR-0012](adr/0012-dynamic-bindings.md) |
| `feat/admin-panel` | Painel somente leitura | [ADR-0011](adr/0011-admin-panel.md) |
| `feat/compare` | Comparação do SIMKL com o Nuvio | [ADR-0013](adr/0013-reverse-sync.md) |

## Preparar
```powershell
cd C:\AIOStream\nuvio-sync-bridge
git switch feat/compare
docker build -t nsb:panel .
docker ps -q --filter volume=nsb-live    # não pode listar nada
function t { docker run --rm -it --env-file "$HOME\.nuvio-bridge\bridge.env" -e SYNC_MODE=preview -v nsb-live:/data nsb:panel @args }
```

Com `preview`, nenhum destes comandos consegue gravar no SIMKL.

## Conferir
| # | Comando | Esperado | Resultado |
|---|---|---|---|
| 1 | `t status` | Linha `autorização SIMKL: válida até` com data futura | |
| 2 | `t doctor` | Tudo `OK` | |
| 3 | `t sync` | Só o que falta no SIMKL; os animes já enviados contam como já assistidos | |
| 4 | `t sync --backfill` | Planejados e retidos por título. Se houver adiados, repetir | |
| 5 | `t sync --backfill --type movie` | Só filmes, ou `item não encontrado` se não houver nenhum | |
| 6 | `t sync --backfill --apply --expect 1` | Recusado: `preview` não grava | |
| 7 | `t bindings --profile 1` | Os mesmos IDs do `bridge.env` | |
| 8 | `t bindings --profile 2` | Recusado: nenhuma conta SIMKL livre | |
| 9 | [Painel](panel.md#testar-no-computador) | Pede senha; mostra o mesmo que `t status --pending` | |
| 10 | `t compare` | Nenhum filme ou série só no SIMKL; diferença apenas na série de numeração divergente | |

## Decidir
1. Quais itens antigos enviar, se algum.
2. Aceitar, rejeitar ou mudar os ADRs 0011, 0012 e 0013.
3. Quais branches mesclar e publicar. Dá para parar em qualquer um da lista.
