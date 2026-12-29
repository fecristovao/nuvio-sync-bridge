# Status da implementação

Atualizado em 2026-12-29. O último commit relevante é o topo da `main` (`git log`).

**Fase atual: 6, em andamento.** O hardening terminou. Em 2026-12-29, a leitura real funcionou nas duas APIs e **um** episódio foi gravado e confirmado no SIMKL. O worker contínuo rodou e reiniciou sem reenviar.

| Fase | Situação |
|---|---|
| 0 a 5 | Concluídas com simulações e contêiner local |
| 6.1 Hardening | Concluído |
| 6.2 Leitura real | Aprovada ([evidências](docs/api-contracts.md#validação-ao-vivo)) |
| 6.3 Primeira escrita real | Um episódio gravado e confirmado por releitura; repetição não reenviou. Conferido no site pelo mantenedor. Worker contínuo reiniciado com `docker restart`: 0 reenvios ([roteiro](docs/live-validation.md), etapa C) |
| 6.4 Deploy | Pré-lançamento [`v0.1.0-rc.1`](https://github.com/fecristovao/nuvio-sync-bridge/releases/tag/v0.1.0-rc.1) publicado com CI verde; imagem baixada sem login e executada. Preparado: [roteiro](docs/deployment.md) e [operação](docs/operations.md). **Não executado**; a escrita na VPS exige autorização |
| 6.5 Validação em produção | Não iniciada: [testes](docs/production-validation.md) |

## Hardening
Cada linha confirmada tem teste de regressão que falhava antes da correção (`internal/sync/hardening_test.go`, `internal/store/store_test.go`).

| Achado | Resultado | Correção |
|---|---|---|
| 3.1 Baseline desmarcada seria enviada em backfill | Confirmado | Sai da fila; volta à baseline se a mesma linha reaparecer; vira nova só com data nova. O cursor é conferido antes de cada escrita |
| 3.2 Preview contínuo não repetia após falha | Confirmado | O cursor só é lembrado após sucesso completo |
| 3.3 Perfil trocado entre verificação e leitura | Confirmado | UUID e índice conferidos após a leitura e antes de cada escrita; duplicidade interrompe |
| 3.3 Mistura de credenciais ou estado entre vínculos | Não reproduzido | Teste acrescentado |
| 3.4 Episódio sem ligação com o TMDB era aceito | Confirmado | Fica pendente (`numbering_unverified`) |
| 3.4 Série resolvida com outro ID do IMDb | Confirmado | Fica pendente (`id_mismatch`) |
| 3.2 Um título com resposta inválida travava o vínculo | Confirmado | O título é retido (`catalog_error`) e os demais seguem |
| 3.5 SQLite: limite, WAL, queda, falha persistente | Comportamento correto | Testes acrescentados. A limpeza nunca remove itens sincronizados nem vindos da baseline |
| 3.6 `doctor` lia só o cursor | Confirmado | Lê o histórico completo e consulta o SIMKL; novo comando `status` |

## Testes executados em 2026-12-29
Contra servidores simulados (`internal/fakes`), que **não comprovam integração real**, salvo a linha marcada como conta real.

| Verificação | Resultado |
|---|---|
| `gofmt`, `go vet`, `go test ./...` (Windows, Go 1.27.5) | Aprovados |
| `go test -race` (contêiner `golang:1.27.5`) | Aprovado |
| `govulncheck` v1.11.0 | Nenhuma vulnerabilidade |
| Build da imagem | Aprovado |
| Contêiner somente leitura, sem root, 128 MB: baseline, escrita, `docker kill`, reinício, `status`, `doctor`, parada | Aprovado; 1 escrita, nenhuma repetida |
| Memória com 5.000 itens, em espera | 11 MiB (medida pontual na máquina de desenvolvimento, não o pico nem a VPS) |
| Banco com 20.000 itens | 7,9 MiB (teto: 64 MiB) |
| `docker compose config` e `docker stack config` | Aprovados |
| Migração do volume entre contêineres, com dados fictícios | Aprovada; dono e permissão preservados |
| Compose real: volume externo ausente bloqueia, `down -v` preserva, limites, reinício e senha com `#` e `$` | Aprovado, sem iniciar o worker |
| **Conta real**: worker em espera, histórico com mais de 1.800 itens | 9,3 MiB, 0% de CPU (medida pontual na máquina de desenvolvimento) |

Falhas encontradas no caminho: o CI da `main` em `e9536e8` falhou por um teste que exigia tamanho exato do banco, já corrigido; e uma corrida de dados em um teste novo, também corrigida.

## Contratos
Leitura nas duas APIs e escrita de um episódio confirmadas ao vivo. Ver [docs/api-contracts.md](docs/api-contracts.md#validação-ao-vivo).

## Pendências do mantenedor
1. Executar o [deploy](docs/deployment.md) em `preview` e autorizar `future-only`.
2. Histórico antigo: decidir depois. A simulação de backfill não cobriu tudo; na parte avaliada, quase tudo já está no SIMKL.

## Riscos e limitações
- Anime e especiais ficam pendentes. O anime do Kitsu tem solução aprovada (ADR-0009), ainda não implementada. Reassistidas não são enviadas.
- A numeração de origem do Nuvio não é informada na linha. Se o addon usar uma ordem diferente da do TMDB, um episódio trocado pode passar. Conferir na validação real.
- Exigir ligação com o TMDB pode reter episódios legítimos, principalmente recém-lançados. A proporção só será conhecida com dados reais.
- Entre a última conferência do perfil e a escrita resta uma janela de milissegundos, que a API não permite eliminar.
- Não encontramos política publicada para clientes externos na API hospedada do Nuvio.

## Próxima ação
Deploy assistido em `preview`. Depois da validação em produção, implementar o [ADR-0009](docs/adr/0009-anime-kitsu.md).
