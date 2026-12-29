# ADR-0016: Levar do SIMKL para o Nuvio só o que faltar
- Estado: Aceito para desenvolvimento; a primeira escrita real exige outra autorização. Substitui o [ADR-0013](0013-reverse-sync.md)
- Data: 2026-12-29
- Responsáveis: mantenedor (aprovado em 2026-12-29)
- Relacionados: [ADR-0003](0003-sync-semantics.md), [ADR-0006](0006-identity.md), [ADR-0015](0015-addon-scrobble.md)

## Contexto
O ADR-0013 recusou o sentido inverso porque não havia diferença real entre os históricos. O scrobble cria uma: o SIMKL marca como assistido no stop a partir de 80%, e o Nuvio, a partir de 90%. O mantenedor também quer sincronização nos dois sentidos.

## Restrições e critérios
O histórico do Nuvio é a fonte de verdade: nenhuma linha existente pode ser alterada ou apagada. Sem ciclos, sem importação em massa e dentro das regras de consulta do SIMKL.

## Alternativas consideradas
- **Espelho completo, com remoções**: um erro em um lado apagaria o outro.
- **`min_progress=90` no scrobble**: elimina a diferença sem escrever no Nuvio, mas o mantenedor prefere os 80%.
- **Só acrescentar o que faltar**: cobre o caso real; o pior erro é um item a mais, que se desmarca no aplicativo.

## Decisão
A terceira, desligada por padrão e com simulação:
1. Só itens marcados no SIMKL **depois** de ligar. O antigo não é importado.
2. Só acrescentar chaves ausentes no Nuvio. Nunca atualizar, nunca remover.
3. Remoções não se propagam em nenhum sentido.
4. Só títulos que já existem no histórico daquele perfil ou que o scrobble acabou de identificar. Assim, o ID e a numeração gravados são os que o aplicativo usa, em vez de adivinhados.
5. Item desmarcado no Nuvio não volta: a chave removida é lembrada.
6. Conta, UUID e índice do perfil conferidos antes de cada escrita, com releitura depois.

## Consequências e trade-offs
- O worker passa a poder escrever na fonte de verdade.
- Título visto pela primeira vez fora do Nuvio não é levado, por causa do item 4. Isso pode ser ampliado depois, com evidência.
- Exige guardar o último instante lido do SIMKL e os títulos reproduzidos. São tabelas novas, versionadas à parte (`extensions`): versões anteriores as ignoram, e voltar a uma delas não exige restaurar o banco.
- Com o sentido ligado, itens desmarcados deixam de ser esquecidos após 30 dias.

## Implementação
`internal/sync/reverse.go`, com `REVERSE_MODE` em `off` (padrão), `preview` ou `send`. `SYNC_MODE=preview` impede qualquer escrita. O SIMKL é consultado no máximo a cada 15 minutos, e só com `/sync/activities` enquanto nada muda. Cada item proposto é convertido de volta pelas regras do sentido normal e só é aceito se levar ao mesmo item do SIMKL. Título que aparece no perfil com mais de um ID é recusado. Até 20 itens por vez. Desligar apaga o ponto de partida: o que for assistido com ele desligado não é levado depois.

## Evidências e lacunas
- SOURCE_VERIFIED: `sync_push_watched_items` é a função que TV e celular usam. É *upsert* e **substitui** data, título e tipo se a chave existir, daí a regra 2. Entre a leitura e a escrita há uma janela em que o aplicativo pode criar a mesma linha; a data seria trocada pela do SIMKL.
- SOURCE_VERIFIED: o item escrito volta ao worker como novo e é encontrado já assistido no SIMKL. Não há ciclo.
- Documentado pelo SIMKL: `/sync/activities` diz se algo mudou; `/sync/all-items?date_from=…&extended=full&episode_watched_at=yes` traz só as mudanças.
- UNVERIFIED: se a API hospedada do Nuvio se comporta como o self-host ao escrever; se os aplicativos abertos mostram o item sem reiniciar.

## Validação e critérios de aceitação
1. Testes simulados: chave existente intocada, item removido não volta, corrida, falha após a escrita, outro perfil intocado, sem ciclo.
2. Simulação com dados reais.
3. Um único item autorizado pelo mantenedor, com releitura e conferência na TV.

## Gatilhos para revisão
A escrita se comportar de forma diferente do self-host, ou qualquer linha existente ser alterada.
