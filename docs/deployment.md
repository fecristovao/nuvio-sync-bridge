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
Siga [live-validation.md](live-validation.md). O modo inicial em produção é `future-only`, com a baseline criada antes de ligar o worker:

```sh
b sync --create-baseline
```

## Compose e Swarm
O arquivo foi validado com `docker compose config` e `docker stack config`. No Swarm, `stop-first` impede duas instâncias juntas, e o volume é local ao nó: com mais de um nó, fixe o serviço com uma constraint. No Compose, `update_config` é ignorado.

## Operação
- **Saúde**: o healthcheck mede só se o laço está vivo. `status` mostra, sem usar a rede, quando cada integração respondeu e a última sincronização completa por associação. `doctor` testa as integrações na hora.
- **Espaço**: até 64 MiB de banco, mais o WAL, e 15 MB de logs por contêiner.
- **Backup**: pare o serviço e copie todo o volume, incluindo `bridge.db-wal` se existir. Ele contém tokens e histórico.
- **Restauração**: com o serviço parado, devolva os arquivos ao volume com dono 65532 e rode `doctor`. Um backup antigo é seguro: o worker consulta o SIMKL antes de repetir.
- **Atualização**: troque `BRIDGE_VERSION`. **Rollback**: volte a versão anterior. Se o schema do banco mudou, ela se recusa a abrir o arquivo; restaure o backup feito antes da atualização.
- **Logs**: JSON em stderr, visíveis no Dozzle, sem títulos nem credenciais.
