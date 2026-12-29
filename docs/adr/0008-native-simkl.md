# ADR-0008: Continuidade do worker diante do SIMKL nativo do Nuvio
- Estado: Proposto
- Data: 2026-12-29
- Responsáveis: mantenedor (decisão pendente)
- Relacionados: [ADR-0001](0001-architecture.md)

## Contexto
O ADR-0001 não considerou que os clientes oficiais do Nuvio já têm integração com o SIMKL (evidência em [api-contracts](../api-contracts.md)).

## Alternativas consideradas
- **Só o nativo**: conectar o SIMKL em cada aparelho. Sem servidor, em tempo real; depende da versão de cada cliente.
- **Só o worker**: uma conexão central, independente de aparelho e player; atraso de polling, sem reassistidas, anime pendente.
- **Os dois**: o worker cobre falhas do nativo. A reconciliação evita reenviar o que o SIMKL já tem.

## Decisão
Proposta: testar o nativo na TV antes de colocar o worker em produção. Se cobrir o uso, o worker é desnecessário.

## Consequências e trade-offs
Escolher o nativo encerraria este projeto. Escolher o worker mantém código e credenciais na VPS.

## Evidências e lacunas
Não verificado: a versão instalada nos aparelhos inclui a integração e ela registra episódios na TV.

## Validação e critérios de aceitação
Conectar o SIMKL no Nuvio da TV, assistir a um episódio e conferir em simkl.com.

## Gatilhos para revisão
Resultado do teste acima.
