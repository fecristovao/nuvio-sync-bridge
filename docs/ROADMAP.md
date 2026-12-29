# Roadmap

Ordem de prioridade, sem datas. O andamento fica em [IMPLEMENTATION_STATUS.md](../IMPLEMENTATION_STATUS.md). Itens marcados com **ADR** precisam de decisão aprovada antes do código.

1. **Estabilização em produção.** Concluir os [testes em produção](production-validation.md), principalmente filme, renovação de tokens e recuperação de falhas. Depois, a primeira versão estável.
2. **Suporte a anime.** Código pronto ([ADR-0009](adr/0009-anime-kitsu.md), [ADR-0010](adr/0010-anime-imdb.md)); publicado na `v0.1.0-rc.2`. Falta observar um item novo do Kitsu em [uso real](anime-validation.md). Outros IDs de anime e especiais, só com amostras reais.
3. **Backfill seletivo com filtros.** Código pronto: [`sync --backfill`](operations.md#enviar-parte-do-histórico-antigo), por título, tipo ou período, sempre com simulação antes. Simulado com o histórico real; falta gravar.
4. **Painel administrativo integrado. ADR [proposto](adr/0011-admin-panel.md).** Muda a decisão de não abrir portas. Exige definir autenticação, exposição e consumo de memória.
5. **Gerenciamento dinâmico de perfis e vínculos. ADR [proposto](adr/0012-dynamic-bindings.md).** Hoje os vínculos vêm de `BRIDGE_BINDINGS`. Guardá-los no banco muda a fonte de verdade e o backup.
6. **Integrações reversas e outros trackers. ADR [proposto](adr/0013-reverse-sync.md)**, que recomenda não fazer por enquanto o sentido inverso. Outros trackers dependem de investigar os contratos de cada serviço. O sentido inverso exige também uma regra de conflito e proteção contra ciclos, e altera o [ADR-0003](adr/0003-sync-semantics.md).
