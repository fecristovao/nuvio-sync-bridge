# Roadmap

Ordem de prioridade, sem datas. O andamento fica em [IMPLEMENTATION_STATUS.md](../IMPLEMENTATION_STATUS.md). Itens marcados com **ADR** precisam de decisão aprovada antes do código.

1. **Estabilização em produção.** Concluir os [testes em produção](production-validation.md), principalmente filme, renovação de tokens e recuperação de falhas. Depois, a primeira versão estável.
2. **Suporte a anime.** Código pronto ([ADR-0009](adr/0009-anime-kitsu.md), [ADR-0010](adr/0010-anime-imdb.md)); falta a [validação real](anime-validation.md). Outros IDs de anime e especiais, só com amostras reais.
3. **Backfill seletivo com filtros.** Enviar parte do histórico antigo por título, tipo ou período, sempre com simulação antes. Hoje só existe `--only`, um item por vez.
4. **Painel administrativo integrado. ADR.** Muda a decisão de não abrir portas. Exige definir autenticação, exposição e consumo de memória.
5. **Gerenciamento dinâmico de perfis e vínculos. ADR.** Hoje os vínculos vêm de `BRIDGE_BINDINGS`. Guardá-los no banco muda a fonte de verdade e o backup.
6. **Integrações reversas e outros trackers. ADR.** Dependem de investigar os contratos de cada serviço. O sentido inverso exige também uma regra de conflito e proteção contra ciclos, e altera o [ADR-0003](adr/0003-sync-semantics.md).
