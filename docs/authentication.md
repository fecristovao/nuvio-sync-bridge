# Credenciais

Nunca coloque valores reais no Git. Use as variáveis do Dokploy ou Docker secrets: toda variável aceita a forma `NOME_FILE` com o caminho de um arquivo.

## Nuvio
`NUVIO_EMAIL` e `NUVIO_PASSWORD` da conta. A sessão fica só em memória. A chave pública do cliente é lida de `https://api.nuvio.tv/.well-known/nuvio`; `NUVIO_PUBLISHABLE_KEY` só é necessária se esse documento deixar de existir.

Contas criadas sem senha precisam definir uma no Nuvio.

## SIMKL
1. Em <https://simkl.com/settings/developer/>, registre um app **AUTH V2** do tipo **TV, devices & command line**. Um app V1 não funciona.
2. Informe o `client_id` em `SIMKL_CLIENT_ID`. Não há `client_secret`.
3. Execute `bridge simkl-login`, abra o link e aprove. O comando mostra o `simkl_account_id`.

Os tokens ficam em `bridge.db`, no volume `/data`, legível apenas pelo usuário do contêiner. Quem copia esse arquivo tem acesso à conta. Para revogar: <https://simkl.com/settings/connected-apps/>.

## Associação
`bridge bindings --profile INDEX` monta a linha pronta para colar. Para fazer à mão, `bridge profiles` mostra `ACCOUNT_ID`, `INDEX` e `PROFILE_UUID`. Monte `BRIDGE_BINDINGS`, um JSON em uma linha:

```json
[{"name":"exemplo","nuvio_account_id":"…","nuvio_profile_index":1,"nuvio_profile_uuid":"…","simkl_account_id":1}]
```

Dois perfis na mesma conta SIMKL são recusados, salvo com `"allow_shared_destination": true` nos dois. Trocar qualquer ID inicia um estado novo, sem baseline.
