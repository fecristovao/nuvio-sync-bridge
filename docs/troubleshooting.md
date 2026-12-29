# Problemas comuns

Comece por `bridge status`, que mostra o último erro de cada associação, e `bridge doctor`, que testa as integrações. Os erros trazem serviço, operação, tipo e código, nunca credenciais.

| Sintoma | Causa e ação |
|---|---|
| `baseline ausente` | Nunca foi criada, ou o volume foi perdido. Restaure o backup, ou crie outra: o que foi assistido no intervalo não será enviado. |
| `nuvio auth/password: invalid` | E-mail ou senha incorretos. |
| `o perfil N foi recriado`, `mudou do índice` ou `identidade ambígua` | O perfil não é mais o da associação. Nada é gravado. Rode `profiles` e revise. |
| `simkl … auth` ou `invalid_grant` | Autorização revogada ou sem uso por 180 dias. Rode `simkl-login`. |
| `autorização SIMKL: VENCIDA` em `status` | O worker renova um dia antes do fim; vencida, ele não conseguiu. Veja o erro no mesmo `status`; se a autorização foi recusada, rode `simkl-login`. |
| `renovação da autorização SIMKL adiada` no log | O SIMKL falhou ao renovar, mas a autorização atual ainda vale. Nova tentativa em 10 minutos. |
| `simkl … quota` | Cota diária esgotada, `client_id` incorreto ou bloqueio temporário (412). O worker espera sozinho. |
| `… contract` | A resposta mudou de formato. Nada é gravado. Compare com [api-contracts.md](api-contracts.md). |
| `histórico mudou durante a leitura` | Atividade no Nuvio durante a paginação. O próximo ciclo tenta de novo. |
| `outra execução está em andamento` | O worker e um comando manual coincidiram. Aguarde até 2 minutos. |
| `database or disk is full` | O banco chegou a 64 MiB ou o disco encheu. Nada novo é gravado no SIMKL. Veja o tamanho com `doctor`. |
| `escrita sem confirmação` | Queda durante a gravação. O próximo ciclo consulta o SIMKL antes de repetir. |

## Itens retidos

| Motivo | Significado |
|---|---|
| `anime_unmapped`, `special_unmapped` | Sem mapeamento confiável (ADR-0006). Vale para especiais e para anime sem ID do Kitsu ou do IMDb. |
| `anime_season` | Anime do Kitsu com temporada diferente de 1 ([ADR-0009](adr/0009-anime-kitsu.md)). |
| `anime_format` | O título é filme, especial ou clipe, ou o SIMKL não informa o formato. |
| `unknown_date` | O Nuvio não informou uma data plausível; não inventamos uma. |
| `title_unresolved`, `episode_unknown` | Ausente no catálogo do SIMKL. Nova tentativa em 24 h. |
| `numbering_unverified` | O SIMKL não liga o episódio a nenhum do TMDB, então não há como confirmar o número. Em anime: o SIMKL devolveu o histórico em um formato não documentado. Nova tentativa em 24 h. |
| `catalog_error` | O SIMKL respondeu algo inutilizável para este título. Nova tentativa em 24 h. |
| `numbering_divergent`, `id_mismatch` | SIMKL e TMDB numeram ou agrupam a série de forma diferente. Em anime: o título do SIMKL não declara o mesmo ID, ou TMDB e TVDB discordam do número ([ADR-0010](adr/0010-anime-imdb.md)). Abrir o anime por um catálogo do Kitsu evita o problema. |
| `write_unconfirmed` | O SIMKL aceitou, mas a releitura não mostrou. Repetido com espera crescente. |
| `write_rejected` | O SIMKL recusou o item. Nova tentativa em 24 h. |
| `invalid_id`, `unsupported_id`, `invalid_type`, `missing_episode`, `type_mismatch` | Dados do Nuvio insuficientes para identificar o item. |

## Série com muitos itens em `numbering_divergent`
Algumas séries, sobretudo desenhos com vários segmentos por episódio, têm uma numeração em cada catálogo. O worker não converte, pois marcaria episódios errados. `sync --backfill` mostra a contagem por título. Marque esses episódios direto no SIMKL.

## O item assistido na TV não aparece
1. `inspect-history --profile N` mostra o item? Se não, ele não chegou ao Nuvio Sync: confira login e perfil na TV.
2. Se mostra, a coluna de situação ou `sync` indica o motivo da retenção.
