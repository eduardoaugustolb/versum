# Inventário e execução dos testes de adapters

Análise de 23/10/2026. A cobertura é descrita por comportamento; testes unitários com doubles não são classificados como integração com serviços reais.

## O que já existia

| Área | Arquivos | Comportamentos existentes |
| --- | --- | --- |
| Usuários / PostgreSQL | `integration/identityaccess/user_repository_test.go` | Criação, busca por ID/e-mail, ausência e migração da versão de lookup, usando protetor de e-mail fake. |
| Tokens / PostgreSQL | `integration/identityaccess/login_token_repository_test.go` | Criação, busca, consumo e ausência. |
| Sessões / PostgreSQL | `integration/identityaccess/session_repository_test.go` | Persistência, listagem, revogação, rotação concorrente com revogação de família, monotonicidade do uso e proteção contra reativação. |
| Consumo de magic link | `integration/identityaccess/consume_magic_link_test.go` | Sessão e consumo atômicos, rollback por conflito, consumo concorrente único, token ausente/expirado/reutilizado. |
| Exclusão de usuário | `integration/identityaccess/delete_user_test.go` | Sessão revogada enquanto a exclusão aguarda lock. |
| Catálogo / PostgreSQL | `integration/catalog/` | Leitura e ordenação de partes, capítulo ausente, escrita de livro, commit de conteúdo/versão e rollback por conflito ou falha de versão. |
| Outbox / PostgreSQL | `integration/outboxevent/repository_test.go` | Publicação com protetor fake, claims concorrentes, recuperação de lease, retry agendado, descarte do payload terminal e cascata por usuário. |
| Redis | `internal/cache/redis/*_test.go` | Cliente Redis com servidor miniredis: CRUD, expiração, pipeline, erros, cancelamento e batches concorrentes. Não usa Redis de produção. |
| HTTP | `internal/transport/httpapi/*_test.go` | Rotas, validação de entrada, rate limit por IP/e-mail e indisponibilidade do cache. Usa repositórios doubles e miniredis. |
| Outros adapters | `internal/identityaccess/adapters/cryptography/`, `internal/outboxevent/adapters/polling/`, `internal/transport/httpapi/routing/chiadapter/` | Criptografia de e-mail, HMAC, tokens aleatórios, roteamento, continuidade/cancelamento do worker. |
| Repositórios com doubles | `internal/{identityaccess,catalog,outboxevent}/adapters/postgres/*_test.go` | Mapeamento, erros e transações simuladas. Complementam os testes reais de SQL. |

## Lacunas encontradas e implementadas

| Lacuna | Implementação |
| --- | --- |
| Emissão de magic link sem teste da transação completa | `integration/identityaccess/request_magic_link_test.go`: usuário, hash do token e evento com AES-GCM real; reemissão reutiliza usuário; falha na outbox desfaz todos os writes. |
| Outbox testada apenas com criptografia fake | `integration/outboxevent/cryptography_test.go`: ciphertext persistido, chave histórica indisponível, preservação de payload e lease, restauração de chave e recuperação com incremento de tentativa. |
| Lease incorreto/expirado não verificado em todas as mutações | Mesmo arquivo: Complete, Retry e Fail rejeitam o proprietário incorreto e o instante exato da expiração; evento continua recuperável. |
| Protetor de payload sem testes próprios | `internal/outboxevent/adapters/cryptography/aesgcm_payload_protector_test.go`: round trip, nonces diferentes, versão, adulteração, truncamento e chave desconhecida. |
| Limiter de e-mail sem teste direto com Redis | `integration/cache/email_request_limiter_test.go`: exatamente 10 permissões entre 32 concorrentes, isolamento por e-mail, expiração, chave sem endereço em claro, cancelamento e falha do cache. Usa miniredis. |
| Resend sem teste do contrato de saída | `internal/email/resend/sender_test.go`: SDK real contra servidor HTTP local; método, caminho, autenticação, destinatário, remetente, HTML/texto, idempotency key, erros 401/429/500 e cancelamento. Não envia e-mails externos. |
| Executor PostgreSQL sem teste direto | `integration/database/executor_test.go`: CopyFrom, Query, QueryRow, Exec, commit, rollback, isolamento de writes não confirmados, savepoint e rollback após erro no CopyFrom. |
| ReplaceBook sem validação do resultado persistido | `integration/catalog/repository_test.go`: catálogo vazio, ordenação dos livros, substituição/remove versículos antigos, preserva outro livro e aceita substituição vazia. |

## Testes existentes que precisavam de alteração

- Os setups de identityaccess, catálogo e outbox compartilhavam tabelas, IDs fixos e operações DELETE/TRUNCATE. Agora cada teste recebe um schema exclusivo, com as migrações reais aplicadas automaticamente, usando `integration/testdb.New`.
- O helper fecha o pool e remove seu schema mesmo se o teste falhar, com contexto de limpeza independente do contexto cancelado do teste.
- O teste de leitura do catálogo ignorava erros de limpeza; as limpezas redundantes foram removidas, pois o schema nasce vazio.
- A suíte de publicação alterava uma constraint compartilhada. A constraint agora pertence apenas ao schema daquele teste.
- A conexão que falhava no Ping no antigo helper de identityaccess podia ficar aberta; a criação/limpeza foi centralizada no helper.

## Como executar

Sem `DATABASE_URL`, os testes PostgreSQL são explicitamente pulados. Os demais testes, incluindo HTTP local e miniredis, continuam executando.

```sh
go test ./...
```

Para exercitar também os adapters PostgreSQL, use um banco de teste e um usuário com permissão para criar schemas. O helper não depende de migrações previamente aplicadas e não modifica tabelas do schema público.

```sh
DATABASE_URL='postgres://postgres:test@127.0.0.1:55440/postgres?sslmode=disable' go test -race -count=1 ./...
```

Go é a linguagem nativa deste serviço; não há instalação ou execução de pacotes JavaScript envolvida na suíte.

## Limites da cobertura

- Miniredis verifica integração com o cliente e o protocolo em um servidor simulado; diferenças específicas de versão, cluster e failover do Redis exigem testes de infraestrutura próprios.
- O servidor HTTP local verifica a integração com o SDK Resend; disponibilidade, credenciais reais e entrega ao destinatário dependem do provedor.
- Há testes dos fluxos de aplicação com PostgreSQL e testes HTTP com doubles. Uma jornada única HTTP → PostgreSQL → polling → provedor de e-mail ainda é uma camada adicional de end-to-end, não coberta por esta suíte.
- A aplicação das migrações de subida é exercitada em todos os schemas. Reversão de migrações e compatibilidade entre versões de produção não são verificadas aqui.

## Validação realizada

- Suíte completa com PostgreSQL 17 descartável, `go test -race -count=1 ./...`: aprovada, incluindo todas as integrações PostgreSQL, sem skips por falta de banco e sem corridas detectadas.
- Uma execução anterior da suíte também passou com PostgreSQL 16; a validação final acima inclui os últimos cenários de falha de CopyFrom e o contador HTTP sincronizado.
- `git diff --check`: aprovado.
- Foram acrescentadas 10 funções de teste, com subcenários para status HTTP, leases, commit/rollback e entradas criptográficas inválidas.
