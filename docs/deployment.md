# Deploy

Nenhum deploy real foi feito. Requer aprovação do mantenedor.

## Requisitos
- Imagem publicada no GHCR por uma tag (`v0.1.0-rc.1`), ou construída na VPS com `docker build`.
- Um volume local. Não use NFS.
- Saída HTTPS. Nenhuma porta de entrada, Redis ou `dokploy-network`.

## Dokploy
1. Crie um serviço **Compose** com [compose.yaml](../compose.yaml).
2. Cadastre as variáveis de [.env.example](../.env.example), com `SYNC_MODE=preview`. Deixe `BRIDGE_BINDINGS` vazio no início: o worker vai reiniciar com erro até ele ser preenchido.
3. Descubra o volume com `docker volume ls | grep bridge-data`.
4. Execute os comandos de configuração em contêineres avulsos no mesmo volume. `bridge.env` é um arquivo local com permissão 600, uma variável por linha:

```sh
b() { docker run --rm -it --env-file bridge.env -v NOME_DO_VOLUME:/data ghcr.io/fecristovao/nuvio-sync-bridge:VERSAO "$@"; }
b profiles
b simkl-login
```

5. Preencha `BRIDGE_BINDINGS`, reimplante e siga a validação.

## Validação antes de gravar
```sh
b doctor
b inspect-history --profile 1
b sync                                    # simulação
```
Com autorização, grave **um** item. Use `SYNC_MODE=backfill` e `SYNC_BACKFILL_AUTHORIZED=true` somente neste `bridge.env`:

```sh
b sync --apply --only 'tt0000000|-|-'     # chave mostrada pela simulação
b sync --apply --only 'tt0000000|-|-'     # deve responder que já foi sincronizado
```
Confira em simkl.com. Depois volte a `future-only`, crie a baseline e ative o modo no Dokploy:

```sh
b sync --create-baseline
```

## Compose e Swarm
O arquivo foi validado com `docker compose config` e `docker stack config`. No Swarm, `stop-first` impede duas instâncias juntas, e o volume é local ao nó: com mais de um nó, fixe o serviço com uma constraint. No Compose, `update_config` é ignorado.

## Operação
- **Saúde**: o healthcheck mede se o laço está vivo, não os serviços externos. Para estes, use `doctor`.
- **Espaço**: até 64 MiB de banco, mais o WAL, e 15 MB de logs por contêiner.
- **Backup**: pare o serviço e copie todo o volume. Ele contém tokens e histórico.
- **Atualização**: troque `BRIDGE_VERSION`. **Rollback**: volte a versão anterior.
- **Logs**: JSON em stderr, visíveis no Dozzle, sem títulos nem credenciais.
