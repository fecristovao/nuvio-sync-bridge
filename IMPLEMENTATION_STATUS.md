# Status da implementação

Atualizado em 2026-12-29. Branch `feat/live-validation`, a partir da `main` em `e9536e8`; o último commit relevante é o topo do branch (`git log`).

**Fase atual: 6, em andamento.** O hardening terminou. Em 2026-12-29, a leitura real funcionou nas duas APIs e **um** episódio foi gravado e confirmado no SIMKL. Faltam a conferência no site e o worker contínuo com reinício.

| Fase | Situação |
|---|---|
| 0 a 5 | Concluídas com simulações e contêiner local |
| 6.1 Hardening | Concluído |
| 6.2 Leitura real | Aprovada ([evidências](docs/api-contracts.md#validação-ao-vivo)) |
| 6.3 Primeira escrita real | Um episódio gravado e confirmado por releitura; repetição não reenviou. Pendentes: conferência no site, ciclo sem filtro e reinício ([roteiro](docs/live-validation.md), etapa C, passos 7, 9 e 10) |
| 6.4 Deploy | **Bloqueado**: exige 6.3 e autorização |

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
Todos contra servidores simulados (`internal/fakes`). **Não comprovam integração real.**

| Verificação | Resultado |
|---|---|
| `gofmt`, `go vet`, `go test ./...` (Windows, Go 1.27.5) | Aprovados |
| `go test -race` (contêiner `golang:1.27.5`) | Aprovado |
| `govulncheck` v1.11.0 | Nenhuma vulnerabilidade |
| Build da imagem | Aprovado |
| Contêiner somente leitura, sem root, 128 MB: baseline, escrita, `docker kill`, reinício, `status`, `doctor`, parada | Aprovado; 1 escrita, nenhuma repetida |
| Memória com 5.000 itens, em espera | 11 MiB (medida pontual na máquina de desenvolvimento, não o pico nem a VPS) |
| Banco com 20.000 itens | 7,9 MiB (teto: 64 MiB) |
| `docker compose config` | Aprovado |

Falhas encontradas no caminho: o CI da `main` em `e9536e8` está **vermelho** por um teste que exigia tamanho exato do banco, corrigido neste branch; e uma corrida de dados em um teste novo, também corrigida.

## Contratos
Leitura nas duas APIs e escrita de um episódio confirmadas ao vivo. Ver [docs/api-contracts.md](docs/api-contracts.md#validação-ao-vivo).

## Pendências do mantenedor
1. Conferir em simkl.com o episódio, a data e a ausência de outras mudanças.
2. Merge deste branch na `main` e, depois da validação, deploy.

## Riscos e limitações
- Anime e especiais ficam pendentes. Reassistidas não são enviadas.
- A numeração de origem do Nuvio não é informada na linha. Se o addon usar uma ordem diferente da do TMDB, um episódio trocado pode passar. Conferir na validação real.
- Exigir ligação com o TMDB pode reter episódios legítimos, principalmente recém-lançados. A proporção só será conhecida com dados reais.
- Entre a última conferência do perfil e a escrita resta uma janela de milissegundos, que a API não permite eliminar.
- Não encontramos política publicada para clientes externos na API hospedada do Nuvio.

## Próxima ação
Concluir a etapa C de [docs/live-validation.md](docs/live-validation.md): worker contínuo, reinício e medição de CPU e memória.
