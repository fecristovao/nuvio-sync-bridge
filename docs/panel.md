# Painel

Página somente leitura com o mesmo conteúdo de `status --pending`. Fica **desligada** por padrão. Decisão: [ADR-0011](adr/0011-admin-panel.md).

| Variável | Uso |
|---|---|
| `PANEL_ADDR` | Endereço dentro do contêiner, como `:8080`. Vazia, não há painel |
| `PANEL_PASSWORD` | Obrigatória com `PANEL_ADDR`, com pelo menos 16 caracteres. Aceita `PANEL_PASSWORD_FILE` |

O navegador pede usuário e senha: o usuário é ignorado. Não há limite de tentativas, então use uma senha longa, gerada e exclusiva.

O painel mostra vínculos, datas, contagens, erros e os IDs dos itens pendentes. Não mostra tokens, e-mail nem identificadores de conta, e não tem nenhuma ação. Se ele falhar, a sincronização continua.

## Testar no computador
Só esta máquina alcança a porta. O modo `preview` não grava nada:

```powershell
docker run --rm -it --env-file bridge.env -e SYNC_MODE=preview -e PANEL_ADDR=:8080 -e PANEL_PASSWORD=TROQUE-ESTA-SENHA -p 127.0.0.1:18080:8080 -v bridge-data:/data ghcr.io/fecristovao/nuvio-sync-bridge:0.1.0-rc.3
```

Abra <http://127.0.0.1:18080>. `Ctrl+C` encerra.

## No servidor
Ainda não testado na VPS. **Não use `ports:`**: sem TLS, a senha viajaria aberta. O serviço precisa estar na mesma rede do Traefik, e o domínio, com HTTPS, deve apontar para a porta 8080 do contêiner. No Dokploy, isso é feito em *Domains*. Prefira um acesso restrito, como VPN, se houver.
