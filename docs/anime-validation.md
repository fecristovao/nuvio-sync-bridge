# Validação real de anime

Continuação de [live-validation.md](live-validation.md) para o [ADR-0009](adr/0009-anime-kitsu.md) (Kitsu) e o [ADR-0010](adr/0010-anime-imdb.md) (IMDb). Cada etapa exige autorização do mantenedor.

## A. Leitura, sem gravar
`sync --anime` simula **todos** os episódios do Kitsu, inclusive os da baseline, em qualquer modo. Recusa `--apply` e não altera o estado; só guarda em cache os títulos já identificados.

Anime com ID do IMDb não entra nessa opção: aparece no `sync` comum, junto com as séries.

No PC, com a imagem local e o estado da validação anterior:

```powershell
docker build -t nsb:anime .
docker run --rm -it --env-file "$HOME\.nuvio-bridge\bridge.env" -v nsb-live:/data nsb:anime sync --anime
```

Cada execução identifica até 20 títulos novos, para respeitar o limite do `/redirect`. Repita até `adiados` chegar a 0.

| Resultado | Onde está |
|---|---|
| Já no SIMKL | `já assistidos no SIMKL` |
| Poderiam ser enviados | `planejados` |
| Retidos, por motivo | `retidos`, com a lista no fim. Significados em [troubleshooting.md](troubleshooting.md#itens-retidos) |
| Com correspondência válida | `já assistidos` + `planejados` |

Confira em `https://simkl.com/anime/ID` pelo menos:
- um anime de uma temporada só;
- um dividido em partes ou temporadas: o título deve ser o da parte certa;
- um de numeração longa e contínua, se houver;
- um episódio que você sabe que já está no SIMKL: tem de contar como já assistido. É isso que valida a leitura de anime.

Pare se algum título estiver errado ou se aparecer `numbering_unverified`.

## B. Uma única escrita
Só depois da etapa A e de nova autorização. Escolha um episódio realmente assistido, planejado e ausente do SIMKL:

```
sync --apply --only 'CHAVE'
```

Esperado: `gravados e confirmados: 1`. Repetir o comando deve ser recusado. Confira no site o episódio, a data e que nada mais mudou. `write_unconfirmed` significa que o SIMKL aceitou, mas a leitura não mostrou: **não insista**, confira no site.

## C. Produção
Atualize em `preview`, como em [operations.md](operations.md#atualizar). Em `future-only`, a versão nova envia no primeiro ciclo os animes assistidos depois da baseline. Veja antes, com `sync`, quais são.

## Resultado

| Etapa | Situação |
|---|---|
| A. Leitura | Aprovada em 2026-12-29: 403 itens, todos já no SIMKL; 0 planejados, 0 retidos ([evidências](api-contracts.md#validação-ao-vivo)). Anime dividido conferido só no catálogo |
| B. Uma escrita | Gravada e confirmada por releitura em 2026-12-29, com ID do IMDb; a repetição foi recusada e os outros 37 itens seguem só planejados. Conferida no site pelo mantenedor. Com ID do Kitsu o formato de escrita é o mesmo, mas nenhum item novo apareceu ainda |
| C. Produção | Aprovada para ID do IMDb em 2026-12-29: 37 episódios gravados e confirmados na VPS, sem reenvio. Com ID do Kitsu, pendente |
