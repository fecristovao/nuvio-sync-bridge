# ADR-0014: Avisos de falha por webhook
- Estado: Aceito
- Data: 2026-12-29
- Responsáveis: agente, no ciclo de desenvolvimento autorizado pelo mantenedor
- Relacionados: [ADR-0001](0001-architecture.md), [ADR-0011](0011-admin-panel.md)

## Contexto
Se uma credencial for recusada ou uma API ficar fora, o worker registra no log e continua tentando. Ninguém percebe até notar a falta de itens no SIMKL.

## Restrições e critérios
Sem serviço novo na VPS, sem porta aberta, desligado por padrão e sem vazar credenciais.

## Alternativas consideradas
- **Só log e painel**: exige que alguém vá olhar.
- **E-mail**: exige servidor e mais uma senha.
- **Webhook**: um POST para um serviço que a pessoa já usa.

## Decisão
`ALERT_URL` recebe um aviso quando um vínculo falha por `ALERT_AFTER` (1 h por padrão) e outro quando volta. Webhook do Discord recebe JSON; qualquer outro endereço recebe texto puro, o formato do ntfy.

## Consequências e trade-offs
- O nome do vínculo e a mensagem de erro vão para um terceiro. Títulos assistidos, não.
- O endereço é uma credencial: não aparece em log nem em erro.
- Se o próprio contêiner parar, não há aviso. Isso cabe ao Dokploy.
- O estado do aviso fica na memória: reiniciar durante uma falha recomeça a contagem.

## Validação e critérios de aceitação
Um aviso por interrupção; falha curta não avisa; aviso não entregue é repetido no ciclo seguinte. Falha ao avisar nunca interrompe a sincronização.

## Gatilhos para revisão
Avisos em excesso ou necessidade de outro formato.
