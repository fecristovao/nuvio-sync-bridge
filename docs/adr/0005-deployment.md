# ADR-0005: Deploy Docker/Dokploy e segurança
- Estado: Aceito
- Data: 2026-12-29

## Contexto
VPS pequena, Docker Swarm/Dokploy e Dozzle existentes; repositório público.
## Alternativas
Binário manual, container independente, serviço com infraestrutura adicional.
## Decisão
Docker multi-stage, usuário não root, uma réplica, sem porta pública, logs JSON sanitizados, graceful shutdown e healthcheck. Rede externa configurável (dokploy-network como candidata). Secrets fora do Git; TLS obrigatório; sem Docker socket. CI com testes, vet, race e build; GHCR versionado após validação. Meta inicial de limite de memória 128 MB, sujeita a medição.
## Consequências
Configuração e segredos fornecidos no deploy. Nenhuma mudança em serviços existentes.
## Validação
Build e execução local, healthcheck, consumo medido; verificar compatibilidade Compose/Swarm. Deploy real somente autorizado.
