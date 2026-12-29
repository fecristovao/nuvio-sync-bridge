# Do SIMKL para o Nuvio

Experimental e desligado por padrão. Acrescenta ao histórico do Nuvio o que foi marcado como assistido só no SIMKL. O caso mais comum é sair de um vídeo entre 80% e 90%: o SIMKL marca, o Nuvio não.

> Testado só com servidores simulados. **Nenhum item foi gravado em uma conta Nuvio real.** Regras e motivos no [ADR-0016](adr/0016-reverse-additions.md).

| `REVERSE_MODE` | O que faz |
|---|---|
| `off` (padrão) | Nada, e esquece o ponto de partida |
| `preview` | Registra no log o que acrescentaria |
| `send` | Acrescenta ao Nuvio e relê para confirmar |

`SYNC_MODE=preview` impede a escrita também aqui.

## O que ele não faz
- Não altera nem apaga nada que já esteja no Nuvio.
- Não traz o que foi assistido antes de ligar.
- Não traz de volta o que você desmarcou no Nuvio.
- Não propaga remoções, em nenhum sentido.
- Não acrescenta título que o perfil nunca teve, a menos que o [scrobble](scrobble.md) o tenha identificado nos últimos 30 dias.

## Ligar
1. Faça um [backup](operations.md#backup-com-o-worker-em-execução).
2. Defina `REVERSE_MODE=preview` e faça o deploy. O log mostra `ponto de partida criado`.
3. Assista a algo só no SIMKL, ou saia de um vídeo entre 80% e 90%. Em até 15 minutos o log mostra o que seria acrescentado. Para ver na hora:

```sh
b reverse
```

4. Grave um único item e confira no aplicativo:

```sh
b reverse --apply --only 'tt0000000|1|2'
```

5. Se estiver certo, use `REVERSE_MODE=send`.

## Por que um item não foi levado

| Motivo | Significado |
|---|---|
| `before_start` | Assistido antes de ligar |
| `title_not_in_profile` | O perfil nunca teve esse título |
| `ambiguous_title` | O perfil usa mais de um ID para o mesmo título |
| `maps_to_another_item` | O item não levaria de volta ao mesmo item do SIMKL |
| `numbering_divergent`, `numbering_unverified` | A numeração do episódio não pôde ser confirmada |

## Desligar
Use `REVERSE_MODE=off`. O que já foi acrescentado fica no Nuvio; para tirar, desmarque no aplicativo. Voltar a uma versão anterior não exige restaurar o banco.
