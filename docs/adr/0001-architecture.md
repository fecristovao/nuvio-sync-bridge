# ADR-0001: Worker Go independente
- Estado: Aceito
- Data: 2026-12-29

## Contexto
Nuvio Sync centraliza histórico; tracking via AIOMetadata não foi observado na TV durante testes. VPS de 1 vCPU e 2 GB RAM.
## Alternativas
Alterar player, adaptar AIOMetadata, worker independente, função agendada externa.
## Decisão
Worker Go modular, polling configurável (5 min inicial), uma réplica, sem UI no MVP. Consumir histórico concluído do Nuvio e enviar ao SIMKL. Não depender de legendas nem de scrobbling do player.
## Consequências
Consistência eventual; não oferece scrobbling em tempo real. Acesso autorizado às APIs é pré-requisito.
## Validação
Teste ponta a ponta com episódio da TV; medir CPU e RAM. Rever se API não permitir acesso ou polling.
