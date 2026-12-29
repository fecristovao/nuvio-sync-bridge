# Status da implementação

Atualizado em 2026-12-29. O último commit relevante é o topo da `main`. Em produção: `v0.1.0-rc.5`, com scrobble em `send` e sem alertas.

**Fase atual: 15.** O bridge roda na VPS em `future-only`, com filmes, episódios e anime gravados automaticamente. As fases 8 a 12 saíram na `v0.1.0-rc.3`; as fases 13 e 14, na `v0.1.0-rc.4`, em produção desde 2026-12-29; a fase 15, na `v0.1.0-rc.5`, em produção no mesmo dia. A Fase 6 segue aberta até concluir os testes de produção.

| Fase | Situação |
|---|---|
| 0 a 5 | Concluídas com simulações e contêiner local |
| 6.1 Hardening | Concluído |
| 6.2 Leitura real | Aprovada ([evidências](docs/api-contracts.md#validação-ao-vivo)) |
| 6.3 Primeira escrita real | Um episódio gravado e confirmado por releitura; repetição não reenviou. Conferido no site pelo mantenedor. Worker contínuo reiniciado com `docker restart`: 0 reenvios ([roteiro](docs/live-validation.md), etapa C) |
| 6.4 Deploy | `v0.1.0-rc.1` [publicada](https://github.com/fecristovao/nuvio-sync-bridge/releases/tag/v0.1.0-rc.1) e instalada na VPS, [dentro da stack existente](docs/deployment.md#alternativa-dentro-de-uma-stack-existente). `doctor` sem falhas |
| 6.5 Validação em produção | Em aberto: [testes](docs/production-validation.md). Baseline criada e `future-only` ativo; 6 itens novos sincronizados (5 filmes e 1 episódio) |
| 7 Anime (Kitsu e IMDb) | Código e testes locais prontos. [Leitura real](docs/anime-validation.md) aprovada: os 403 itens já estavam no SIMKL. Um episódio gravado e confirmado; repetição recusada |
| 8 Backfill seletivo | Código e testes locais prontos. Simulação real completa, também na VPS; nenhuma escrita real |
| 9 Estabilidade | Código e testes locais prontos. Falta ver uma renovação real |
| 10 Gerador de vínculos | [ADR-0012](docs/adr/0012-dynamic-bindings.md). Testes locais prontos; com a conta real, só lendo, gerou uma linha equivalente à em uso |
| 11 Painel | [ADR-0011](docs/adr/0011-admin-panel.md). Testes locais prontos e conferido no navegador, na máquina de desenvolvimento. Não testado na VPS |
| 12 Sentido inverso | Só investigação e o comando de leitura `compare`. O [ADR-0013](docs/adr/0013-reverse-sync.md), depois substituído pelo 0016, decidiu não gravar no Nuvio: a comparação real não achou nada faltando |
| 13 Avisos e backup | [ADR-0014](docs/adr/0014-alerts.md): Telegram, Discord ou ntfy. Testes com servidores simulados e contêiner local. Nenhum aviso real enviado. `backup` testado na VPS com o worker em execução |
| 14 Scrobble | Etapa 1, só ouvir: [ADR-0015](docs/adr/0015-addon-scrobble.md). Verificado em 2026-12-29 com PC e TV reais ([aparelhos](docs/scrobble.md#aparelhos-testados)); faltam celular, anime e fim do vídeo. Não grava no SIMKL |
| 15 Scrobble, envio | Etapa 2 na `v0.1.0-rc.5`: `SCROBBLE_MODE` em `log`, `preview` ou `send`. Em 2026-12-29, simulação com conta real identificou filme, episódio e anime sem gravar. Primeiro envio real no mesmo dia, autorizado, com um episódio na TV: 7 chamadas aceitas e nenhuma duplicata. Faltam a saída entre 80% e 90%, filme e anime |
| 16 SIMKL para o Nuvio | [ADR-0016](docs/adr/0016-reverse-additions.md) aceito. Código e testes locais prontos, desligado por padrão ([guia](docs/reverse.md)). Em 2026-12-29, simulação com conta real, só leitura: 58 candidatos, todos de uma série com numeração divergente e todos recusados; nada faltava no Nuvio. A `v0.1.0-rc.5` abriu o banco novo. Nenhuma escrita real no Nuvio; ela exige autorização |

## Evidências da VPS
Atualização para a `v0.1.0-rc.4` feita pelo mantenedor e verificada por SSH em 2026-12-29: `version`, `status` e `doctor` sem falhas, estado preservado (baseline 1843, 49 sincronizados, 1 retido por `missing_episode`), primeiro ciclo `ok` e 7,5 MiB de memória. No mesmo dia a VPS ficou fora do ar das 15:00 às 15:55 UTC; a causa não foi determinada e não há sinal de falta de memória, CPU ou disco nos registros.

Atualização para a `v0.1.0-rc.2` em `preview`, relatada pelo mantenedor em 2026-12-29: backup feito, baseline preservada, `doctor` sem falhas e 37 itens de anime planejados, como na simulação local. Depois, verificado por SSH no mesmo dia, só com leitura e autorizado pelo mantenedor: `v0.1.0-rc.2` em `future-only`; no primeiro ciclo, 37 itens de anime gravados e confirmados e 1 já presente. Nos ciclos seguintes, a cada 2 min por 55 min, nenhuma falha e nenhum reenvio. `doctor` sem falhas, 44 itens sincronizados, 1 retido (`missing_episode`), 8,4 MiB de memória, nenhum reinício e nenhuma porta aberta.

Relatadas pelo mantenedor em 2026-12-29. `doctor`: configuração, armazenamento, integridade, Nuvio (quatro perfis, histórico completo) e SIMKL sem falhas.

| Simulação | Itens |
|---|---|
| Candidatos | 1.844 |
| Já no SIMKL | 167 |
| Planejados | 33 |
| Adiados pelo limite por ciclo | 1.240 |
| `anime_unmapped` | 403 |
| `missing_episode` | 1 |

O histórico inteiro aparecer como candidato indica que, **naquele momento, não havia baseline na VPS**, ou que o modo era `backfill`. Depois disso, o `status` mostrou: `future-only`, baseline com 1.844 itens, 6 sincronizados e 38 retidos, todos de anime com ID do IMDb (dois títulos). Os logs confirmam 6 gravações do worker, nenhuma falha e ciclos a cada 2 min.

Código do topo de `feat/compare` testado na VPS em 2026-12-29, com autorização: imagem temporária, `SYNC_MODE=preview` e o volume da produção, com a `rc.2` em execução ao lado. `status`, `doctor`, `sync`, `sync --backfill`, `bindings` e `compare` deram os mesmos resultados do computador; a gravação foi recusada, como esperado. O backfill avaliou os 1.844 itens em cinco execuções de até 15 s. O worker em uso não falhou nem reiniciou. O painel não foi testado ali.

Backfill: em 2026-12-29, com autorização, um episódio antigo foi enviado pela VPS com `sync --apply --only`, confirmado por releitura, e a repetição foi recusada. Os outros 32 não serão enviados, por decisão do mantenedor.

Observado no backup: `docker pause` por 0,7 s deixa o contêiner como `unhealthy` até a verificação seguinte, em até 1 min.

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

## Testes da Fase 7, em 2026-12-29
Também contra servidores simulados.

| Verificação | Resultado |
|---|---|
| `gofmt`, `go vet`, `go test ./...`, `go test -race`, `govulncheck` v1.11.0, build da imagem | Aprovados |
| ID inexistente, título que não é anime, ID divergente, episódio inexistente, especial, filme, outra temporada | Retidos com o motivo, sem afetar os demais itens |
| Escrita ambígua, 429, 503 e timeout em cada chamada de anime | Recuperação sem envio duplicado |
| Releitura em formato desconhecido | Anime retido, sem novo envio |
| IMDb: par divergente, ausente ou repetido, título dividido, filme, IMDb diferente | Retidos com o motivo |
| Mesmo episódio por Kitsu e IMDb | Enviado uma vez |
| **Conta real**, só simulação: 44 itens novos | 6 já no SIMKL; 38 planejados, todos de anime com ID do IMDb; 0 retidos |
| Volume criado pela imagem publicada `0.1.0-rc.1` → versão nova → `rc.1` → versão nova | Baseline preservada; cada item enviado uma vez; sem mudança no banco |

## Testes da Fase 8, em 2026-12-29
Contra servidores simulados: `gofmt`, `go vet`, `go test ./...`, `go test -race`, `govulncheck` v1.11.0 e build da imagem aprovados. Cobrem cada filtro e seus limites de data, plano diferente do confirmado, gravação sem filtro, em `preview` ou sem baseline, limite por execução e o worker seguindo sem enviar o que é antigo.

**Conta real, só simulação**, com o histórico antigo inteiro (1.843 itens, em quatro execuções):

| Situação | Itens |
|---|---|
| Já no SIMKL | 1.485 |
| Planejados, em dois títulos | 33 |
| `numbering_divergent`, em dois títulos | 316 |
| `episode_unknown` | 8 |
| `missing_episode` | 1 |

A retenção por numeração está correta: ver [contratos](docs/api-contracts.md#validação-ao-vivo).

## Fase 9: estabilidade
| Achado | Correção |
|---|---|
| Uma falha passageira do SIMKL ao renovar a autorização, no último dia de validade, interrompia a sincronização, embora a autorização ainda valesse | Usa a atual e tenta renovar de novo em 10 minutos. Vencida ou recusada pelo servidor, a falha continua explícita |
| Não havia como ver as renovações das sessões, o que impedia concluir os testes 7 e 8 de produção | O log do worker as registra, sem credenciais, e `status` mostra a validade da autorização SIMKL |
| `sync --backfill` não dizia de quais títulos eram os retidos | Contagem por título e motivo |
| Se o histórico mudasse durante a gravação de um backfill, o resto era adiado sem avisar que o worker não o enviaria | Aviso para simular de novo e repetir |

O primeiro tem teste de regressão que falhava antes da correção. Contra servidores simulados: `gofmt`, `go vet`, `go test ./...`, `go test -race`, `govulncheck` v1.11.0 e build da imagem aprovados. No mesmo volume, `v0.1.0-rc.2` → versão nova → `rc.2` → versão nova: baseline preservada, cada item enviado uma vez e sem mudança no banco.

## Testes das Fases 10 a 12, em 2026-12-29
Contra servidores simulados: `gofmt`, `go vet`, `go test ./...`, `go test -race`, `govulncheck` v1.11.0 e build da imagem aprovados. Com a conta real, só leitura e em `preview`: `status`, `doctor`, `sync`, `sync --backfill`, `bindings`, `compare` e o painel deram o resultado esperado. Nada foi gravado no SIMKL nem no Nuvio.

Ensaio do worker contínuo, com a imagem em contêiner de 128 MB e servidores simulados. **Não substitui** os [testes em produção](docs/production-validation.md):

| Situação | Resultado |
|---|---|
| SIMKL fora do ar logo após a gravação, antes da confirmação | Falha registrada, contêiner saudável; confirmado depois, sem reenvio |
| Item novo com o SIMKL fora do ar | Enviado uma vez após a volta |
| Nuvio fora do ar, com `docker kill` | Falha registrada; recuperado sozinho após a volta |
| Autorização do SIMKL recusada | Renovada sem intervenção |
| `docker restart` | Nenhum reenvio |

Foram 3 itens novos e 3 gravações, com 4,5 MiB de memória ao final. A renovação da sessão do Nuvio não foi exercitada aqui, pois o encerramento forçado levou a um novo login; ela tem só teste automatizado.

A revisão do código achou e corrigiu um defeito: um backfill acima de `SYNC_MAX_WRITES` pedia para repetir a simulação sem fim. Agora segue em partes.

## Contratos
Leitura nas duas APIs e escrita de um episódio confirmadas ao vivo. Ver [docs/api-contracts.md](docs/api-contracts.md#validação-ao-vivo).

## Pendências do mantenedor
1. Decidir se os alertas pelo Telegram serão ligados ([passos](docs/operations.md)).
2. Concluir os [testes em produção](docs/production-validation.md).
3. Concluir os testes reais do [scrobble](docs/scrobble.md). Decidir o ADR-0016.

## Riscos e limitações
- Ficam pendentes: especiais, filmes de anime e, com ID do IMDb, partes seguintes de animes divididos e a maior parte dos de numeração contínua. Reassistidas não são enviadas.
- Anime: se o Kitsu e o SIMKL dividirem um título de formas diferentes e o número existir nos dois, o episódio errado pode passar. Só a conferência de títulos conhecidos mostra isso.
- Instalação na stack existente: risco de apagar o volume e de compartilhar segredos por `env_file` ([detalhes](docs/deployment.md#alternativa-dentro-de-uma-stack-existente)).
- A numeração de origem do Nuvio não é informada na linha. Se o addon usar uma ordem diferente da do TMDB, um episódio trocado pode passar. Conferir na validação real.
- Exigir ligação com o TMDB pode reter episódios legítimos, principalmente recém-lançados. A proporção só será conhecida com dados reais.
- Entre a última conferência do perfil e a escrita resta uma janela de milissegundos, que a API não permite eliminar.
- Não encontramos política publicada para clientes externos na API hospedada do Nuvio.

## Próxima ação
Atualizar a VPS e observar a primeira renovação da autorização do SIMKL, prevista para 2027-01-04. Depois: [roadmap](docs/ROADMAP.md).
