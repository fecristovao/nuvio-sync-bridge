# ADR-0007: Estado em SQLite no volume do serviço
- Estado: Proposto
- Data: 2026-12-29
- Responsáveis: mantenedor (aprovação pendente)
- Relacionados: substituiria o [ADR-0004](0004-state.md)

## Contexto
O ADR-0004 propõe o Redis existente, mas exige confirmar DNS, ACL, persistência e eviction. Nada disso foi confirmado. A baseline do modo future-only não pode sumir em silêncio.

## Restrições e critérios
Durabilidade, uma réplica (ADR-0001), pouca memória, nenhuma mudança em serviços existentes.

## Alternativas consideradas
- **Redis existente**: sem processo novo, mas a durabilidade depende de configuração alheia; eviction poderia apagar a baseline. Acopla o worker à rede do Dokploy.
- **Redis dedicado**: isola, mas acrescenta processo e memória na VPS.
- **SQLite em volume**: transações duráveis, sem rede; o lock só vale para processos que compartilham o volume.

## Decisão
Propor SQLite (`modernc.org/sqlite`, sem CGO) em `/data`, com WAL e `synchronous=FULL`. Lock por lease com dono e expiração em linha transacional. Tokens do SIMKL ficam no mesmo arquivo, com permissão 0600. O motor depende de uma interface, então um adapter Redis continua possível.

## Consequências e trade-offs
- Não exige Redis. Exige volume local; NFS não é suportado.
- Mais de uma réplica em nós distintos não é suportada.
- O volume contém histórico pessoal e tokens: precisa de backup e acesso restrito.
- Perda do volume bloqueia future-only até nova baseline explícita.

## Evidências e lacunas
Consumo de memória precisa ser medido na VPS.

## Validação e critérios de aceitação
Testes de reinício, lock concorrente, perda de estado e indisponibilidade do arquivo.

## Gatilhos para revisão
Necessidade de várias réplicas, ou confirmação de um Redis durável com `noeviction`.
