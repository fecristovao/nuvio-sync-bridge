# Operação

Na VPS, defina uma vez por sessão:

```sh
b() { docker exec -it "$(docker ps -qf volume=nuvio-sync-bridge-data)" /bridge "$@"; }
```

Em uma [stack existente](deployment.md#alternativa-dentro-de-uma-stack-existente), o volume tem outro nome. Descubra-o com `docker volume ls` e use-o no lugar de `nuvio-sync-bridge-data` em todos os comandos.

## Consultar
| Comando | Mostra |
|---|---|
| `b status` | Última resposta de cada integração, última sincronização, totais por situação e último erro. Não usa a rede |
| `b status --pending` | Cada item pendente, com motivo e próxima tentativa |
| `b doctor` | Testa as integrações agora |
| `b sync` | Simula o próximo envio |
| `b sync --anime` | Simula todos os animes do Kitsu, inclusive os antigos. Nunca grava |

O healthcheck do contêiner mede só se o worker está vivo; API fora do ar não o reinicia. Logs em JSON, no Dozzle ou no Dokploy, sem títulos nem credenciais. Erros e motivos: [troubleshooting.md](troubleshooting.md).

## Enviar parte do histórico antigo
A partir da `v0.1.0-rc.3`. O que existia antes da baseline não é enviado sozinho. `--backfill` escolhe uma parte, sem mudar `SYNC_MODE`:

```sh
b sync --backfill                                         # simula tudo o que é antigo
b sync --backfill --title tt0000001,tt0000002             # por título, com o ID do Nuvio
b sync --backfill --type movie --since 2026-01-01 --until 2026-06-30
```

| Filtro | Uso |
|---|---|
| `--title` | Um ou mais IDs, separados por vírgula, como aparecem em `inspect-history` |
| `--type` | `movie`, `series` ou `anime`. `anime` é só ID do Kitsu; anime com ID do IMDb conta como `series` |
| `--since`, `--until` | Data em que foi assistido, em UTC. Os dois dias são incluídos |

1. Simule. Se a saída pedir, repita: cada execução identifica até 20 títulos novos.
2. Confira a lista. Itens marcados em lote entram no SIMKL com a data da marcação, e **o worker não desfaz gravações**.
3. Repita o comando com `--apply --expect N`, com o N da simulação. Se o plano tiver mudado, nada é gravado.

Gravar exige ao menos um filtro e não funciona em `SYNC_MODE=preview`. Cada execução grava até `SYNC_MAX_WRITES` itens; se houver mais, grave a parte e simule de novo.

## Vincular outro perfil ou outra conta SIMKL
Um perfil sem vínculo nunca é sincronizado. Cada perfil precisa de uma conta SIMKL diferente.

A partir da `v0.1.0-rc.3`, os passos 2 e 3 viram `b bindings --profile INDEX --name NOME`: ele confere o perfil e a conta e imprime a linha `BRIDGE_BINDINGS` inteira, com os vínculos atuais mantidos. Não altera nada; cole a linha na configuração e faça **Deploy**. `b bindings --remove NOME` faz o mesmo para retirar um vínculo.

1. `b simkl-login`. Abra o link em uma janela anônima, **conectado à conta SIMKL desse perfil**, e anote o `simkl_account_id`. O aviso de que nenhuma associação usa a conta é esperado.
2. `b profiles` para os IDs do perfil.
3. Acrescente um item a `BRIDGE_BINDINGS`, com outro `name`, sem alterar os existentes, e faça **Deploy**.
4. Até o passo 5, o novo vínculo mostra `baseline ausente` e não grava. Os demais seguem.
5. `b sync --binding NOME --create-baseline`. O que esse perfil assistiu até aqui conta como antigo.
6. `b doctor`.

Para remover um vínculo, tire o item de `BRIDGE_BINDINGS`. O estado fica guardado, caso volte.

## Perfil recriado no Nuvio
O UUID muda e o vínculo para. Atualize `BRIDGE_BINDINGS` e crie a baseline como acima. Com `bindings`, retire antes o vínculo antigo. Se só o índice mudou, `bindings --profile NOVO_INDEX` corrige a linha e o estado continua valendo.

## Reautorizar o SIMKL
`b simkl-login` com a mesma conta. Baseline e estado são preservados. A autorização expira após 180 dias sem uso.

## Receber avisos no Telegram
Disponível depois da `v0.1.0-rc.3`.

1. No Telegram, abra o [@BotFather](https://t.me/BotFather), envie `/newbot` e siga as perguntas. Ele responde com o token do bot.
2. Preencha `TELEGRAM_BOT_TOKEN` com esse token e faça o deploy. Trate-o como senha.
3. Envie qualquer mensagem para o seu bot.
4. Rode `b telegram-chat`, preencha `TELEGRAM_CHAT_ID` com o número mostrado e faça o deploy de novo.
5. Rode `b alert-test`. A mensagem deve chegar no Telegram.

O aviso sai uma vez, quando um vínculo passa `ALERT_AFTER` sem sincronizar, e outra quando ele volta. Se o contêiner inteiro parar, não há aviso. O bot só envia: não aceita comandos.

Para usar Discord ou ntfy, preencha `ALERT_URL` no lugar das variáveis do Telegram. Quem conhece esse endereço pode usá-lo.

## Backup com o worker em execução
Disponível depois da `v0.1.0-rc.3`. O arquivo contém tokens e histórico: guarde-o cifrado ou em local restrito.

```sh
umask 077
b backup > "bridge-$(date +%F).db" && ls -l bridge-*.db
```

Só use o arquivo se o comando terminar sem erro. A função `b` não pode ter `-t`, que corromperia a cópia. Para restaurar, use este comando no lugar do `tar` em [Restauração](#restauração):

```sh
docker run --rm -v nuvio-sync-bridge-restore:/data -v "$PWD/ARQUIVO.db:/in.db:ro" alpine sh -c 'cp /in.db /data/bridge.db && chown -R 65532:65532 /data && chmod 700 /data && chmod 600 /data/bridge.db'
```

## Backup com o serviço parado
O arquivo contém tokens e histórico: guarde-o cifrado ou em local restrito. Pare o serviço no Dokploy e, na VPS:

```sh
umask 077
docker ps -q --filter volume=nuvio-sync-bridge-data    # não pode listar nada
docker run --rm -v nuvio-sync-bridge-data:/data:ro alpine tar czf - -C /data . > "nsb-$(date +%F).tgz"
tar tzf nsb-*.tgz
```

Inicie o serviço de novo.

## Restauração
Com o serviço parado:

```sh
docker volume create nuvio-sync-bridge-restore
docker run --rm -v nuvio-sync-bridge-restore:/data -v "$PWD/ARQUIVO.tgz:/in.tgz:ro" alpine tar xzf /in.tgz -C /data
```

Aponte `name:` do volume no Compose para `nuvio-sync-bridge-restore` e faça **Deploy** em `preview`. Assim o volume original fica intacto até a conferência. Um backup antigo é seguro: o que já foi enviado é reconhecido no SIMKL. Ajuste o nome do volume na função `b`.

## Atualizar
1. Leia as notas da versão e faça backup.
2. Mude para `SYNC_MODE=preview` e troque `BRIDGE_VERSION`, sem `latest`. Faça **Deploy**.
3. `b version`, `b status` e `b doctor`. A baseline tem de continuar `criada`.
4. `b sync` mostra tudo o que a versão nova enviaria.
5. Se estiver certo, volte para `SYNC_MODE=future-only` e faça **Deploy**. O que for assistido durante a troca é enviado depois.

Para gravar um único item com o worker ainda em `preview`, acrescente `-e SYNC_MODE=future-only` ao `docker exec` e use `sync --apply --only 'CHAVE'`.

## Rollback
Volte `BRIDGE_VERSION` e faça **Deploy**. Se a versão antiga responder `versão de schema não suportada`, restaure o backup feito antes da atualização. Se o defeito estiver nas escritas, mude antes para `SYNC_MODE=preview`.
