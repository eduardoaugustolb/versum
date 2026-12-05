# Dossiê de correção da autenticação do Versum

As migrações de autenticação foram consolidadas para recriar o banco de desenvolvimento com o esquema final. Uma instalação limpa já pode publicar a primeira versão com o seed de termos antes de emitir o magic link.

O commit `649803fb` acrescentou 7.025 linhas em 103 arquivos. Dessas, 3.309 são de testes e auxiliares e 3.716 são de implementação, SQL e configuração. Ele reuniu quatro trabalhos que podem ser validados separadamente. O commit documental seguinte, `b4873aa`, reconhece a publicação inicial dos termos e o agendamento da manutenção como pendências operacionais. [Status da autenticação](auth-known-limitations.md)

## Mapa para se orientar no código

| Se você quer acompanhar… | Abra primeiro | Depois siga para |
|---|---|---|
| Uma requisição de login ou de conta | [Rotas HTTP](../internal/transport/httpapi/identityaccess/routes.go) | [Comandos de identidade](../internal/identityaccess/application/commands/) |
| O que a API realmente inicializa | [Entrada da API](../cmd/api/main.go) | [Configuração](../internal/config/config.go) |
| Como os dados são gravados | [Unidade de trabalho](../internal/identityaccess/adapters/postgres/unit_of_work.go) | [Consultas](../internal/identityaccess/adapters/postgres/queries.go) e [migrações](../internal/database/postgres/migrations/) |
| Por que um e-mail chegou ou falhou | [Entrada do worker](../cmd/worker/main.go) | [Processador da outbox](../internal/outboxevent/application/event_processor.go) |
| Como o fluxo deveria funcionar | [Teste da jornada HTTP](../integration/identityaccess/auth_e2e_journey_test.go) | [Infraestrutura dos testes PostgreSQL](../integration/testdb/postgres.go) |

O handler HTTP valida a entrada e chama um comando. A unidade de trabalho agrupa as alterações no PostgreSQL. Ao solicitar um link, a transação grava também um evento na outbox, a fila persistida no banco. O worker lê esse evento e envia o e-mail depois. Por isso, um `202` na troca de endereço confirma que o pedido entrou na fila. A entrega depende do worker.

## 1. Migração de autenticação consolidada

A antiga `000004_access-contract` falhava se já houvesse um token. O esquema de acesso agora nasce na [000002_create-auth](../internal/database/postgres/migrations/000002_create-auth.up.sql), com a referência aos termos desde a criação de `login_tokens`. Como o banco ainda é de desenvolvimento, a sequência consolidada parte de um banco novo. Um banco com o histórico anterior precisa ser recriado para usar a nova sequência.

## 2. Publicar a primeira versão dos termos

Depois das migrações, execute o seed com o arquivo aprovado e configure o cliente para mostrar esse texto e enviar o mesmo `terms_version_id`. A jornada de integração usa a mesma operação de publicação do seed. Ela verifica a repetição do cadastro e a rejeição de texto alterado com o mesmo ID. [Comando de publicação](auth-known-limitations.md#publishing-the-first-terms-version)

## 3. Exigir configuração da troca de e-mail no worker

O worker encerra na partida se `EMAIL_CHANGE_CONFIRM_URL` estiver ausente. Com uma URL válida, registra o handler que envia o link ao novo endereço. Se o worker estiver parado, o `202` da API confirma apenas que o pedido entrou na fila. [Configuração do worker](../cmd/worker/main.go)

## 4. Executar retenção e preparar a recriptografia

O worker roda a limpeza de identidade e da fila na partida e a cada hora, em paralelo à entrega de e-mails. Na parada, espera a limpeza terminar antes de fechar o banco. Os testes verificam a primeira execução no PostgreSQL e o agendamento com um relógio simulado. [Worker](../cmd/worker/main.go) · [Teste com PostgreSQL](../cmd/worker/retention_test.go) · [Teste de agendamento](../cmd/worker/retention_schedule_test.go)

A recriptografia ainda precisa de um ponto de execução para a rotação de chaves. Antes de retirar uma chave, verifique os e-mails de usuários, o conteúdo pendente da fila e os registros de troca de e-mail, que também guardam o novo endereço criptografado. [Rotina de recriptografia](../internal/identityaccess/application/commands/reencrypt_user_emails.go) · [Leitura do endereço na troca](../internal/identityaccess/adapters/postgres/email_change_token_repository.go)

## Verificação local e revisão em entregas pequenas

Execute a partir de `api/`, com `DATABASE_URL` apontando para um PostgreSQL descartável. O helper de integração cria e apaga esquemas. Sem essa variável, os testes que precisam de PostgreSQL são pulados. Consulte as instruções já mantidas no repositório. [Testes de integração](integration-tests.md)

```bash
go test -count=1 -v ./integration/identityaccess ./integration/outboxevent
go test -count=1 ./...
```

A validação local usa um servidor HTTP simulado para o Resend. Envio real e configuração de produção continuam sendo verificações de deploy.
