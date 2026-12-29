# ADR-0015: Scrobble por eventos de addon do Nuvio
- Estado: Aceito. Etapa 1 (só registrar) e desenvolvimento da etapa 2 (enviar) aprovados; a primeira escrita real depende de nova autorização
- Data: 2026-12-29
- Responsáveis: mantenedor (etapas 1 e 2 aprovadas em 2026-12-29)
- Relacionados: [ADR-0001](0001-architecture.md), [ADR-0003](0003-sync-semantics.md), [ADR-0008](0008-native-simkl.md), [ADR-0011](0011-admin-panel.md)

## Contexto
O bridge só envia o que terminou. O mantenedor quer avaliar scrobble: "assistindo agora" e ponto de retomada no SIMKL, sem configurar cada aparelho.

SOURCE_VERIFIED em NuvioTV `9d4714d` e NuvioMobile `84ce1e4`, que inclui o desktop:
- Durante a reprodução, o progresso é salvo só no aparelho. Vai ao Nuvio Sync ao pausar, buscar outro ponto, trocar ou sair. O início nunca é enviado.
- Os apps avisam os addons que declaram o recurso `player`: `GET {base}/player/{tipo}/{id}/action={start|pause|stop}&currentTime={ms}&duration={ms}.json`. Esperam até 10 s e não repetem se falhar.
- O evento não informa perfil nem aparelho. Um perfil pode usar os addons do perfil principal (`usesPrimaryAddons`).
- Buscar outro ponto na TV reenvia a última ação.

Documentação do SIMKL: `/scrobble/start`, `/pause` e `/stop`; uma chamada por ação, nunca periódica; trava de 20 s por usuário (`400 RATE_LIMIT`); `stop` com 80% ou mais marca como assistido, limite ajustável por `min_progress`.

LIVE_VERIFIED em 2026-12-29: NuvioDesktop `0.1.45-beta` e NuvioTV `1.2.0-beta.11` enviam os eventos; NuvioTV `1.1.1` não ([detalhes](../scrobble.md#aparelhos-testados)). UNVERIFIED: celular, anime e fim natural do vídeo.

## Restrições e critérios
Um perfil não pode alimentar a conta de outro. O histórico atual não pode regredir nem duplicar.

## Alternativas consideradas
- **SIMKL nativo em cada app**: pronto, mas exige login por aparelho, o que o mantenedor recusou.
- **Ler o progresso do Nuvio Sync**: sem porta aberta; dá ponto de retomada com atraso, nunca "assistindo agora".
- **Bridge como addon**: tempo real em todos os aparelhos, instalado uma vez na conta; exige endereço público com HTTPS.

## Decisão
O bridge como addon, opcional e desligado por padrão, com um endereço secreto por vínculo. O scrobble é só complemento: o histórico atual continua garantindo que o concluído seja marcado.

Etapa 2, com as escolhas do mantenedor:
- O SIMKL marca como assistido no stop a partir de 80%, o padrão dele. O histórico confere o SIMKL antes de gravar, por isso não duplica.
- Cada perfil tem seu endereço e alimenta só a conta vinculada a ele. Perfil sem vínculo não envia nada. Se outro perfil usa os mesmos addons, ou se o Nuvio não informa, nada é enviado.
- Avançar ou voltar não gera chamada. Mudanças rápidas se anulam. No máximo uma chamada a cada 21 s por conta, em ordem.
- Um stop com 80% ou mais nunca é substituído por um aviso posterior. Os outros estados podem ser.
- Título e episódio passam pelas mesmas conferências do histórico. Na dúvida, nada é enviado.
- A fila fica só na memória: reiniciar perde o que estava nela, e um estado com mais de 10 min é descartado.

## Consequências e trade-offs
- Primeira porta pública do projeto. Quem tiver o endereço pode enviar eventos falsos; ele precisa ser longo, trocável e ficar fora dos logs, inclusive os do proxy.
- Se o bridge cair, o evento se perde, mas o histórico concluído não.
- Perfil que usa os addons do principal seria confundido com ele. O bridge deve detectar isso em `profiles` e recusar o scrobble do vínculo, ou exigir confirmação.
- Anime depende da mesma conferência de numeração do histórico.

## Validação e critérios de aceitação
1. Primeiro, só registrar os eventos recebidos, sem gravar, em cada aparelho real.
2. Depois, um título: início, pausa, retomada, busca, saída no meio e fim.
3. Dois aparelhos ao mesmo tempo, troca de episódio, queda de rede e trava de 20 s.
4. Nenhum item duplicado nem marcado antes da hora.

## Notas de implementação
Etapa 1 em `internal/addon`: só registra no log. O endereço de cada vínculo deriva de `SCROBBLE_SECRET` por HMAC, sem estado novo no banco. Porta separada da do painel, para que o domínio público não o exponha. `addon` avisa sobre perfis que compartilham addons.

Etapa 2 em `internal/scrobble`, com `SCROBBLE_MODE` em `log` (padrão), `preview` ou `send`. `SYNC_MODE=preview` impede qualquer envio. O cliente SIMKL do scrobble tem dono próprio no lease de renovação, porque roda ao mesmo tempo que o ciclo.

Limitação conhecida: se um stop se perder, o SIMKL avança a sessão sozinho e pode marcá-la no próximo início, segundo a documentação dele.

## Gatilhos para revisão
Mudança no formato dos eventos ou evidência de que algum aparelho em uso não os envia.
