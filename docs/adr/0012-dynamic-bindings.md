# ADR-0012: Vínculos gerenciados pela CLI
- Estado: Proposto
- Data: 2026-12-29
- Responsáveis: aguardando decisão do mantenedor
- Relacionados: [ADR-0006](0006-identity.md), [ADR-0007](0007-sqlite-state.md), [ADR-0011](0011-admin-panel.md)

## Contexto
Os vínculos vêm de `BRIDGE_BINDINGS`, um JSON montado à mão com UUIDs copiados de `profiles`. É fácil errar, e cada mudança exige novo deploy.

## Restrições e critérios
Um perfil nunca pode alimentar a conta de outro. A configuração atual em produção precisa continuar funcionando.

## Alternativas consideradas
- **Manter a variável**: simples e reproduzível; a edição continua manual.
- **Gerar o JSON por comando**: elimina o erro de digitação sem mudar a fonte de verdade; ainda exige deploy.
- **Guardar os vínculos no SQLite**: dispensa deploy, mas muda o schema, e restaurar um backup antigo restauraria também vínculos antigos.

## Decisão proposta
Começar pela segunda: um comando que lista perfis e contas autorizadas e imprime o `BRIDGE_BINDINGS` pronto para colar. Só adotar o SQLite se os vínculos passarem a mudar com frequência.

## Consequências e trade-offs
- Sem mudança de schema, de backup ou de rollback.
- Alterar um vínculo continua exigindo um deploy.

## Validação e critérios de aceitação
A saída do comando precisa ser aceita pela própria validação de `BRIDGE_BINDINGS`; perfil inexistente ou conta sem autorização são recusados.

## Notas de implementação
Implementado em `feat/bindings-command` para avaliação, antes da decisão. Sem mesclar nem publicar. O comando também confere no SIMKL se a autorização salva é mesmo da conta informada.

## Gatilhos para revisão
Vínculos mudando com frequência, ou um painel que precise editá-los.
