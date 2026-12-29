# ADR-0013: Não sincronizar do SIMKL para o Nuvio por enquanto
- Estado: Proposto
- Data: 2026-12-29
- Responsáveis: aguardando decisão do mantenedor
- Relacionados: [ADR-0003](0003-sync-semantics.md) (sentido único), [ADR-0006](0006-identity.md)

## Contexto
O roadmap prevê integrações reversas. Elas exigiriam gravar no histórico do Nuvio, a fonte de verdade, o que hoje o worker nunca faz.

## Restrições e critérios
Não alterar nem perder o histórico do Nuvio, não criar ciclos e respeitar as regras de consulta do SIMKL.

## Alternativas consideradas
- **Sincronizar nos dois sentidos**: cobre o que for marcado só no SIMKL; é a única em que um erro nosso pode danificar a fonte de verdade.
- **Importação manual, de uma vez**: mesma escrita, com simulação e confirmação, sem ciclo contínuo.
- **Só comparar**: mostra a diferença; quem decide marca no Nuvio.

## Decisão proposta
Adotar a terceira, com `bridge compare`. Reavaliar a segunda se a comparação passar a mostrar diferenças reais.

## Consequências e trade-offs
- O worker continua incapaz de escrever no Nuvio.
- O que for marcado só no SIMKL não chega ao Nuvio sozinho.

## Evidências e lacunas
Conta real, só leitura, em 2026-12-29: 1.251 itens nos dois lados; nenhum filme e nenhuma série só no SIMKL. Os 58 episódios de diferença são todos de uma série cuja numeração [já se sabe divergente](../api-contracts.md#validação-ao-vivo). Ficaram fora da comparação 15 títulos de anime e 154 episódios que o SIMKL conta sem listar.

SOURCE_VERIFIED no código do servidor self-host do Nuvio:
- `sync_push_watched_items` faz *upsert*: se a linha já existe, **substitui data, título e tipo**. Uma importação só poderia enviar chaves ausentes.
- Cada escrita gera um evento e move o cursor. O worker leria o item como novo, mas o encontraria já assistido no SIMKL, sem reenviar.
- `sync_delete_watched_items` apaga pela chave. Não há motivo para usá-la.

Nos documentos do SIMKL: consulta periódica só com `/sync/activities` antes e `date_from` depois; baixar a biblioteca inteira em um temporizador é proibido.

UNVERIFIED: se a API hospedada do Nuvio se comporta como o self-host nas escritas; se ela aceita escritas de clientes externos. Outros trackers, como o Trakt, não foram investigados.

## Validação e critérios de aceitação
`compare` não faz nenhuma escrita nos dois serviços e confere conta e perfil antes de mostrar o resultado.

## Notas de implementação
`compare` está em `feat/compare` para avaliação, antes da decisão. Sem mesclar nem publicar. Ele baixa a biblioteca inteira do SIMKL, por isso só roda quando alguém o executa.

## Gatilhos para revisão
`compare` mostrar itens que faltam de fato, ou uso regular de outro aplicativo que marque direto no SIMKL.
