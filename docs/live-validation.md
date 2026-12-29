# Validação real (Fase 6)

Roteiro assistido. As etapas A e B **não gravam** no SIMKL. A etapa C exige autorização explícita do mantenedor.

Nunca envie senha, token, `bridge.env` ou o volume pelo chat ou pelo GitHub. A saída de `profiles`, `inspect-history` e `sync` contém dados pessoais: ao relatar, informe só o resultado.

## Preparação
1. Desconecte o SIMKL nativo no Nuvio da TV usada no teste. Caso contrário, ele mesmo grava e o teste não prova nada.
2. Registre o app SIMKL: [authentication.md](authentication.md#simkl).
3. Na raiz do repositório, em PowerShell:

```powershell
docker build -t nsb:live .
mkdir "$HOME\.nuvio-bridge"
notepad "$HOME\.nuvio-bridge\bridge.env"
```

Conteúdo, sem aspas e fora do repositório:

```
NUVIO_EMAIL=
NUVIO_PASSWORD=
SIMKL_CLIENT_ID=
SYNC_MODE=preview
```

4. Defina o atalho nesta janela:

```powershell
function b { docker run --rm -it --read-only --cap-drop ALL --env-file "$HOME\.nuvio-bridge\bridge.env" -v nsb-live:/data nsb:live @args }
```

## A. Leitura

| # | Comando | Comprova |
|---|---|---|
| 1 | `b profiles` | Login, conta e perfis do Nuvio |
| 2 | `b profiles` de novo, após renomear um perfil no app | UUID e índice estáveis |
| 3 | `b simkl-login` | Device flow; mostra `simkl_account_id` |
| 4 | Acrescente `BRIDGE_BINDINGS` ao `bridge.env` ([formato](authentication.md#associação)) | |
| 5 | `b doctor` | Histórico completo do Nuvio, conta e consulta ao SIMKL |
| 6 | `b inspect-history --profile N` | Formato dos IDs, datas e numeração reais |

Confira em 6 se dois ou três episódios conhecidos têm temporada, número e data corretos.

## B. Simulação
`b sync` compara os dois lados e mostra o plano. Confira:
- itens que você sabe estarem no SIMKL contam como "já assistidos";
- a quantidade de `numbering_unverified` e `numbering_divergent`: se for alta, a regra de numeração precisa ser revista antes do uso.

Registre em [api-contracts.md](api-contracts.md) o que foi confirmado, sem dados pessoais. **Pare aqui e peça autorização.**

## C. Uma única escrita
1. Troque para `SYNC_MODE=future-only` e rode `b sync --create-baseline`. Isso só grava no volume local.
2. Escolha um episódio **nunca assistido**, ausente do SIMKL, que não seja anime nem especial.
3. Assista na TV até o fim. Rode `b inspect-history --profile N`: ele deve ser o primeiro da lista. Se não aparecer, **interrompa**: o Nuvio da TV não enviou o histórico.
4. Rode `b inspect-history` nos outros perfis: ele não pode aparecer neles.
5. `b sync` deve planejar exatamente esse item. Copie a chave.
6. Com autorização: `b sync --apply --only 'CHAVE'`. Esperado: `gravados e confirmados: 1`.
7. Confira em simkl.com o episódio e a data, e que nenhum outro item mudou.
8. Repita o comando de 6. Esperado: `item não encontrado ou já sincronizado`.
9. Rode `b sync --apply` sem `--only`: nenhum item gravado, já que não há outro novo. Isto também testa a retomada, pois cada comando é um contêiner novo.
10. `b status` mostra a sincronização e os totais.

## Encerramento
`docker volume rm nsb-live` apaga tokens e estado do teste. Revogue o acesso em <https://simkl.com/settings/connected-apps/> se não for continuar.
