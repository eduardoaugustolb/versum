# Problemas de organização e arquitetura da API

Escopo: `api/` (Go). Perspectiva: Clean Architecture, Hexagonal/Ports & Adapters e idiomatismo Go. Apenas problemas — sem os pontos positivos.

---

## 1. Build quebrado: módulo `consent/` esqueleto

- `api/internal/consent/domain/consentment_test.go` é um arquivo **vazio (0 bytes)**, **untracked** no git.
- Quebra `go vet ./...` e `go test ./...` do módulo inteiro ( erro: `expected 'package', found 'EOF'` ).
- A pasta `consent/` não tem domínio, application nem adapter implementados — apenas `adapters/postgres/` vazio e o arquivo de teste vazio.
- Efeito: CI vermelho; o repositório não pode ser considerado em baseline executável.

---

## 2. Acoplamento entre bounded contexts via porta do *provedor*

- `identityaccess/application` importa diretamente `outboxevent/application` e `outboxevent/domain`:
  - `internal/identityaccess/application/unit_of_work.go:6-13` — `Outbox outboxPorts.OutboxRepository`
  - `internal/identityaccess/application/commands/request_magic_link.go:15` — constrói `outboxDomain.NewEvent(...)`
- Viola a regra (do próprio vault) de que **interfaces são definidas pelo consumidor**. A porta `OutboxRepository` é definida pelo módulo fornecedor, e o contexto de identidade conhece o modelo de evento do outbox (IDs, tipos, payload).
- Consequência: se o mecanismo de eventos mudar, `identityaccess` quebra. Hoje está "no meio do caminho" entre hexagonal estrito e shared kernel aceito.

Ação sugerida: definir porta local em `identityaccess/application` (ex. `MagicLinkEventPublisher`) e adaptar para o outbox na composition root; OU assumir outbox como shared kernel documentado. Escolher um dos dois.

---

## 3. Rate limiting fragmentado em três lugares

- Semântica de quota vive no shared kernel: `internal/cache/rate_limit.go` (`AllowWithinWindow` é lógica de negócio dentro do pacote de infra).
- Adapter por contexto correto: `identityaccess/adapters/cache/email_request_limiter.go` (implementa a porta do application).
- Transport importa o shared kernel direto: `transport/httpapi/middleware/rate_limit.go` usa `cache.Cache` + `cache.AllowWithinWindow`.
- Resultado: duas implementações paralelas do mesmo conceito (limiter por IP no middleware, limiter por e-mail no adapter) com a lógica central em `internal/cache`, que é justamente onde não deveria estar.

Ação sugerida: mover `AllowWithinWindow` para ser detalhe de um único adapter, ou virar implementação de uma porta `RateLimiter` definida por cada consumidor. `internal/cache` deve ser biblioteca de bytes puros (Get/Set/Delete).

---

## 4. Cerimônia em operações pass-through

- `internal/catalog/application/queries/list_books.go` e `get_chapter.go`: struct + `Execute` que só delegam ao repositório.
- `internal/health/check.go`: struct `CheckHealth` com `Execute()` retornando `"ok"` fixo.

Para consultas sem transação, autorização ou orquestração, Go idiomático passa a função/interface diretamente. A avaliação anterior (set/2026) já recomendou isso; a regra ainda não foi formalizada nem aplicada.

---

## 5. Shims de compatibilidade sem motivo em módulo privado

Em `internal/` não existe "backward compatibility" (consumidores externos não podem importar):

- `internal/transport/httpapi/handler.go:30-33` — `NewRouter` "mantido por compatibilidade" (nenhum chamador).
- `internal/transport/httpapi/dependencies.go:17-21` — aliases "retained for callers" (os callers podem importar os pacotes diretamente).

Ruído sem benefício.

---

## 6. Nits de idiomatismo Go

- `internal/identityaccess/application/commands/request_magic_link.go:20` — campo `unitOfwork` (typo; deveria ser `unitOfWork`).
- `request_magic_link.go:94` — `id := uc.idGenerator.Generate()` sombreia o pacote `id` importado.
- Validação dupla de e-mail: transport faz `domain.ParseEmail` e o use case refaz `domain.ParseEmail(email.String())` (linhas 51-54). Escolher um lado.
- `cmd/api/main.go:36-40` — `godotenv.Load` é fatal se `.env` não existe; o worker tolera ausência (`os.ErrNotExist`). Em produção não há `.env` — alinhar com o worker.
- `internal/transport/httpapi/middleware/rate_limit.go:34-39` — verificação de receiver nil (`r == nil`) com comentário admitindo que é wiring bug; construtores que nunca retornam nil não precisam disso.
- `internal/database/executor.go` — doc comment quebrado no meio da frase ("repository and whatever concrete driver runs the query").
- `cmd/api/main.go` — variável `indentityAccessUnitOfWork` (typo).
- Inconsistência de nomes de arquivos de teste: `identity_access_routes_test.go` vs. pacote `identityaccess`.

---

## 7. Shared kernel sem critério documentado

- Pacotes top-level em `internal/` (`cache`, `database`, `email`, `id`, `clock`, `config`, `cryptography`, `health`) são shared kernel, mas não há regra escrita para decidir o que sobe para top-level vs. fica como adapter de contexto.
- Exemplo de violação da regra implícita: `cache.AllowWithinWindow` tem semântica de negócio mas vive no top-level.
- Sem critério, o shared kernel cresce por conveniência e vira acoplamento implícito entre contextos.

Ação sugerida: documentar a regra — *pacote top-level em `internal/` é context-free: sem semântica de negócio, sem nomes de funcionalidade; qualquer coisa com semântica de negócio desce para o contexto*.

---

## 8. Sem enforcement mecânico da direção de dependência

- O compilador garante `application → domain`, mas **não** garante que um adapter de um contexto não importe `application` de outro contexto (é exatamente o acoplamento do item 2).
- As regras do vault (`Obsidian Vault/Rules/01 - Princípios de Engenharia.md`) são prosa; nada no CI as verifica.
- Ausência de lint de boundary (`depguard` no golangci-lint) ou teste de arquitetura que varra imports.

---

## 9. Inconsistência de maturidade entre contextos

- `catalog` e `identityaccess` seguem o padrão `domain/application/adapters`.
- `consent` é esqueleto quebrado (item 1).
- `outboxevent` importa `clock` (shared kernel) — aceitável, mas os outros contextos usam o mesmo padrão de forma inconsistente.
- Sem template formal, cada novo contexto reinventa a estrutura.

---

## 10. Observações menores (não bloqueantes, mas acumulam)

- `internal/database` Executor genérico (`QueryRow/Query/Exec/CopyFrom/Begin`) é porta estilo driver — o comentário no arquivo é honesto sobre isso. Funciona, mas fique atento para não virar ORM disfarçada; o projeto já decidiu "PostgreSQL explícito".
- `health/check.go` retorna `"ok"` fixo sem verificar banco — liveness simples, não readiness (já apontado na avaliação de set/2026). Separar `/livez` e `/readyz` continua pendente.
- `transport/httpapi/catalog/response.go` já faz a tradução DTO→HTTP corretamente — manter esse padrão em novos endpoints; alguns handlers ainda usam `http.Error` direto em vez de envelope padronizado de erros.
- `AVALIACAO_ARQUITETURAL.md` (set/2026) lista problemas de produto/operacionais ainda abertos e não cobertos aqui: semântica de sincronização incompleta, readiness/observabilidade, validação HTTP, licenciamento do corpus, CI sem PostgreSQL real. Considerar reavaliação após fechar os itens 1–3 deste documento.

---

## Prioridade sugerida

1. **Item 1** — consertar o build (apagar ou completar `consent/`).
2. **Item 2** — decidir a fronteira identityaccess↔outbox (porta local ou shared kernel documentado).
3. **Item 3** — consolidar rate limit em um único adapter.
4. **Item 8** — adicionar lint de boundary ao CI.
5. **Itens 4–7, 9–10** — limpeza incremental, pode ser feita em PRs pequenos.