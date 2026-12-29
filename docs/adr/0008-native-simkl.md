# ADR-0008: Continuidade do worker diante do SIMKL nativo do Nuvio
- Estado: Aceito
- Data: 2026-12-29
- Responsáveis: mantenedor (decidido em 2026-12-29)
- Relacionados: [ADR-0001](0001-architecture.md)

## Contexto
O ADR-0001 não considerou que os clientes oficiais do Nuvio já têm integração com o SIMKL (evidência em [api-contracts](../api-contracts.md)).

## Alternativas consideradas
- **Só o nativo**: conectar o SIMKL em cada aparelho. Sem servidor, em tempo real; depende da versão de cada cliente.
- **Só o worker**: uma conexão central, independente de aparelho e player; atraso de polling, sem reassistidas, anime pendente.
- **Os dois**: o worker cobre falhas do nativo. A reconciliação evita reenviar o que o SIMKL já tem.

## Decisão
Manter o worker. Segundo o mantenedor, o nativo funciona, mas exige configurar e entrar na conta a cada TV nova. O worker mantém uma única conexão central com o SIMKL.

## Consequências e trade-offs
Código e credenciais ficam na VPS, e há atraso de polling. Se algum aparelho mantiver o nativo ligado, a reconciliação evita reenviar o que o SIMKL já tem.

## Evidências e lacunas
Não verificado: se um aparelho com o SIMKL nativo como fonte de progresso continua enviando o histórico ao Nuvio Sync.

## Validação e critérios de aceitação
Em um aparelho sem SIMKL configurado, assistir a um episódio e conferir em simkl.com após um ciclo.

## Gatilhos para revisão
O Nuvio passar a sincronizar a conexão com o SIMKL entre aparelhos.
