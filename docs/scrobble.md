# Scrobble

O Nuvio avisa os addons quando você dá play, pausa ou para. Com eles, o SIMKL mostra "assistindo agora" e guarda o ponto em que você parou. Fica desligado por padrão, e ligado só registra os avisos no log até você escolher outro modo. Decisão: [ADR-0015](adr/0015-addon-scrobble.md).

O envio normal de filmes e episódios concluídos não depende disto e não muda.

> Experimental. Em 2026-12-29, com uma TV e uma conta reais, o SIMKL aceitou play, pausa, saída em 45% (guardou o ponto, sem marcar) e saída em 95% de um episódio que a sincronização normal já tinha marcado (respondeu que era repetido). **Falta testar** a saída entre 80% e 90%, em que só o scrobble marca, e o envio real de filme e anime.

| `SCROBBLE_MODE` | O que faz |
|---|---|
| `log` (padrão) | Só registra os avisos |
| `preview` | Também identifica o título e mostra o que enviaria. Consulta o SIMKL, sem gravar |
| `send` | Envia ao SIMKL. Com `SYNC_MODE=preview`, age como `preview` |

## O que é enviado
- **Play** mostra "assistindo agora". **Pausa** e **saída** guardam o ponto.
- **Sair com 80% ou mais marca como assistido**, regra do próprio SIMKL. O Nuvio só marca com 90%, então entre os dois o item fica assistido só no SIMKL.
- Avançar ou voltar não envia nada; a posição vai junto com a próxima ação.
- O SIMKL aceita uma chamada a cada 20 s. As demais esperam, e as que se anulam são descartadas.
- Cada perfil tem seu endereço e vai para a conta SIMKL ligada a ele em `BRIDGE_BINDINGS`. Sem vínculo, nada é enviado.
- Se outro perfil usa os addons do principal, nada é enviado, porque o aviso não diz quem assistiu.
- Reassistir não cria um novo registro no SIMKL.

| Variável | Uso |
|---|---|
| `SCROBBLE_ADDR` | Endereço dentro do contêiner, como `:8081`. Vazia, nada é recebido |
| `SCROBBLE_MODE` | Ver acima |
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
docker logs --since 10m "$BRIDGE" 2>&1 | grep -E "reprodução|scrobble"
```

Cada linha traz o vínculo, a ação, o ID, a porcentagem e o aparelho, como ele se identifica. Se nada aparecer, o aplicativo daquele aparelho ainda não envia os avisos, ou o addon não foi sincronizado com ele. Em `preview` e `send`, uma segunda linha diz o que foi simulado, enviado ou recusado, e por quê.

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
Para parar só o envio, use `SCROBBLE_MODE=log`. Para desligar tudo, remova o addon no Nuvio, esvazie `SCROBBLE_ADDR` e `SCROBBLE_MODE` e faça o deploy.
