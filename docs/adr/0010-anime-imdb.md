# ADR-0010: Sincronizar anime identificado pelo IMDb
- Estado: Aceito
- Data: 2026-12-29
- Responsáveis: mantenedor (aprovado em 2026-12-29)
- Relacionados: [ADR-0006](0006-identity.md), [ADR-0009](0009-anime-kitsu.md), que cobre só o Kitsu e continua valendo

## Contexto
Em produção apareceu um anime gravado pelo Nuvio com ID do IMDb, como uma série comum. O SIMKL o resolve para o catálogo de anime, e o worker o retém (`anime_unmapped`). O ID depende do catálogo em que o usuário abriu o título, então isso vai se repetir.

## Restrições e critérios
Não adivinhar numeração nem casar por título. O Nuvio não diz de qual catálogo vem o número do episódio.

## Alternativas consideradas
- **Manter retido**: sem risco, mas anime aberto por catálogo comum nunca chega ao SIMKL.
- **`shows[]` com `use_tvdb_anime_seasons`**: o SIMKL converte sozinho, mas supõe numeração do TVDB e pode gravar em um título diferente do que relemos.
- **Conferir o par nos dois catálogos**: `/anime/episodes/{id}` informa temporada e número de cada episódio no TMDB e no TVDB.

## Decisão
Adotar a terceira, só para IMDb. Enviar se **todas** valerem:
1. `/redirect` leva a um título de anime em formato de série, que declara o mesmo IMDb.
2. Exatamente um episódio comum desse título tem, no TMDB **e** no TVDB, a mesma temporada e o mesmo número da linha do Nuvio.

A escrita e a releitura usam o número próprio do SIMKL, como no ADR-0009. O resto continua retido com motivo.

## Consequências e trade-offs
- Exige mais que a regra de séries, que compara só com o TMDB, porque os catálogos divergem mais em anime.
- Anime dividido em partes: o IMDb leva sempre à primeira. As seguintes ficam retidas.
- Numeração longa e contínua: quase tudo fica retido.
- Para esses casos, abrir o anime por um catálogo do Kitsu continua sendo o caminho.

## Evidências e lacunas
Catálogo público consultado em 2026-12-29:
- *Death Note* (SIMKL 40190): 37 episódios comuns, os 37 com o mesmo par no TMDB e no TVDB.
- *Shingeki no Kyojin*: o IMDb com S3E13 leva ao título da primeira temporada, que não contém esse episódio.
- *One Piece*: só 8 de 1.184 episódios têm pares iguais nos dois catálogos.
- UNVERIFIED: escrita de anime, de qualquer origem.

## Validação e critérios de aceitação
Testes locais de cada condição, incluindo anime dividido e contínuo; simulação real; uma única escrita autorizada.

## Notas de implementação
- Motivos de retenção: `numbering_divergent` se só um catálogo concorda ou se há mais de um episódio com o par; `episode_unknown` se nenhum concorda.
- O mesmo episódio pode chegar por Kitsu e por IMDb. Só um é enviado; o outro é reconhecido no ciclo seguinte.
- O título em cache pela `v0.1.0-rc.1` não é reaproveitado, pois ela não conferia o IMDb declarado.
- Simulação real em 2026-12-29: os 37 itens que motivaram este ADR foram planejados, todos para o título correto. Depois, uma escrita real autorizada foi confirmada por releitura, o que resolve a lacuna acima.

## Gatilhos para revisão
O Nuvio passar a informar a origem da numeração, ou surgir divergência em um título conferido.
