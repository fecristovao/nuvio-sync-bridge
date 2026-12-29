# Roadmap

Ordem de prioridade, sem datas. O andamento fica em [IMPLEMENTATION_STATUS.md](../IMPLEMENTATION_STATUS.md). Itens marcados com **ADR** precisam de decisão aprovada antes do código.

1. **Estabilização em produção.** Concluir os [testes em produção](production-validation.md), principalmente filme, renovação de tokens e recuperação de falhas. Depois, a primeira versão estável.
2. **Suporte a anime.** Código pronto ([ADR-0009](adr/0009-anime-kitsu.md), [ADR-0010](adr/0010-anime-imdb.md)); publicado na `v0.1.0-rc.2`. Falta observar um item novo do Kitsu em [uso real](anime-validation.md). Outros IDs de anime e especiais, só com amostras reais.
3. **Backfill seletivo com filtros.** Código pronto: [`sync --backfill`](operations.md#enviar-parte-do-histórico-antigo), por título, tipo ou período, sempre com simulação antes. Simulado com o histórico real; falta gravar.
4. **Painel administrativo integrado. [ADR-0011](adr/0011-admin-panel.md).** Publicado na `v0.1.0-rc.3`, só leitura e desligado por padrão. Falta testar atrás do Traefik. Ações pelo painel exigem outro ADR.
5. **Gerenciamento dinâmico de perfis e vínculos. [ADR-0012](adr/0012-dynamic-bindings.md).** `bindings` monta a linha `BRIDGE_BINDINGS`. Guardar os vínculos no banco muda a fonte de verdade e o backup.
6. **Integrações reversas e outros trackers. [ADR-0013](adr/0013-reverse-sync.md).** O sentido inverso não é feito; `compare` mostra a diferença. O [ADR-0016](adr/0016-reverse-additions.md) leva ao Nuvio [só o que faltar](reverse.md): na `v0.1.0-rc.6`, desligado por padrão; falta a primeira escrita real, com autorização. Outros trackers dependem de investigar os contratos de cada serviço. O sentido inverso exige também uma regra de conflito e proteção contra ciclos, e altera o [ADR-0003](adr/0003-sync-semantics.md).
7. **Avisos e backup em execução. [ADR-0014](adr/0014-alerts.md).** Publicado na `v0.1.0-rc.4`. Falta um aviso real.
8. **Scrobble. [ADR-0015](adr/0015-addon-scrobble.md).** "Assistindo agora" e retomada pelo addon, configurado uma vez. [Etapa 1](scrobble.md), só ouvir, publicada na `v0.1.0-rc.4` e confirmada com PC e TV. Etapa 2, enviar ao SIMKL: publicada na `v0.1.0-rc.5`; primeiro envio real feito com um episódio; faltam filme, anime e a marcação a partir de 80%.
