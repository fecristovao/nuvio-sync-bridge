# Validação em produção

Marque um teste como aprovado somente depois de executá-lo. Use títulos **nunca assistidos**, que não sejam anime ([roteiro próprio](anime-validation.md)), com o SIMKL nativo desconectado no aparelho. Confira sempre em simkl.com e com `b status`.

Já comprovado na VPS em 2026-12-29, com a `v0.1.0-rc.1`, segundo o mantenedor: contêiner saudável, `doctor` sem falhas e simulação do histórico completo. Isso **não** aprova nenhum teste abaixo.

Também comprovado: baseline criada, `future-only` ativo e 6 itens novos (5 filmes e 1 episódio) marcados como sincronizados, isto é, confirmados por leitura no SIMKL. Foram marcados na TV, sem o SIMKL nativo.

Com a `v0.1.0-rc.2`, verificado na VPS em 2026-12-29: 37 episódios de anime com ID do IMDb gravados e confirmados pelo worker em um ciclo, sem reenvio nos seguintes.

| # | Teste | Como | Esperado | Resultado |
|---|---|---|---|---|
| 1 | Episódio na TV, automático | Assistir até o fim e não executar nada | No SIMKL em até um intervalo, após o Nuvio enviar | Aprovado em 2026-12-29: gravado e confirmado no ciclo seguinte, 12 s após a marcação |
| 2 | Episódio no PC | Idem | Idem | Pendente |
| 3 | Filme | Idem | Idem, com a data certa | Aprovado em 2026-12-29: 5 filmes gravados e confirmados sozinhos; datas conferidas no site pelo mantenedor |
| 4 | Perfil sem vínculo | Assistir em outro perfil | Nada muda no SIMKL | Pendente |
| 5 | Reinício do contêiner | *Restart* no Dokploy | `written` 0 e nenhum item repetido | Pendente |
| 6 | Reinício da VPS | Em horário combinado, pois afeta os outros serviços | O worker volta sozinho | Pendente |
| 7 | Sessão do Nuvio | Mais de 7 dias sem intervenção nem reinício: a sessão observada vale 168 h | `Nuvio respondeu` recente, sem erro de autenticação | Pendente |
| 8 | Token do SIMKL, válido por 7 dias | `b doctor` 8 dias após a autorização | `OK` na conta e na consulta. A partir da `v0.1.0-rc.3`, `b status` também mostra a validade, e o log registra a renovação | Pendente |
| 9 | Indisponibilidade | Ver abaixo | Falha registrada e recuperação sem duplicar | Pendente |
| 10 | Recursos | Ver abaixo | Abaixo dos limites | Pendente |

## Teste 9
Isola só o contêiner do worker; não afeta outros serviços.

```sh
C=$(docker ps -qf volume=nuvio-sync-bridge-data)
N=$(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}' $C)
docker network disconnect $N $C
```

Assista a um episódio, espere dois intervalos e veja a `FALHA` em `b status`, com o contêiner ainda saudável. Depois:

```sh
docker network connect $N $C
```

Falhas seguidas aumentam a espera, até no máximo 1 h. O episódio deve chegar uma única vez.

## Teste 10
Depois de 24 h, e também logo após uma sincronização:

```sh
docker stats --no-stream $C
b status | grep banco
docker inspect -f 'reinícios={{.RestartCount}} memória_esgotada={{.State.OOMKilled}}' $C
```
