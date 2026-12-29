# ADR-0009: Sincronizar anime identificado pelo Kitsu
- Estado: Aceito
- Data: 2026-12-29
- Responsáveis: mantenedor (aprovado em 2026-12-29; implementação só depois da entrada em produção)
- Relacionados: [ADR-0006](0006-identity.md), que exige mapeamento confiável para enviar anime

## Contexto
Hoje todo anime fica retido (`anime_unmapped`). No histórico real validado, cerca de um quinto dos itens é anime, e **todos** usam `kitsu:ID` com temporada 1.

## Restrições e critérios
Não adivinhar numeração, não casar por título e não marcar temporada ou série inteira.

## Alternativas consideradas
- **Manter retido**: sem risco, mas anime nunca chega ao SIMKL.
- **IDs do TMDB/TVDB com `use_tvdb_anime_seasons`**: exige saber de qual catálogo vem a numeração, o que o Nuvio não informa.
- **ID nativo de anime com número corrido**: o SIMKL documenta relação 1:1 entre IDs nativos e seus títulos, e pede só o número do episódio, sem temporada.

## Decisão
Adotar a terceira, somente para `kitsu:` e episódios. Enviar apenas se **todas** as condições valerem:
1. A linha tem temporada 1 e episódio ≥ 1.
2. `/redirect` com o ID do Kitsu leva a um título do catálogo de anime.
3. `GET /anime/{id}` declara o mesmo ID do Kitsu.
4. `GET /anime/episodes/{id}` lista esse número como `type: episode`.

A escrita usa `anime[]` com `ids.simkl` e `episodes[]` com número e `watched_at`, sem temporada, e é confirmada por releitura como as demais. Continuam retidos: especiais, filmes de anime, outra temporada, qualquer condição não atendida, e `mal:`, `anilist:` e `anidb:`, dos quais não há amostra real.

## Consequências e trade-offs
- Mais um formato de escrita e de leitura para manter.
- Itens antigos seguem na baseline; só um backfill os enviaria.

## Evidências e lacunas
- SOURCE_VERIFIED: guia de anime do SIMKL (`/guides/anime`, Path B), `/anime/episodes/{id}` e `/redirect`, em [api-contracts](../api-contracts.md) S1.
- UNVERIFIED: com qual número de temporada `/sync/watched` devolve episódios de anime; se o Kitsu e o SIMKL dividem igualmente todos os títulos do histórico.

## Validação e critérios de aceitação
Testes locais de cada condição; simulação real sem escrita, conferindo alguns títulos conhecidos; depois, com autorização, um único episódio.

## Gatilhos para revisão
Surgirem linhas com outros IDs de anime, ou divergência de episódios em um título conferido.
