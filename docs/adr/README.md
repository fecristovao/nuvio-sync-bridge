# Architecture Decision Records

Use ADRs curtos, numerados e versionados. Estados: Proposto, Aceito, Rejeitado, Substituído. Decisões aceitas não devem ser reescritas para mudar seu sentido; crie outro ADR e vincule ambos. Hipóteses de API não são fatos: mantenha evidências em docs/api-contracts.md. Antes de implementar decisão proposta, valide seus pré-requisitos e registre a aceitação; mudanças de escopo ou risco exigem aprovação do mantenedor.

| ADR | Decisão | Estado inicial |
|---|---|---|
| [0001](0001-architecture.md) | Worker Go independente | Aceito |
| [0002](0002-api-evidence.md) | Contratos baseados em evidência | Aceito |
| [0003](0003-sync-semantics.md) | Histórico unidirecional e reconciliação | Aceito |
| [0004](0004-state.md) | Redis compartilhado e isolamento | Substituído pelo 0007 |
| [0005](0005-deployment.md) | Docker/Dokploy e segurança | Aceito |
| [0006](0006-identity.md) | Associação de perfis e IDs | Aceito |
| [0007](0007-sqlite-state.md) | Estado em SQLite (substitui o 0004) | Aceito |
| [0008](0008-native-simkl.md) | Worker mantido apesar do SIMKL nativo do Nuvio | Aceito |
| [0009](0009-anime-kitsu.md) | Sincronizar anime identificado pelo Kitsu | Aceito |
| [0010](0010-anime-imdb.md) | Sincronizar anime identificado pelo IMDb | Aceito |
| [0011](0011-admin-panel.md) | Painel administrativo somente leitura | Aceito |
| [0012](0012-dynamic-bindings.md) | Vínculos gerenciados pela CLI | Aceito |
| [0013](0013-reverse-sync.md) | Não sincronizar do SIMKL para o Nuvio por enquanto | Substituído pelo 0016 |
| [0014](0014-alerts.md) | Avisos de falha por mensagem | Aceito |
| [0015](0015-addon-scrobble.md) | Scrobble por eventos de addon do Nuvio | Aceito (etapas 1 e 2) |
| [0016](0016-reverse-additions.md) | Levar do SIMKL para o Nuvio só o que faltar (substitui o 0013) | Aceito; escrita real pendente |
