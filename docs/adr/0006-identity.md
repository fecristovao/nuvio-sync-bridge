# ADR-0006: Identidade e associação explícita
- Estado: Aceito
- Data: 2026-12-29

## Contexto
Vários perfis Nuvio podem compartilhar infraestrutura, mas não devem compartilhar histórico acidentalmente.
## Alternativas
Conta global, associação por nome, associação explícita por IDs estáveis.
## Decisão
Binding por identidade de conta Nuvio, perfil e conta SIMKL verificada. Bloquear duplicidade de destino salvo autorização. IDs externos tipados; sem matching por título ou inferência de episódios. Temporada zero distinta de ausência. IDs desconhecidos ficam pendentes; anime sem mapeamento confiável não é enviado.
## Consequências
Alguns registros exigirão resolução posterior. Tokens não são identidade.
## Validação
Testar isolamento, conta incorreta, IDs inválidos, temporadas especiais e numeração divergente.
