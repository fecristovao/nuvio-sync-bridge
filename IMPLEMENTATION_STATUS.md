# Status da implementação

Atualizado em 2026-12-29. Branch `feat/bridge-mvp`; o último commit relevante é o topo do branch (`git log`).

**Fase atual: 6, bloqueada por credenciais e autorização.** Não é um produto validado: nenhuma conta real foi usada.

| Fase | Gate | Situação |
|---|---|---|
| 0 Investigação | Contratos com evidências e lacunas | Concluída |
| 1 Fundação | Build e testes básicos | Concluída |
| 2 Nuvio | Testes locais; leitura real | Testes locais aprovados; **leitura real bloqueada** |
| 3 SIMKL | Contratos e testes locais | Concluída com simulações |
| 4 Motor | Falhas, reinício, duplicidade | Concluída com simulações; ADR-0007 aguarda aprovação |
| 5 Deploy | Imagem construída e executada em teste | Concluída localmente; workflows do GitHub ainda não executados; o CI roda ao abrir o PR ou ao chegar em `main` |
| 6 Validação real | Ponta a ponta comprovada | **Não iniciada** |

## Testes executados em 2026-12-29
Todos contra servidores simulados (`internal/fakes`). **Não comprovam integração real.**

| Verificação | Resultado |
|---|---|
| `gofmt -l .` e `go vet ./...` | Sem apontamentos |
| `go test -timeout 60s ./...` (Windows, Go 1.27.5) | Aprovado |
| `go test -race -timeout 120s ./...` (contêiner `golang:1.27.5`) | Aprovado |
| `govulncheck` v1.11.0 | Nenhuma vulnerabilidade |
| `docker build` | Aprovado, 22,8 MB |
| Contêiner somente leitura, UID 65532, sem capabilities, 128 MB: login, baseline, doctor, run, healthcheck, parada e reinício | Aprovado; 1 escrita, nenhuma repetida após reinício |
| Memória com 5.000 itens, worker em espera | 11 MiB (medida pontual na máquina de desenvolvimento, não o pico nem a VPS) |
| `docker compose config` e `docker stack config` | Aprovados |

Falhas encontradas e corrigidas no caminho: um teste de timeout que travava, e dois testes do motor com dados de simulação inconsistentes.

## Contratos
Ao vivo, apenas o documento público de descoberta do Nuvio. O restante é `SOURCE_VERIFIED`: ver [docs/api-contracts.md](docs/api-contracts.md).

## Bloqueios e decisões do mantenedor
1. [ADR-0008](docs/adr/0008-native-simkl.md): o Nuvio já tem SIMKL nativo. O worker ainda é necessário?
2. [ADR-0007](docs/adr/0007-sqlite-state.md): aprovar SQLite no lugar do Redis.
3. Conta Nuvio com senha e app SIMKL AUTH V2 para a Fase 6.
4. Autorização para a primeira escrita real e para o deploy.

## Limitações conhecidas
- Anime e especiais ficam pendentes.
- Uso de clientes externos na API hospedada do Nuvio não tem política publicada que tenhamos encontrado.

## Próximas ações
1. Testar o SIMKL nativo na TV.
2. Se o worker continuar, seguir a validação em [docs/deployment.md](docs/deployment.md).
3. Registrar os contratos observados ao vivo e medir CPU e memória na VPS.
