# Contratos de API

Estados (ADR-0002): `UNVERIFIED`, `SOURCE_VERIFIED` (documentação oficial ou código do upstream), `LIVE_VERIFIED` (observado no serviço real).
Investigação de 2026-12-29. Só os itens marcados `LIVE_VERIFIED`, na tabela ou em [Validação ao vivo](#validação-ao-vivo), foram observados em produção.

## Fontes

| ID | Fonte | Referência imutável | Tipo |
|---|---|---|---|
| N1 | [NuvioMedia/self-host](https://github.com/NuvioMedia/self-host/tree/30f156807ae77b2aec80b091b0d513841a25ab91) | `30f156807ae77b2aec80b091b0d513841a25ab91` | Oficial (backend) |
| N2 | [NuvioMedia/NuvioTV](https://github.com/NuvioMedia/NuvioTV/tree/9d4714d8791331c3f79a954c35aed888def9a1f9) | `9d4714d8791331c3f79a954c35aed888def9a1f9` | Oficial (cliente) |
| N3 | [haaihond/Trakt-Nuvio-Bridge](https://github.com/haaihond/Trakt-Nuvio-Bridge/blob/58af7c37a8e371e2ccc6e369627d650536372ba5/app.js) | `58af7c37a8e371e2ccc6e369627d650536372ba5` | Terceiros (secundária) |
| S1 | [api.simkl.org](https://api.simkl.org) e [openapi.json](https://api.simkl.org/openapi.json) | site versionado pelo fornecedor, lido em 2026-12-29 | Oficial |

O SHA de N3 foi confirmado como **commit** (2026-07-05) pela API do GitHub. O Apiary do SIMKL está obsoleto: o [README oficial](https://github.com/SIMKL/API/tree/7f790cc015c9090810dc52ded16a56fca56044de) aponta para S1.

## Nuvio

| Contrato | Estado | Evidência |
|---|---|---|
| `GET https://api.nuvio.tv/.well-known/nuvio` devolve `backend_url`, `publishable_key` e `capabilities.email_password_auth=true` | LIVE_VERIFIED | HTTP 200 em 2026-12-29; N1 `docs/client-configuration.md` |
| `POST /auth/v1/token?grant_type=password` com `{email,password}` | LIVE_VERIFIED | N3; Supabase Auth em N1 |
| `POST /auth/v1/token?grant_type=refresh_token` com `{refresh_token}` | SOURCE_VERIFIED | N3 |
| `POST /rest/v1/rpc/sync_pull_profiles` com `{}` | LIVE_VERIFIED; campo `uses_primary_addons` só SOURCE_VERIFIED | N1 `baseline.sql:2273` |
| `POST /rest/v1/rpc/sync_pull_watched_items` | LIVE_VERIFIED | N1 `baseline.sql:2493`, N2, N3 |
| `POST /rest/v1/rpc/sync_get_watched_items_delta_cursor` com `{p_profile_id}`, devolve um inteiro | LIVE_VERIFIED | N1 `baseline.sql:1996`, N2 |

Headers: `apikey` (chave publicável), `Authorization: Bearer`, `Content-Type: application/json`.
A chave publicável é configuração pública de cliente (N1). O worker a obtém pela descoberta; ela não é versionada aqui.

### Histórico assistido
- Linha: `id` uuid, `user_id` uuid, `content_id` text, `content_type` text, `title` text, `season` int|null, `episode` int|null, `watched_at` bigint, `created_at`, `profile_id` int.
- `watched_at` é **epoch em milissegundos** (cliente grava `System.currentTimeMillis()`). O servidor aceita `0` quando o cliente não informa data: tratamos como data desconhecida.
- Unicidade: `(user_id, content_id, season, episode, profile_id)`. Reassistir atualiza `watched_at`, não cria linha.
- Paginação: `p_page` começa em 1, `p_page_size`; `OFFSET/LIMIT`. O padrão do self-host limita respostas a 1000 linhas (`PGRST_DB_MAX_ROWS`); o cliente oficial usa 900. O limite do serviço hospedado é UNVERIFIED.
- Ordenação `watched_at DESC` **sem desempate**: páginas podem repetir ou pular linhas empatadas. O worker detecta repetição e mudança de cursor e descarta o snapshot.
- Cursor: maior `event_id` do perfil. Marcar e desmarcar geram evento, então ambos o movem (`baseline.sql:1660`, `:1996`). O worker o confere de novo antes de cada escrita.
- Conclusão: marcação manual, ou ≥ 90% de reprodução com duração ≥ 60 s (N1 `hosted_sync_updates.sql`). Progresso parcial fica em outra tabela, que não lemos.
- `content_id`: `tt…` (IMDb), `tmdb:`, `tvdb:`, `trakt:`, `simkl:`, `mal:`, `kitsu:`, `anilist:`, `anidb:` (N2 `TrackingMedia.kt`). Episódio usa o ID da série + `season`/`episode`.
- A numeração vem do addon de metadados do usuário; o provedor dela **não é informado** na linha.

### Identidade
- Conta: `user_id` (UUID de `auth.uid()`), presente em cada perfil.
- Perfil: `profile_index` 1–6 e `id` (UUID). O upsert preserva o UUID; apagar e recriar o perfil gera outro. Por isso a associação fixa os dois. O UUID é a identidade; o índice só seleciona a partição do histórico. `(user_id, profile_index)` é único no banco. O worker confere os dois antes e depois da leitura e antes de cada escrita.

### Lacunas
- Política formal para clientes externos, rate limits e duração de sessão do serviço hospedado: UNVERIFIED. Self-host: JWT de 7200 s e refresh token rotativo.

## SIMKL

Base `https://api.simkl.com`. Tudo abaixo é SOURCE_VERIFIED por S1; o que já foi observado está em [Validação ao vivo](#validação-ao-vivo).

| Contrato | Página em S1 |
|---|---|
| Toda chamada: query `client_id`, `app-name`, `app-version` + header `User-Agent` | `/conventions/headers` |
| `POST /oauth2/device` (form `client_id`, `scope=media:read media:write`) | `/api-reference/oauth2-device` |
| `POST /oauth2/token` (device_code e refresh_token) | `/api-reference/oauth2-tokens` |
| `GET /users/settings` → `account.id` (inteiro), `account.type` | `/api-reference/simkl/get-user-settings` |
| `GET /redirect?to=simkl&…` → 301; tipo e ID na URL do `Location` | `/api-reference/simkl/redirect` |
| `GET /tv/{id}` e `GET /tv/episodes/{id}` | `/api-reference/simkl/get-tv-episodes` |
| `POST /sync/watched?extended=episodes,specials` (até 100 itens) | `/api-reference/simkl/get-watched` |
| `POST /sync/history` | `/api-reference/simkl/add-to-history` |

### Autenticação
- Usar **AUTH V2**; a V1 será desligada por volta de abril de 2027. O registro do app é feito pelo usuário em <https://simkl.com/settings/developer/>, tipo "TV, devices & command line" (sem `client_secret`).
- Access token de 7 dias; refresh de 180 dias, deslizante e **não rotativo**. Renovar invalida o access token anterior: só um processo deve renovar, os outros releem o token salvo.
- Escopo com erro de grafia vira somente leitura sem aviso: conferir `scope` na resposta. Não existe sinal de recusa no device flow.
- `POST /sync/watched` só consulta, mas exige `media:write` porque tem corpo.

### Escrita
- `watched_at` em ISO-8601 UTC. **Se omitido, o servidor usa a hora atual**: nunca omitimos.
- **Série sem `seasons`/`episodes` marca a série inteira**; temporada sem `episodes` marca a temporada inteira. O payload sempre lista episódios.
- Sem ID resolvível, o SIMKL recorre a título/ano. Nunca enviamos título (ADR-0006).
- `201` não significa sucesso: verificar `not_found`. O worker confirma relendo `/sync/watched`.
- Repetir item já assistido não altera nada sem `allow_rewatch=yes`, que não usamos.

### Scrobble
Documentado em `/guides/scrobble` e `/api-reference/simkl/scrobble-*`; LIVE_VERIFIED em 2026-12-29, com um episódio: `start`, `pause`, `stop` abaixo de 80% (`action: pause`) e `409` no `stop` de item já marcado por `/sync/history` instantes antes. UNVERIFIED ao vivo: `stop` ≥ 80% que marca como assistido, filme, anime e `RATE_LIMIT`.
- `POST /scrobble/{start|pause|stop}` com `progress` (inteiro de 0 a 100) e `movie`, `show`+`episode` ou `anime`+`episode`. Anime usa `season: 1`. Resposta 201 com `action`.
- `stop` com `progress` ≥ 80 responde `scrobble` e marca como assistido; abaixo, `pause`. `start` finaliza a sessão anterior que passou de 80%.
- Uma chamada por ação do usuário, nunca periódica nem ao buscar outro ponto.
- `400 RATE_LIMIT`, em maiúsculas: trava de 20 s por usuário. `409` no `stop`: já finalizado há menos de 1 h; tratado como sucesso.
- Repetir algo já assistido não grava nada sem `allow_rewatch`, que não usamos.

### Limites e erros
- 10 GET/s e 1 POST/s. Cota diária por usuário: 500 (free), 1000 (PRO), 10000 (VIP); reinicia à meia-noite de Nova York. `/redirect` e catálogo não contam.
- `/redirect` não serve para mapear catálogos: acima de 1.000–10.000 chamadas/dia o app é bloqueado.
- Regras proíbem polling incondicional do SIMKL. O worker consulta o **Nuvio** periodicamente e só chama o SIMKL quando há item pendente.
- `429 rate_limit`: ~1 s. `429 user_limit_exceeded`: esperar `Retry-After`. `400 rate_limit`: trava curta de escrita. `412`: client_id inválido ou bloqueio temporário. `5xx`: backoff. `401`: renovar uma vez.
- `/oauth2/*` usa o envelope da RFC 6749, sem `code`.

### Numeração
- O SIMKL separa anime por cour e numera especiais por catálogo próprio. `/tv/episodes/{id}` informa também o par `tmdb` de cada episódio.
- `tmdb: null` significa que nenhum episódio do TMDB está ligado, não que os números coincidem.
- Política do worker: enviar só se o episódio existe no SIMKL **e** o SIMKL o liga ao mesmo número no TMDB. Sem ligação, divergência e especiais ficam pendentes. Anime segue regra própria, abaixo.
- `ids` da série traz os IDs principais. Se o IMDb ou o TMDB informado pelo Nuvio for outro, a série fica pendente. O campo `tvdb` pode ser um slug, por isso não é comparado.

### Anime
SOURCE_VERIFIED por S1 em `/guides/anime` (Path B), `/api-reference/simkl/get-anime`, `/get-anime-episodes` e `/redirect`. Leitura e escrita observadas [ao vivo](#validação-ao-vivo).
- `/redirect?kitsu=ID&type=anime` leva a `/anime/{id}`. IDs nativos de anime têm relação 1:1 com os títulos do SIMKL.
- `GET /anime/{id}`: `ids.kitsu` em texto e `anime_type` (`tv`, `movie`, `ova`, `ona`, `special`, `music video` ou nulo).
- `GET /anime/episodes/{id}`: cada episódio traz os pares `tmdb` e `tvdb` (temporada e número), usados para anime com ID do IMDb ([ADR-0010](adr/0010-anime-imdb.md)). Episódio comum **sem** `season`; especial com `type: special`, `season: 0` e número próprio, que pode repetir o de um comum.
- Escrita: `anime[]` com `ids` e `episodes[]`, sem temporada. O servidor converte `episodes[]` em temporada 1 (`/add-to-history`).
- Leitura: `/sync/all-items` mostra anime na temporada 1. `/sync/watched` com `type: anime` também (LIVE_VERIFIED; a documentação não traz exemplo). O worker aceita só a temporada 1 e retém o resto.

### Biblioteca
SOURCE_VERIFIED em `/api-reference/simkl/get-all-items` e lido ao vivo por `compare`.
- `GET /sync/all-items/{movies|shows|anime}`: `{}` ou `null` quando vazio. Episódios só com `extended=full` e `include_all_episodes=original`; podem ser menos que `watched_episodes_count`.
- Baixar tudo só por ação de uma pessoa, nunca em um temporizador.

### Lacunas
- `Location` de `/redirect` quando nada é encontrado: UNVERIFIED. Só aceitamos o formato documentado; o resto é "não resolvido".
- Formato do item em `/sync/watched`: a prosa e os exemplos usam `{"ids":{…}}`, o schema OpenAPI sugere IDs na raiz. Usamos o dos exemplos, confirmado ao vivo.
- **Numeração de origem**: se o addon de metadados usar a ordem do TVDB e ela diferir da do TMDB/SIMKL, o par temporada/episódio pode existir nos dois com conteúdos distintos. A linha do Nuvio não permite detectar isso. Verificar com episódios conhecidos na validação real.
- Atraso entre gravar e reler: UNVERIFIED. Item não confirmado fica pendente e é reconciliado no ciclo seguinte.

## Fato relevante: SIMKL nativo no Nuvio
SOURCE_VERIFIED em N2 (`data/simkl/`, `core/tracking/`) e no NuvioMobile `84ce1e410cddc56ae836be3a0eb818a1f1168a3b`: os clientes oficiais já autenticam no SIMKL, fazem scrobble e gravam histórico. Presença e funcionamento na versão instalada em cada aparelho: UNVERIFIED. Ver [ADR-0008](adr/0008-native-simkl.md).

## Validação ao vivo
2026-12-29, executada pelo mantenedor com a própria conta, somente leitura: `profiles`, `simkl-login`, `doctor`, `inspect-history` e `sync` sem `--apply`.

**LIVE_VERIFIED**
- Nuvio: login por senha, lista de perfis, cursor e histórico completo com mais de uma página de 900 linhas, sem repetição nem lacuna detectada.
- Nuvio: a sessão veio com validade de 168 h (`expires_in`).
- Nuvio: `watched_at` em milissegundos; séries identificadas por IMDb com temporada e episódio. Existem linhas de série **sem** temporada e episódio: ficam retidas, pois enviá-las marcaria a série inteira.
- SIMKL: device flow, `/users/settings`, `/redirect` por IMDb para série, `/tv/{id}`, `/tv/episodes/{id}` e `/sync/watched` com `{"ids":{…}}`, inclusive o estado por episódio.
- Numeração, com o histórico antigo inteiro avaliado (1.843 itens): 316 retidos por `numbering_divergent`, em dois títulos. Em um deles, 370 dos 649 episódios têm no SIMKL número diferente do TMDB, e o histórico do Nuvio não segue nenhum dos dois. Por isso não há conversão segura.

Primeira escrita, no mesmo dia, executada pelo mantenedor:
- `/sync/history` com um episódio, por ID do SIMKL, temporada, número e `watched_at`. A releitura imediata em `/sync/watched` já o mostrou como assistido.
- O episódio foi assistido após a baseline, apareceu no Nuvio Sync em um único perfil e foi o único item planejado.
- Repetir o comando foi recusado pelo estado local, sem novo envio. Isso **não** testa como o SIMKL trata um envio duplicado.
- O mantenedor conferiu em simkl.com o episódio e a data, sem outras marcações.
- Filme no Nuvio: `content_type` `movie`, sem temporada nem episódio.

Na VPS, no mesmo dia, relatado pelo mantenedor: nova autorização SIMKL, `doctor` sem falhas, quatro perfis e simulação sobre 1.844 itens com a `v0.1.0-rc.1`.

Leitura de anime, no mesmo dia, autorizada pelo mantenedor e executada no PC com `sync --anime`:
- `/redirect?kitsu=`, `/anime/{id}`, `/anime/episodes/{id}` e `/sync/watched` responderam no formato esperado. O histórico veio na temporada 1, com todos os episódios do catálogo.
- 403 itens, de **três** títulos: todos com correspondência válida e já assistidos no SIMKL. Nos três, as contagens do Nuvio, do catálogo e do SIMKL são iguais.
- Controle: dois animes fora do histórico voltaram com a lista completa e nenhum episódio assistido. A leitura distingue os dois estados.
- Anime dividido, só no catálogo público: os IDs do Kitsu da segunda e da quarta partes de um título levaram cada um à sua parte no SIMKL.
- Amostra pequena: o histórico não inclui título parcialmente assistido nem parte 2 em diante de um anime dividido.

Em produção, no mesmo dia: 5 filmes e 1 episódio marcados na TV, sem o SIMKL nativo, foram gravados pelo worker e confirmados por releitura. O mantenedor conferiu as datas no site.

Escrita de anime, no mesmo dia, autorizada pelo mantenedor: `/sync/history` com `anime[]`, `ids.simkl` e um item em `episodes[]`. A releitura imediata o mostrou assistido na temporada 1, e nenhum outro episódio do título mudou.

**Ainda não observado**: renovação de sessão nos dois serviços, `Location` de título não encontrado, estabilidade do UUID após editar um perfil.

## Do SIMKL para o Nuvio
- SOURCE_VERIFIED: a RPC `sync_push_watched_items(p_items, p_profile_id)` do Nuvio recebe `content_id`, `content_type`, `title`, `season`, `episode` e `watched_at` (ms). Se a chave existe, **substitui** data, título e tipo. Repetir a mesma escrita não muda nada.
- Documentado pelo SIMKL: `GET /sync/activities` traz em `all` o instante da última mudança. `GET /sync/all-items?date_from=<all salvo>&extended=full&episode_watched_at=yes&include_all_episodes=original` traz só os títulos mudados depois dele. O instante é lido **antes** da busca e salvo só se tudo der certo. Remoções não aparecem.
- `original` traz só episódios com registro próprio. Uma série marcada inteira de uma vez pode vir sem eles, e então nada é levado ao Nuvio.
- UNVERIFIED: a escrita na API hospedada do Nuvio.
