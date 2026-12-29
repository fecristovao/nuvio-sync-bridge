# Status da implementação

Atualizado em 2026-12-29. Código em `main`; o último commit relevante é o topo do branch (`git log`).

**Fase atual: 6, bloqueada por credenciais e autorização.** Não é um produto validado: nenhuma conta real foi usada.

| Fase | Gate | Situação |
|---|---|---|
| 0 Investigação | Contratos com evidências e lacunas | Concluída |
| 1 Fundação | Build e testes básicos | Concluída |
| 2 Nuvio | Testes locais; leitura real | Testes locais aprovados; **leitura real bloqueada** |
| 3 SIMKL | Contratos e testes locais | Concluída com simulações |
| 4 Motor | Falhas, reinício, duplicidade | Concluída com simulações |
| 5 Deploy | Imagem construída e executada em teste | Concluída localmente; CI em execução na `main`; workflow de release ainda não executado |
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
| Banco com 20.000 itens | 7,9 MiB; estabiliza em 9,4 MiB após ciclos repetidos de limpeza e recarga (teto: 64 MiB) |
| `docker compose config` e `docker stack config` | Aprovados |

Falhas encontradas e corrigidas no caminho: a primeira execução do CI na `main` (`e9536e8`) falhou por um teste de tamanho do banco que exigia igualdade exata de páginas; um teste de timeout que travava, e dois testes do motor com dados de simulação inconsistentes.

## Contratos
Ao vivo, apenas o documento público de descoberta do Nuvio. O restante é `SOURCE_VERIFIED`: ver [docs/api-contracts.md](docs/api-contracts.md).

## Bloqueios e decisões do mantenedor
Decididos em 2026-12-29: worker mantido (ADR-0008) e SQLite com limite de armazenamento (ADR-0007).

Pendentes:
1. Conta Nuvio com senha e app SIMKL AUTH V2 para a Fase 6.
2. Autorização para a primeira escrita real e para o deploy.

## Limitações conhecidas
- Anime e especiais ficam pendentes.
- Uso de clientes externos na API hospedada do Nuvio não tem política publicada que tenhamos encontrado.

## Próximas ações
1. Seguir a validação em [docs/deployment.md](docs/deployment.md).
2. Registrar os contratos observados ao vivo e medir CPU e memória na VPS.
