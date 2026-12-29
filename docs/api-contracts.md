# Contratos de API

## Nuvio — SOURCE_VERIFIED (evidência secundária, não testado ao vivo)
Fonte: https://github.com/haaihond/Trakt-Nuvio-Bridge/blob/58af7c37a8e371e2ccc6e369627d650536372ba5/app.js (referência de árvore/commit a confirmar; se não resolver, localizar commit real antes de citar como imutável).
Base observada: https://api.nuvio.tv.
POST /auth/v1/token?grant_type=password; POST /auth/v1/token?grant_type=refresh_token.
POST /rest/v1/rpc/sync_pull_profiles com objeto vazio.
POST /rest/v1/rpc/sync_pull_watched_items com p_profile_id, p_page (início 1), p_page_size (1000 no projeto de referência, não limite confirmado).
Headers observados: apikey, Authorization Bearer, Content-Type application/json.
Campos de escrita observados: content_id, content_type, title, season, episode, watched_at. Schema de leitura, unidades, ordenação, limites, identidade e autorização externa ainda precisam ser confirmados.
## SIMKL — UNVERIFIED
Consultar https://simkl.docs.apiary.io/ e fontes oficiais. /sync/history é candidato, não contrato aprovado. Confirmar OAuth, identidade, leitura, escrita, IDs, datas, erros, sucesso parcial, rate limits e duplicidade.
## Validação
Registrar fontes imutáveis, fixtures sanitizadas, data e resultado dos testes reais. Não incluir credenciais.
