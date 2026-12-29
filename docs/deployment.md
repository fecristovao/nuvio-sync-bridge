# Deploy no Dokploy

Requer autorização do mantenedor. Operação do dia a dia: [operations.md](operations.md).

## Escolhas
- **Tipo "Docker Compose"**, não "Stack". Há um nó só, e assim a troca de versão para o contêiner antigo antes de criar o novo. [compose.yaml](../compose.yaml) também é aceito por `docker stack config`, mas o Stack não foi testado em execução.
- **Fonte "Raw"**: cole o `compose.yaml`. Com a fonte ligada ao GitHub e Autodeploy, um push poderia trocar a versão em produção.
- **Sem domínio, porta, Traefik, Redis ou `dokploy-network`.** O worker só faz conexões HTTPS de saída.
- **Volume externo** `nuvio-sync-bridge-data`: não é apagado com o serviço e, se faltar, o deploy falha em vez de começar vazio.
- **Migrar o volume da validação**, em vez de criar outra baseline. Uma baseline nova classificaria como antigo o que fosse assistido durante a troca. Com o volume, esses itens aparecem como pendentes e são enviados. A autorização do SIMKL vai junto.

Limites: 128 MB de RAM, 0,5 CPU e 15 MB de logs. Medido em espera, com conta real: 9 MiB.

## 1. Parar o worker local
Dois workers com o mesmo token invalidam o acesso um do outro. No PowerShell:

```powershell
docker stop nsb-worker; docker rm nsb-worker
docker ps --filter volume=nsb-live      # não pode listar nada
```

A partir daqui nada sincroniza, mas nada se perde: o Nuvio guarda o histórico.

## 2. Copiar o estado
O arquivo contém tokens e histórico. Não o envie por chat nem o deixe em pasta sincronizada.

```powershell
docker run --rm -v nsb-live:/data:ro -v "$HOME\.nuvio-bridge:/out" alpine tar czf /out/nsb.tgz -C /data .
Get-FileHash "$HOME\.nuvio-bridge\nsb.tgz"
scp "$HOME\.nuvio-bridge\nsb.tgz" USUARIO@IP_DA_VPS:nsb.tgz
```

Na VPS, por SSH:

```sh
chmod 600 nsb.tgz && sha256sum nsb.tgz          # igual ao hash acima
docker volume ls -q | grep nuvio-sync-bridge-data   # não pode listar nada
docker volume create nuvio-sync-bridge-data
docker run --rm -v nuvio-sync-bridge-data:/data -v "$PWD/nsb.tgz:/in.tgz:ro" alpine tar xzf /in.tgz -C /data
docker run --rm -v nuvio-sync-bridge-data:/data alpine ls -lan /data
```

`bridge.db` deve ter dono `65532` e permissão `-rw-------`. Se deu certo, `rm nsb.tgz` na VPS e `Remove-Item "$HOME\.nuvio-bridge\nsb.tgz"` no PC.

## 3. Criar o serviço em preview
1. No Dokploy, crie um serviço **Compose**, tipo **Docker Compose**, fonte **Raw**, e cole o `compose.yaml`.
2. Em **Environment**, com o interruptor de criar o `.env` ligado, se houver:

```
BRIDGE_VERSION=0.1.0-rc.3
NUVIO_EMAIL=
NUVIO_PASSWORD=''
SIMKL_CLIENT_ID=
BRIDGE_BINDINGS=
SYNC_MODE=preview
SYNC_INTERVAL=2m
```

Copie os valores do `bridge.env` local. `BRIDGE_BINDINGS` tem de ser **idêntico**: outro ID aponta para um estado vazio. Mantenha a senha entre aspas simples; se ela contiver uma aspa simples, use `NUVIO_PASSWORD_FILE`.

3. **Deploy**. Quem administra o Docker ou o Dokploy da VPS consegue ler essas variáveis.

## 4. Verificar antes de gravar
Na VPS:

```sh
b() { docker exec -it "$(docker ps -qf volume=nuvio-sync-bridge-data)" /bridge "$@"; }
b version       # 0.1.0-rc.3
b status        # baseline: criada; synced maior que zero
b profiles
b doctor        # tudo OK
b sync          # simulação: só o que foi assistido durante a troca
```

Pare se `baseline` estiver ausente ou se o plano tiver itens inesperados.

## 5. Habilitar a escrita
Só com autorização. Troque para `SYNC_MODE=future-only` no Dokploy e faça **Deploy** (*Reload* pode não reler as variáveis). O primeiro ciclo grava o que o passo 4 mostrou. Siga para [production-validation.md](production-validation.md).

**Não** configure `backfill`: ele enviaria o histórico antigo.

## Alternativa: dentro de uma stack existente
É a instalação em uso, conforme relato do mantenedor: o bridge é mais um serviço do Compose que já existia, com volume criado pelo próprio Compose, limites de 128 MB e 0,5 CPU, variáveis `BRIDGE_…` no Dokploy e autorização SIMKL feita na VPS, sem migrar o estado local.

O prefixo existe só no Dokploy. O contêiner precisa receber os nomes originais, por exemplo `NUVIO_EMAIL: ${BRIDGE_NUVIO_EMAIL}`.

| Risco | Efeito | Como reduzir |
|---|---|---|
| Volume gerenciado pelo Compose | `docker compose down -v`, apagar o serviço com os volumes ou *Deploy with fresh volumes* apagam baseline e autorização. Mudar o nome do projeto cria outro volume, vazio | [Backup](operations.md#backup-com-o-serviço-parado) antes de mexer na stack. Sem baseline, `future-only` para e não grava |
| `env_file` comum | Todo serviço que o usa recebe a senha do Nuvio, e o bridge recebe os segredos dos outros | Listar em `environment:` só as variáveis de cada serviço e não usar `env_file` no bridge. Conferir os **nomes**, sem valores, com o comando abaixo |
| Baseline criada na VPS | O que foi assistido antes dela conta como antigo | Conferir os itens do intervalo e enviar com `--only`, se faltarem |

```sh
docker inspect CONTEINER -f '{{range .Config.Env}}{{println .}}{{end}}' | cut -d= -f1
```

## Desistir
Mude para `SYNC_MODE=preview` ou pare o serviço no Dokploy. O volume local `nsb-live` permite voltar ao PC, desde que o da VPS esteja parado. Itens gravados nesse meio-tempo são reconhecidos no SIMKL, sem reenvio. Apague `nsb-live` só depois da validação em produção.
