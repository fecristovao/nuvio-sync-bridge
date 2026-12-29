# ADR-0011: Painel administrativo somente leitura
- Estado: Proposto
- Data: 2026-12-29
- Responsáveis: aguardando decisão do mantenedor
- Relacionados: [ADR-0001](0001-architecture.md) (sem UI no MVP), [ADR-0005](0005-deployment.md) (sem porta pública), [ADR-0007](0007-sqlite-state.md)

## Contexto
Hoje o estado só é visto por terminal, com `status` e `sync`. Um painel mostraria vínculos, última sincronização, erros e itens retidos no navegador.

## Restrições e critérios
Limite de 128 MB, nenhum serviço novo, histórico pessoal e tokens no mesmo volume, repositório público.

## Alternativas consideradas
- **Continuar só com a CLI**: sem risco novo; exige SSH.
- **Contêiner separado lendo o volume**: isola a porta, mas dois processos passam a depender do formato do banco e o painel teria acesso aos tokens.
- **Servidor HTTP no worker, só leitura**: um processo, biblioteca padrão do Go. Uma falha no painel fica no mesmo processo que tem as credenciais.

## Decisão proposta
Adotar a terceira, desligada por padrão:
1. Só responde a `GET`. Nenhuma ação grava no SIMKL, muda modo ou vínculo.
2. Nunca mostra tokens, e-mail ou `client_id`.
3. Não publica porta no host. O acesso passa pelo Traefik, com TLS e autenticação.
4. Exige também uma senha própria. Sem ela configurada, o painel não sobe.
5. Uma falha do painel não interrompe a sincronização.

## Consequências e trade-offs
- Muda o "sem UI" do ADR-0001 e abre uma superfície de ataque que hoje não existe.
- Exige domínio ou subdomínio e configuração do Traefik.
- Ações pelo painel, como o backfill, ficam para outro ADR.

## Evidências e lacunas
Medido na máquina de desenvolvimento, com 128 MB e 1.888 itens: 10,9 MiB em espera e 12,2 MiB após 400 páginas, 10 por vez. Não testado atrás do Traefik nem na VPS.

## Validação e critérios de aceitação
Testes de acesso sem senha, métodos diferentes de `GET` e ausência de segredos nas respostas; memória abaixo do limite.

## Notas de implementação
Implementado em `feat/admin-panel` para avaliação, antes da decisão. Sem mesclar nem publicar. Senha de pelo menos 16 caracteres, porque não há bloqueio por tentativas. Uso em [panel.md](../panel.md).

## Gatilhos para revisão
Necessidade de executar ações pelo painel ou de mais de um usuário.
