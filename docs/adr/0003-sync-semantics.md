# ADR-0003: Histórico unidirecional e reconciliação
- Estado: Aceito
- Data: 2026-12-29

## Contexto
Evitar duplicatas, loops e alterações destrutivas no histórico pessoal.
## Alternativas
Bidirecional, scrobble em tempo real, importação unidirecional.
## Decisão
MVP Nuvio → SIMKL, apenas histórico concluído. Preview/dry-run padrão sem mutações; future-only com baseline explícita; backfill somente mediante autorização. Não excluir histórico nem sincronizar progresso parcial. Deduplicar por identidade de conteúdo e conta; reassistidas fora do MVP. Reconciliar destino antes de repetir escrita ambígua. Não prometer exactly-once. Preservar data quando suportado; não inventar data.
## Consequências
Atraso de polling e custo de leitura remota. Paginação completa inicial se não houver incremental confiável.
## Validação
Repetição de ciclo, reinício, timeout após escrita, sucesso parcial e perda de estado. Confirmar ausência de duplicatas.
