# ADR-0002: Contratos de API baseados em evidência
- Estado: Aceito
- Data: 2026-12-29

## Contexto
Contratos externos podem mudar; código de terceiros não comprova funcionamento atual.
## Alternativas
Presumir schemas; confiar apenas em mocks; verificar fontes e executar testes reais.
## Decisão
Registrar endpoint, método, autenticação, schema, paginação, limites, erros, fonte e commit em docs/api-contracts.md. Estados UNVERIFIED, SOURCE_VERIFIED, LIVE_VERIFIED. Preferir documentação oficial; usar terceiros como evidência secundária. Não inventar campos nem contornar autorização. Fixtures sanitizadas; mocks não equivalem a integração real.
## Consequências
Adapters podem ficar bloqueados até obter evidência. Componentes independentes podem avançar.
## Validação
Doctor somente leitura, teste real autorizado e relatório reproduzível. Revisar contratos quando upstream mudar.
