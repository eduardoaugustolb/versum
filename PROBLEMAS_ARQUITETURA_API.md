# API organization and architecture problems

Scope: `api/` (Go). Perspective: Clean Architecture, Hexagonal/Ports & Adapters, and idiomatic Go. Problems only — no positive points.

> Historical audit. For the authentication changes and deployment steps delivered since this review, see the [authentication correction dossier](api/docs/dossie-correcao-auth.md). This audit also covers catalog, health, and dependency boundaries.

---

## 1. Broken build: skeleton `consent/` module

- `api/internal/consent/domain/consentment_test.go` is an **empty file (0 bytes)**, **untracked** in git.
- It breaks `go vet ./...` and `go test ./...` for the whole module (error: `expected 'package', found 'EOF'`).
- The `consent/` folder has no domain, application, or adapter implemented — only an empty `adapters/postgres/` and the empty test file.
- Effect: red CI; the repository cannot be considered an executable baseline.

---

## 2. Coupling between bounded contexts via the provider's port

- `identityaccess/application` imports `outboxevent/application` and `outboxevent/domain` directly:
  - `internal/identityaccess/application/unit_of_work.go:6-13` — `Outbox outboxPorts.OutboxRepository`
  - `internal/identityaccess/application/commands/request_magic_link.go:15` — builds `outboxDomain.NewEvent(...)`
- Violates the rule (from the vault itself) that **interfaces are defined by the consumer**. The `OutboxRepository` port is defined by the provider module, and the identity context knows the outbox's event model (IDs, types, payload).
- Consequence: if the event mechanism changes, `identityaccess` breaks. Today it sits "halfway" between strict hexagonal and an accepted shared kernel.

Suggested action: define a local port in `identityaccess/application` (e.g. `MagicLinkEventPublisher`) and adapt to the outbox at the composition root; OR assume the outbox as a documented shared kernel. Pick one.

---

## 3. Rate limiting fragmented in three places

- Quota semantics live in the shared kernel: `internal/cache/rate_limit.go` (`AllowWithinWindow` is business logic inside the infra package).
- Correct per-context adapter: `identityaccess/adapters/cache/email_request_limiter.go` (implements the application port).
- Transport imports the shared kernel directly: `transport/httpapi/middleware/rate_limit.go` uses `cache.Cache` + `cache.AllowWithinWindow`.
- Result: two parallel implementations of the same concept (IP limiter in middleware, email limiter in adapter) with the central logic in `internal/cache`, which is exactly where it should not be.

Suggested action: move `AllowWithinWindow` to be a detail of a single adapter, or turn it into the implementation of a `RateLimiter` port defined by each consumer. `internal/cache` should be a pure byte library (Get/Set/Delete).

---

## 4. Ceremony in pass-through operations

- `internal/catalog/application/queries/list_books.go` and `get_chapter.go`: struct + `Execute` that only delegate to the repository.
- `internal/health/check.go`: struct `CheckHealth` with `Execute()` returning a fixed `"ok"`.

For queries without transaction, authorization, or orchestration, idiomatic Go passes the function/interface directly. The previous evaluation (Sep/2026) already recommended this; the rule has not yet been formalized or applied.

---

## 5. Compatibility shims without reason in a private module

In `internal/` there is no "backward compatibility" (external consumers cannot import):

- `internal/transport/httpapi/handler.go:30-33` — `NewRouter` "kept for compatibility" (no caller).
- `internal/transport/httpapi/dependencies.go:17-21` — aliases "retained for callers" (callers can import the packages directly).

Noise without benefit.

---

## 6. Idiomatic Go nits

- `internal/identityaccess/application/commands/request_magic_link.go:20` — field `unitOfwork` (typo; should be `unitOfWork`).
- `request_magic_link.go:94` — `id := uc.idGenerator.Generate()` shadows the imported `id` package.
- Duplicate email validation: transport calls `domain.ParseEmail` and the use case redoes `domain.ParseEmail(email.String())` (lines 51-54). Pick one side.
- `cmd/api/main.go:36-40` — `godotenv.Load` is fatal if `.env` is missing; the worker tolerates absence (`os.ErrNotExist`). In production there is no `.env` — align with the worker.
- `internal/transport/httpapi/middleware/rate_limit.go:34-39` — nil receiver check (`r == nil`) with a comment admitting it is a wiring bug; constructors that never return nil do not need this.
- `internal/database/executor.go` — broken doc comment mid-sentence ("repository and whatever concrete driver runs the query").
- `cmd/api/main.go` — variable `indentityAccessUnitOfWork` (typo).
- Inconsistent test file names: `identity_access_routes_test.go` vs. package `identityaccess`.

---

## 7. Shared kernel without a documented criterion

- Top-level packages in `internal/` (`cache`, `database`, `email`, `id`, `clock`, `config`, `cryptography`, `health`) are the shared kernel, but there is no written rule deciding what moves to top level vs. stays as a context adapter.
- Example of violating the implicit rule: `cache.AllowWithinWindow` has business semantics but lives at top level.
- Without a criterion, the shared kernel grows by convenience and becomes implicit coupling between contexts.

Suggested action: document the rule — *a top-level package in `internal/` is context-free: no business semantics, no feature names; anything with business semantics descends into the context*.

---

## 8. No mechanical enforcement of dependency direction

- The compiler guarantees `application → domain`, but it does **not** guarantee that an adapter of one context does not import `application` from another (exactly the coupling in item 2).
- The vault rules (`Obsidian Vault/Rules/01 - Princípios de Engenharia.md`) are prose; nothing in CI verifies them.
- Missing a boundary lint (`depguard` in golangci-lint) or an architecture test that scans imports.

---

## 9. Inconsistent maturity across contexts

- `catalog` and `identityaccess` follow the `domain/application/adapters` pattern.
- `consent` is a broken skeleton (item 1).
- `outboxevent` imports `clock` (shared kernel) — acceptable, but other contexts use the same pattern inconsistently.
- Without a formal template, each new context reinvents the structure.

---

## 10. Minor observations (not blocking, but they accumulate)

- `internal/database` generic Executor (`QueryRow/Query/Exec/CopyFrom/Begin`) is a driver-style port — the comment in the file is honest about it. It works, but watch for it turning into a disguised ORM; the project already decided "explicit PostgreSQL".
- `health/check.go` returns a fixed `"ok"` without checking the database — simple liveness, not readiness (already noted in the Sep/2026 evaluation). Separating `/livez` and `/readyz` remains pending.
- `transport/httpapi/catalog/response.go` already does the DTO→HTTP translation correctly — keep this pattern in new endpoints; some handlers still use `http.Error` directly instead of a standardized error envelope.
- `AVALIACAO_ARQUITETURAL.md` (Sep/2026) lists still-open product/operational problems not covered here: incomplete sync semantics, readiness/observability, HTTP validation, corpus licensing, CI without real PostgreSQL. Consider re-evaluation after closing items 1-3 of this document.

---

## Suggested priority

1. **Item 1** — fix the build (delete or complete `consent/`).
2. **Item 2** — decide the identityaccess↔outbox boundary (local port or documented shared kernel).
3. **Item 3** — consolidate rate limiting into a single adapter.
4. **Item 8** — add a boundary lint to CI.
5. **Items 4-7, 9-10** — incremental cleanup, doable in small PRs.