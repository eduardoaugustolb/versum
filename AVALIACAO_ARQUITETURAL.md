# Versum architectural assessment

**Assessment date:** September 7, 2026
**Scope:** branch `feat/auth`, `Obsidian Vault/` documentation, Go API implementation, biblical corpus, migrations, existing tests, and automations.
**Goal:** provide evidence and options so technical leadership can decide how to simplify the architecture, fix inconsistencies, and prepare the product for evolution and scale.

## Executive summary

The stack and macro architecture are suitable for the product. Go, PostgreSQL, `pgx`, `chi`, SQLite on mobile, and a stateless API form a simple base capable of serving significant scale without microservices.

The main problem is not the technology choices. It is the distribution of complexity:

- the project still needs to control the amount of abstractions as new
  modules enter the monolith;
- synchronization, observability, and operations remain incomplete;
- authentication is in an implementable planning stage, with initial migrations
  created, but it does not yet have handlers and use cases;
- the catalog is implemented, tested, and separated as a completed delivery;
- the API already has its own CI, although operational coverage can still grow.

The main recommendation is to keep a **modular Go monolith**, assume PostgreSQL explicitly, use small semantic interfaces defined by consumers, and remove infrastructure abstractions without a second real case. Before expanding the backend, the synchronization and authentication contracts must be formalized.

## General conclusion

| Dimension | Assessment | Summary |
| :-- | :-- | :-- |
| Stack | Adequate | Go, PostgreSQL, `pgx`, `chi`, Expo/React Native, and SQLite are coherent choices. |
| Macro architecture | Adequate | Monorepo and modular monolith are sufficient; there is no justification for microservices. |
| Go idiomatism | Evolving | The `dbexec` port is small and neutral; new abstractions must keep being justified by real use cases. |
| Domain boundaries | Coherent in the catalog | The repository uses `dbexec`, while the concrete PostgreSQL adapter stays isolated in `internal/adapters/postgres`. |
| Scalability | Potentially good, not yet demonstrated | The API can be stateless, but readiness, observability, event strategy, and deploy process are missing. |
| Synchronization | High risk | The product's core differentiator still lacks complete semantics and an operational model. |
| Security | In implementation | The authentication contract, encryption of personal data, and migrations are documented; the HTTP flow is still missing. |
| Tests and delivery | Functional baseline | `go test ./...`, `go vet ./...`, race, and API CI exist; operational checks still need expansion. |
| Corpus | Implemented | Transactional seed per book, version publication, and manifest hash are implemented; licensing remains pending. |

## Documented architecture

The intended architecture is:

```text
Next.js web -----------------+
                             |
React Native/Expo Android ---+--> Go/chi API --> PostgreSQL
  +-- SQLite + outbox        |          +-----> Redis
                             |          +-----> S3
                             |          +-----> email/FCM
                             |
                             +--> Go worker for async jobs
```

Documented responsibilities:

- Go API: public contract, authentication, business rules, and synchronization;
- Go worker: reminders, async generation, and maintenance;
- PostgreSQL: synchronized state and operational projection of the catalog;
- versioned corpus: authority over biblical content;
- Redis: cache, rate limit, and short locks;
- S3: sharing images;
- Android: local content, reading state, and outbox in SQLite.

References:

- `Obsidian Vault/Docs/Architecture/Visão Geral.md:18-50`
- `Obsidian Vault/Docs/Architecture/Visão Geral.md:88-95`
- `Obsidian Vault/Docs/Architecture/Sincronização Offline.md:18-29`

## Positive points

- The product vision is clear, private, and without unnecessary social scope.
- Go and PostgreSQL are suitable for a reading, authentication, and synchronization API.
- `pgx` and `chi` offer low overhead and little accidental complexity.
- Current handlers are stateless, favoring horizontal scale.
- The code propagates `context.Context` down to persistence.
- Queries use parameters, with no SQL built by concatenation.
- Small repository interfaces close to consumers are a good direction.
- SQLite with outbox is appropriate for an offline-first Android app.
- PostgreSQL as authority and cache as disposable data is a correct principle.
- The corpus has deterministic generation, manifest, hashes, and integrity checks.
- There is no unnecessary concurrency or global state in the current code.
- The API's external dependencies are reduced.

## Priority findings

### 1. Database portability should not be an implicit goal

**Severity:** high
**Category:** idiomatism, complexity, and architectural boundaries

The catalog now assumes PostgreSQL explicitly. The old generic SQL abstraction was replaced by `internal/ports/dbexec`, a small port without `pgx` types; the `postgres.PgxExecutor` adapter knows the concrete driver.

This claim does not hold: another database would require changes to queries, types, transaction semantics, and possibly error handling.

The port does not promise switching databases without changing queries or semantics:

```go
type Executor interface {
    QueryRow(ctx context.Context, query string, args ...any) Row
    Query(ctx context.Context, query string, args ...any) (Rows, error)
    Exec(ctx context.Context, query string, args ...any) error
}
```

The remaining risk is keeping the generic port larger than the use cases require. Queries remain PostgreSQL-specific by using `$1`, `ON CONFLICT`, and `COPY`.

Consequences of the current decision:

- more interfaces and adapters to maintain;
- the adapter can be replaced in tests without leaking `pgx` into the application;
- no illusory portability promise between databases.

Evidence:

- `Obsidian Vault/Plans/Archive/02 - Catálogo Bíblico.md:33-53`
- `Obsidian Vault/Docs/Architecture/Visão Geral.md:74-81`
- `api/internal/ports/dbexec/executor.go:1-20`
- `api/internal/adapters/postgres/pgx_executor.go:1-30`

**State:** decision applied to the catalog. Only introduce support for another database when there is a concrete requirement.

### 2. Driver separation was fixed in the catalog

**Severity:** high
**Category:** boundaries and maintainability

The rules determine that:

- ports are defined in the use case that depends on them;
- external adapters stay outside the domain;
- dependencies point inward;
- SQL is known only by the PostgreSQL adapter.

The catalog keeps its queries next to the functionality, but execution is done through the `dbexec` port. The domain and use cases do not import `pgx`; only the PostgreSQL adapter knows the driver.

Evidence:

- `Obsidian Vault/Rules/01 - Princípios de Engenharia.md:16-25`
- `Obsidian Vault/Rules/01 - Princípios de Engenharia.md:39-82`
- `api/internal/catalog/postgres/repository.go:1-20`
- `api/internal/ports/dbexec/executor.go:1-20`

The recorded decision is a pragmatic vertical slice with driver isolation:

| Approach | Advantage | Cost |
| :-- | :-- | :-- |
| Pragmatic vertical slice | Fewer packages and indirection; SQL close to the functionality | `catalog` stops being a pure domain and starts including infrastructure |
| Ports & Adapters | Explicit dependency direction; domain without SQL | One more package and wiring, justifiable where there is real business logic |

**State:** fixed for the catalog. The authentication module must follow the same direction.

### 3. Excessive ceremony for simple operations

**Severity:** medium
**Category:** Go idiomatism

The pattern determines a struct and an `Execute` method for each operation. `ListBooks` and `GetChapter`, in the current state, only delegate to the repository.

This pattern can be useful when there is authorization, transaction, multiple dependencies, invariants, or orchestration. In pass-through queries it increases:

- number of files;
- constructors;
- pointers and wiring;
- fakes and delegation tests;
- change surface for a simple operation.

**Recommendation:** use functions or small services for simple operations. Introduce an explicit use case when there is observable business behavior, not as a mandatory rule for every query.

### 4. The API baseline was restored

**Severity:** resolved; low as residual risk
**Category:** implementation and delivery

The composition root now creates the PostgreSQL pool, confirms the connection with `Ping`, injects catalog and health into the router, closes the pool, and handles graceful shutdown:

- `api/cmd/api/main.go:22`
- `api/internal/transport/httpapi/router.go:9`
- `api/internal/transport/httpapi/dependencies.go:8-16`

The current check with `go test ./...` passes in all API packages.

Evidence: `api/cmd/api/main.go`, `api/internal/transport/httpapi/router.go`, and `.github/workflows/api-ci.yml`.

**State:** resolved for the current baseline. Readiness, observability, and real integration with a CI database remain operational work.

### 5. The chapter contract was fixed in persistence

**Severity:** resolved; low as residual risk
**Category:** correctness

`FindChapter` now joins with `books`, fills `BookName`, closes the rows, and validates the error after iteration.

Evidence:

- `api/internal/catalog/domain/chapter.go`
- `api/internal/catalog/postgres/queries.go:5-11`
- `api/internal/catalog/postgres/repository.go:71-108`

Application and transport tests cover the contract; integration with a database remains the desirable additional verification for the CI environment.

**State:** resolved in the catalog repository.

### 6. Synchronization semantics are incomplete

**Severity:** high
**Category:** domain, concurrency, and scalability

Synchronization is the product's main distributed problem. The documentation defines idempotent events and a monotonic projection, but does not specify:

- the exact meaning of "progress";
- the difference between current position and greatest historical advance;
- the canonical order between books, chapters, and parts;
- out-of-order reading;
- rereading;
- explicit reset;
- marking and unmarking chapters;
- unique key `(user_id, device_id, sequence)`;
- detection of gaps in the local sequence;
- trust or not in the client clock;
- maximum synchronization batch size;
- concurrency in projection updates;
- partial retries;
- protocol versioning;
- retention, compaction, or archiving of events.

Evidence:

- `Obsidian Vault/Docs/Architecture/Sincronização Offline.md:18-29`
- `Obsidian Vault/Docs/Decisions/002 - Progresso por Eventos.md:19-34`

A user can return to Genesis after reaching Psalms. In that scenario, "resume reading" and "greatest point reached" represent different states and cannot share the same projection.

**Recommendation:** do not implement generic event sourcing. Specify typed operations, record them in an idempotent inbox, and update projections transactionally. Define server cursors, batch limits, and retention before implementation.

### 7. The seed publishes a faithful and atomic projection

**Severity:** high
**Category:** data and operations

The corpus is the authority over content, while PostgreSQL is a projection. The seed replaces each book inside a transaction and publishes the manifest hash in `catalog_version`.

Problems:

- publication still needs operational validation of counts and hashes in the deploy environment;
- the seed traverses the whole corpus, but execution and rollback must be covered by the integration pipeline;
- licensing and provenance remain pending.

Evidence:

- `Obsidian Vault/Plans/Archive/02 - Catálogo Bíblico.md:59-65`
- `Obsidian Vault/Plans/Archive/02 - Catálogo Bíblico.md:92-93`
- `Obsidian Vault/Plans/Archive/02 - Catálogo Bíblico.md:462-474`
- `api/internal/adapters/postgres/migrations/000001_create-catalog.up.sql:1-18`

**State:** the main strategy is implemented. Automating publication validations in the pipeline and documenting licensing remain.

### 8. The catalog schema protects the main invariants

**Severity:** medium
**Category:** data integrity

The catalog schema already has constraints for positive numbers, non-empty text, valid testament, and references between books and verses:

```sql
CHECK (chapter_count > 0)
CHECK (chapter > 0)
CHECK (number > 0)
CHECK (part > 0)
CHECK (length(trim(text)) > 0)
```

Points that still deserve a future decision:

- there is no translation or version dimension for future multiple corpora;
- there is no constraint relating the largest chapter to `chapter_count`.

Evidence:

- `api/internal/adapters/postgres/migrations/000001_create-catalog.up.sql:1-18`

**State:** schema foundations hardened; publication validations remain in the seed.

### 9. The service is not yet ready for horizontal operation

**Severity:** high before production
**Category:** operations and scalability

Although the handlers are stateless and the server already has timeouts, boot `Ping`, and graceful shutdown, the following are still missing:

- separate liveness and readiness;
- request ID;
- panic recovery and observation;
- structured logs per request;
- metrics for latency, status, and pool saturation;
- tracing or correlation between API and worker;
- metrics for backlog, retries, and age of the oldest event;
- SLOs, alerts, and dashboards;
- real readiness tied to the database;
- reproducible migration and seed process in deploy.

The current health check is simple liveness and does not represent database readiness:

- `api/internal/health/check.go:13-15`

**Recommendation:** separate `/livez` and `/readyz`, connect readiness to the database, and add minimal instrumentation before multiple replicas or production deploy.

### 10. External services are being anticipated

**Severity:** medium
**Category:** premature complexity

The overview already reserves adapters for Redis, S3, FCM, and Discord.

Evaluation by technology:

| Technology | Assessment |
| :-- | :-- |
| PostgreSQL | Necessary and adequate |
| `pgx` | Adequate and idiomatic |
| `chi` | Adequate, simple, low coupling |
| SQLite on mobile | Necessary for offline-first |
| S3 | Justifiable for shared images |
| FCM | Justifiable if remote notifications exist |
| Redis | Defer until there is a measured need for cache, distributed rate limit, or locks |
| Discord | No documented product requirement |
| Separate worker | Create when concrete async jobs exist |

Evidence:

- `Obsidian Vault/Docs/Architecture/Visão Geral.md:39-50`

**Recommendation:** do not provision or abstract dependencies without an implemented use case. PostgreSQL can serve the first version of jobs, leases, and simple controls.

### 11. Authentication is in implementation

**Severity:** high before implementation
**Category:** security

The initial decisions are adequate: single-use magic link, hash in the database, `httpOnly` cookie, per-device session, and allowlisted redirects.

The `03 - Autenticação e Sessões` plan now defines single-use magic link, atomic consumption, expiration, revocable sessions, redirect allowlist, protection against enumeration, and encryption of personal data. The `000003_create-auth` migrations already define users, token hashes, sessions, and key versions.

What is still missing is implementing the use cases, handlers, middleware, email sending, rate limiting, and concurrency tests. Explicit association with a device and the Android client are left for a future stage.

Evidence:

- `Obsidian Vault/Docs/Architecture/Autenticação e Sessões.md:18-29`

**Recommendation:** implement the current plan, including threat model, HTTP contract, key management, and tests before releasing private routes.

### 12. The corpus has a licensing risk

**Severity:** high for publication
**Category:** legal and distribution

The repository distributes the biblical text, but does not clearly document:

- translation used;
- original source;
- rights holder;
- content license;
- right of redistribution and transformation;
- required attribution;
- process for editorial corrections.

The code's MIT license does not automatically grant rights over the corpus.

**Recommendation:** separate code license and data license, register provenance, and confirm the right of distribution before web publication or store release.

## Other concrete implementation problems

### Result sets are closed explicitly

`ListBooks` and `FindChapter` execute `defer rows.Close()` and check `rows.Err()` after iteration:

- `api/internal/catalog/postgres/repository.go:47-69`
- `api/internal/catalog/postgres/repository.go:71-108`

**State:** resolved in the catalog repository.

### HTTP validation is incomplete

Chapters `0`, negative, and non-numeric are rejected in the handler before persistence. Explicit limits for some public parameters are still missing.

Also missing:

- limit and format of `bookId`;
- standardized error contract;
- API versioning;
- OpenAPI or equivalent contract;
- ETag and `Cache-Control` for immutable content;
- body and header limits.

### Unit tests hide integration errors

The unit, HTTP, and integration tests cover part of the contract. Coverage still needs to grow for:

- real queries;
- PostgreSQL types and scans;
- `up` and `down` migrations of the new authentication tables;
- `BookName` population;
- real verse ordering;
- row closing;
- readiness;
- complete authentication and key rotation flows.

### Local PostgreSQL is published on all interfaces

`infra/docker-compose.yml` publishes `5432:5432` and uses trivial credentials. For local development it is safer to use `127.0.0.1:5432:5432`. Shared environments must use external secrets and not publish the database directly.

### API CI exists, but needs to expand operational coverage

The `.github/workflows/api-ci.yml` workflow covers `api/**` with build, vet, tests, and race tests. Local hooks do not replace remote CI, and the pipeline can still gain a real PostgreSQL for migrations, seed, and integration.

The current pipeline runs:

```text
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

A future step should bring up PostgreSQL and run migrations, seed, and integration tests.

## Recommended architecture

### Direction

Keep a modular Go monolith, organized by business capabilities, with concrete adapters and few levels of indirection.

```text
api/
  cmd/api/
    main.go

  internal/catalog/
    service.go
    types.go
    repository.go

  internal/progress/
    service.go
    events.go
    repository.go

  internal/auth/
    service.go
    repository.go

  internal/postgres/
    catalog.go
    progress.go
    auth.go
    migrations/

  internal/httpapi/
    catalog.go
    progress.go
    auth.go
    middleware.go
    router.go
```

An equally valid alternative is placing adapters below the functionality, for example `internal/catalog/postgres`. The essential point is to keep a consistent dependency direction and eliminate the generic SQL abstraction.

### Proposed principles

- Interfaces are defined by whoever consumes them.
- Interfaces describe semantic operations, not generic driver APIs.
- The PostgreSQL adapter uses `pgx` directly.
- Simple functions do not need to become structs with `Execute`.
- Services are used when there is business behavior or orchestration.
- Transactions belong to the business operation boundary.
- HTTP DTOs are separated when the public contract differs from the internal model.
- PostgreSQL is the first choice; Redis only enters with proven need.
- A separate worker exists only when there are concrete jobs and a retry policy.
- No microservice without an independent need for scale, security, availability, or ownership.

## Proposed synchronization strategy

Before coding, define a specification with:

```text
SyncOperation
  operation_id
  user_id
  device_id
  device_sequence
  operation_type
  payload
  client_created_at
  received_at
  protocol_version
```

Minimum guarantees:

- uniqueness of `(user_id, device_id, device_sequence)`;
- globally unique `operation_id`;
- processing and projection in the same transaction;
- response with accepted, rejected, and server cursor operations;
- limited batches;
- idempotent retries;
- no decision based only on the client clock;
- separate projections for current position, greatest advance, and completed chapters;
- explicit reset and correction policy;
- retention or compaction of the log;
- metrics for lag, conflicts, retries, and failures.

This approach preserves the advantages of events without adopting event sourcing as a global architecture.

## Proposed scale strategy

### Initial phase

- One stateless Go API.
- One PostgreSQL with pool, backups, and metrics.
- Catalog with ETag and `Cache-Control`.
- Static corpus or atomically published projection.
- Idempotent inbox for synchronization.
- Simple jobs in PostgreSQL, if needed.
- No Redis until there is load or a concrete distributed requirement.

### Horizontal scale

- Multiple API replicas behind a load balancer.
- Readiness tied to the capacity to serve traffic.
- Shutdown and connection draining.
- Pool sized per replica and by PostgreSQL's total limit.
- Idempotent and transactional operations.
- Metrics and alerts before optimizations.

### Evidence-driven evolution

- CDN for public and immutable content.
- Redis for rate limit or cache only if PostgreSQL/CDN do not suffice.
- Partitioning of the events table after known volume and access pattern.
- External queue when PostgreSQL jobs do not meet throughput or isolation.
- Separate services only for proven operational or organizational need.

## Decisions requested from the Tech Lead

| ID | Decision | Recommended option |
| :-- | :-- | :-- |
| D1 | Backend architectural model | Modular monolith with small ports, without dogmatic application of Clean Architecture |
| D2 | Persistence abstraction | Remove `sql.Executor`; assume PostgreSQL and use `pgx` in the adapter |
| D3 | SQL repository location | PostgreSQL adapter outside the functionality core, or vertical slice assumed explicitly |
| D4 | Use-case pattern | Do not require struct + `Execute` for pass-through operations |
| D5 | Catalog authority | Define whether it will be a static artifact or a versioned, atomic PostgreSQL projection |
| D6 | Progress model | Separate current position, greatest advance, and completion; formalize sync operations |
| D7 | Event strategy | Idempotent inbox + projections, without global event sourcing |
| D8 | Redis and worker | Defer until there is a concrete use case and operational requirement |
| D9 | API contract | Adopt OpenAPI or a formal equivalent contract before multiple clients |
| D10 | Minimum quality | Mandatory CI with build, vet, tests, race, and PostgreSQL integration |
| D11 | Operations | Readiness, shutdown, logs, metrics, and migration process before production |
| D12 | Corpus | Resolve license, provenance, versioning, and atomic publication |

## Recommended plan

### Priority 0: keep the baseline executable

1. Keep `go test ./...`, `go vet ./...`, and `go test -race ./...` green.
2. Cover migrations and seed in a CI PostgreSQL.
3. Keep composition root, timeouts, and graceful shutdown under test.

### Priority 1: complete authentication

1. Implement the magic link and session use cases.
2. Implement email sending, cookies, middleware, and allowlist.
3. Integrate encryption, blind HMAC, key rotation, and LGPD lifecycle.
4. Cover concurrency, expiration, revocation, and absence of secrets in logs.
5. Run the auth migrations in PostgreSQL integration.

### Priority 2: implement synchronization

1. Implement the complete progress semantics.
2. Implement the sync protocol, idempotency, and reconciliation.
3. Formalize the HTTP contract for web and mobile.
4. Resolve corpus license and provenance.

### Priority 3: prepare operations

1. Separate liveness and readiness.
2. Add request ID, panic recovery, and structured logs.
3. Add HTTP, PostgreSQL, and synchronization metrics.
4. Define minimum SLOs and alerts.
5. Test migrations, rollback, concurrency, and partial failures.

### Priority 4: evolve only by need

1. Implement the worker when there are real jobs.
2. Introduce S3 when image sharing is implemented.
3. Introduce FCM if remote reminders are a product decision.
4. Introduce Redis after load measurement or a concrete distributed requirement.
5. Consider partitioning or an external queue only with operational evidence.

## Verifications performed

| Verification | Result |
| :-- | :-- |
| `api: go test ./...` | Passed on September 7, 2026 |
| `api: go vet ./...` | Passed on September 7, 2026 |
| `api: go test -race ./...` | Passed on September 7, 2026; PostgreSQL integration was skipped without `DATABASE_URL` |
| `bible/tools: go test ./...` | Passed in the previous assessment |
| `tools/vaultlint: go test ./...` | Passed in the previous assessment |

## Assessment limitations

- The analysis represents branch `feat/auth` on September 7, 2026; the authentication migrations are versioned in commit `6cd47f5`.
- Web, mobile, worker, and synchronization do not yet have enough implementation for code review.
- Authentication has a contract and migrations, but no complete executable flow.
- No load testing, offensive security, or disaster recovery tests were performed.
- The licensing analysis identifies missing documentation; it is not a legal opinion.

## Main references

- `Obsidian Vault/PRD.md`
- `Obsidian Vault/Rules/01 - Princípios de Engenharia.md`
- `Obsidian Vault/Rules/02 - Segurança.md`
- `Obsidian Vault/Docs/Architecture/Visão Geral.md`
- `Obsidian Vault/Docs/Architecture/Autenticação e Sessões.md`
- `Obsidian Vault/Docs/Architecture/Sincronização Offline.md`
- `Obsidian Vault/Docs/Decisions/002 - Progresso por Eventos.md`
- `Obsidian Vault/Plans/Archive/02 - Catálogo Bíblico.md`
- `api/cmd/api/main.go`
- `api/internal/catalog/`
- `api/internal/ports/dbexec/`
- `api/internal/adapters/postgres/`
- `api/internal/transport/httpapi/`
- `infra/docker-compose.yml`