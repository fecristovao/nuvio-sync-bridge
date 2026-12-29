# ADR-0004: Redis compartilhado e isolamento
- Estado: Proposto
- Data: 2026-12-29
- Relacionados: alternativa em avaliação no [ADR-0007](0007-sqlite-state.md)

## Contexto
Redis já existe na VPS; persistência, DNS, ACL, DB e eviction não foram confirmados.
## Alternativas
Redis existente, SQLite em volume persistente, Redis dedicado.
## Decisão proposta
Reutilizar Redis com namespace nuvio-sync-bridge:v1:, chaves por associação, lock com ownership e expiração, renovação e liberação atômica. Não usar FLUSHDB, FLUSHALL ou KEYS. Não presumir DB livre. Estado perdido exige reconciliação; baseline perdida bloqueia future-only até recuperação ou aprovação explícita.
## Consequências
Dependência de persistência e disponibilidade do Redis; não guardar segredos em chaves.
## Validação
Confirmar DNS, ACL, persistência e eviction; testar locks e perda de estado. Se inadequado, registrar ADR substituto para SQLite ou alternativa.
