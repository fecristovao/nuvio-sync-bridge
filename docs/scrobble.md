# Scrobble (etapa 1: só ouvir)

O Nuvio avisa os addons quando você dá play, pausa ou para. Nesta etapa o bridge **só registra esses avisos no log**, para descobrir quais aparelhos os enviam. **Nada vai para o SIMKL.** Fica desligado por padrão. Decisão: [ADR-0015](adr/0015-addon-scrobble.md).

O envio normal de filmes e episódios concluídos não depende disto e não muda.

| Variável | Uso |
|---|---|
| `SCROBBLE_ADDR` | Endereço dentro do contêiner, como `:8081`. Vazia, nada é recebido |
| `SCROBBLE_SECRET` | Obrigatória com `SCROBBLE_ADDR`: 32 ou mais caracteres aleatórios. Aceita `SCROBBLE_SECRET_FILE` |

## Configurar
1. Gere o segredo com `openssl rand -hex 32`. Não o compartilhe.
2. Preencha `SCROBBLE_ADDR=:8081` e `SCROBBLE_SECRET`, e faça o deploy.
3. Aponte um domínio **com HTTPS** para a porta 8081 do contêiner. No Dokploy, em *Domains*. Não use `ports:`.
4. Rode `b addon --url https://SEU-DOMINIO`. Ele mostra um endereço por vínculo e avisa se outro perfil usa os mesmos addons.
5. No Nuvio, com o perfil indicado aberto, instale esse endereço como addon. O aplicativo pede confirmação, porque o addon recebe o que você assiste.

## Testar
Em cada aparelho: play, pausa, play, avançar e sair. Depois:

```sh
docker logs --since 10m "$BRIDGE" 2>&1 | grep reprodução
```

Cada linha traz o vínculo, a ação, o ID, a porcentagem e o aparelho, como ele se identifica. Se nada aparecer, o aplicativo daquele aparelho ainda não envia os avisos, ou o addon não foi sincronizado com ele.

## Aparelhos testados
Eventos reais recebidos pela `v0.1.0-rc.4` em produção, em 2026-12-29:

| Aplicativo | Resultado |
|---|---|
| NuvioDesktop `0.1.45-beta`, filme | Play, pausa, busca e stop recebidos, com a posição |
| NuvioTV `1.2.0-beta.11`, episódio | Play, pausa, busca e stop recebidos; ID no formato `tt…:temporada:episódio` |
| NuvioTV `1.1.1` | Nada recebido. O código dessa versão não tem o envio, que entrou na `1.2.0-beta.2` |
| Celular | Não testado |

Avançar ou voltar repete a última ação com a nova posição. Houve avisos com menos de 2 s entre si. Player externo na TV: pelo código, só avisa o fim.

## Cuidados
- O endereço do addon é uma senha: quem o tiver pode enviar avisos falsos. Trocar `SCROBBLE_SECRET` cancela todos os endereços.
- O log de acesso do Traefik, se estiver ligado, guarda esse endereço.
- O log do bridge passa a conter os IDs do que foi assistido.
- O aviso não diz qual perfil assistiu. Não instale o endereço em outro perfil nem o use com perfis que compartilham os addons do principal.

## Desligar
Remova o addon no Nuvio, esvazie `SCROBBLE_ADDR` e faça o deploy.
