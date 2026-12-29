# Nuvio Sync Bridge

Worker em Go que copia filmes e episódios **concluídos** do Nuvio Sync para o SIMKL, sem depender do aparelho ou do player.

> **Experimental.** Validado com contas reais na leitura e na escrita de um único episódio: veja [IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md).
>
> Os aplicativos oficiais do Nuvio têm integração própria com o SIMKL, configurada em cada aparelho. Este worker existe para conectar uma vez só: [ADR-0008](docs/adr/0008-native-simkl.md).

## Como funciona
A cada 5 minutos o worker verifica se o histórico do Nuvio mudou. Só quando há item novo ele chama o SIMKL: consulta o que já está assistido, grava o que falta e relê para confirmar.

| `SYNC_MODE` | Efeito |
|---|---|
| `preview` (padrão) | Mostra o plano. Não grava. |
| `future-only` | Grava só o que for assistido depois da baseline, criada com `sync --create-baseline`. |
| `backfill` | Grava também o histórico antigo. Exige `SYNC_BACKFILL_AUTHORIZED=true`. |

Ficam retidos, com motivo registrado: anime, especiais, IDs desconhecidos, datas ausentes e episódios cuja numeração diverge entre catálogos. Reassistidas, exclusões e progresso parcial não são sincronizados.

## Comandos
`doctor`, `profiles`, `inspect-history --profile N`, `simkl-login`, `status`, `sync [--apply] [--only CHAVE]`, `run`, `healthcheck`. Use `bridge help`.

## Documentação
- [Credenciais](docs/authentication.md)
- [Validação real](docs/live-validation.md)
- [Deploy](docs/deployment.md)
- [Operação](docs/operations.md)
- [Validação em produção](docs/production-validation.md)
- [Problemas comuns](docs/troubleshooting.md)
- [Contratos de API](docs/api-contracts.md)
- [Decisões](docs/adr/README.md)

## Desenvolvimento
```sh
go vet ./... && go test -timeout 60s ./...
docker build -t bridge .
```
