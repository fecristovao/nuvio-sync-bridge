# Plano de implementação

O andamento e os resultados ficam em [IMPLEMENTATION_STATUS.md](../IMPLEMENTATION_STATUS.md); contratos em [api-contracts.md](api-contracts.md); decisões em [adr/](adr/README.md).

## Fases
0. **Investigação**: contratos com fonte e lacunas.
1. **Fundação**: módulo Go, configuração, domínio, logging, HTTP comum, CLI.
2. **Nuvio**: descoberta, sessão, perfis, snapshot paginado com verificação de consistência.
3. **SIMKL**: device flow, renovação, conta, resolução de IDs, reconciliação, escrita.
4. **Motor**: SQLite, lease, preview, future-only, backfill, falhas e reinício.
5. **Deploy**: imagem, Compose/Swarm, healthcheck, CI, documentação.
6. **Validação real**: exige credenciais e autorização do mantenedor.

## Desenho do ciclo
1. Obter lease da associação.
2. Autenticar no Nuvio e conferir conta e perfil.
3. Ler o cursor; se não mudou, reaproveitar o estado salvo.
4. Se mudou, ler o snapshot completo e validar consistência.
5. Registrar itens novos como pendentes. Sem baseline, future-only bloqueia.
6. Sem pendências, encerrar **sem chamar o SIMKL**.
7. Conferir a conta SIMKL, resolver títulos novos (até 20 por ciclo) e checar o catálogo.
8. Consultar o destino e separar o que já está assistido.
9. Em preview, mostrar o plano. Caso contrário, gravar em lotes, reler e persistir só o confirmado.

## Riscos
- Contratos podem diferir em produção: decodificação estrita e falha explícita.
- Escrita ambígua: nunca repetir sem reconciliar; não há promessa de exactly-once.
- Numeração divergente: item fica pendente com motivo.
