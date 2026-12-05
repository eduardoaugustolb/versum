# Adapter test inventory and execution

Analysis of 2026-10-23. Coverage is described by behavior; unit tests with doubles
are not classified as integration with real services.

## What already existed

| Area | Files | Existing behaviors |
| --- | --- | --- |
| Users / PostgreSQL | `integration/identityaccess/user_repository_test.go` | Creation, lookup by ID/email, absence, and lookup version migration, using a fake email protector. |
| Tokens / PostgreSQL | `integration/identityaccess/login_token_repository_test.go` | Creation, lookup, consumption, and absence. |
| Sessions / PostgreSQL | `integration/identityaccess/session_repository_test.go` | Persistence, listing, revocation, concurrent rotation with family revocation, usage monotonicity, and protection against reactivation. |
| Magic link consumption | `integration/identityaccess/consume_magic_link_test.go` | Atomic session and consumption, rollback on conflict, single concurrent consumption, missing/expired/reused token. |
| User deletion | `integration/identityaccess/delete_user_test.go` | Session revoked while deletion waits for the lock. |
| Catalog / PostgreSQL | `integration/catalog/` | Reading and ordering of parts, missing chapter, book write, content/version commit, and rollback on conflict or version failure. |
| Outbox / PostgreSQL | `integration/outboxevent/repository_test.go` | Publication with a fake protector, concurrent claims, lease recovery, scheduled retry, terminal payload discard, and cascade by user. |
| Redis | `internal/cache/redis/*_test.go` | Redis client with a miniredis server: CRUD, expiration, pipeline, errors, cancellation, and concurrent batches. Does not use production Redis. |
| HTTP | `internal/transport/httpapi/*_test.go` | Routes, input validation, IP/email rate limit, and cache unavailability. Uses double repositories and miniredis. |
| Other adapters | `internal/identityaccess/adapters/cryptography/`, `internal/outboxevent/adapters/polling/`, `internal/transport/httpapi/routing/chiadapter/` | Email cryptography, HMAC, random tokens, routing, worker continuation/cancellation. |
| Repositories with doubles | `internal/{identityaccess,catalog,outboxevent}/adapters/postgres/*_test.go` | Mapping, errors, and simulated transactions. Complement the real SQL tests. |

## Gaps found and implemented

| Gap | Implementation |
| --- | --- |
| Magic link issuance without a full transaction test | `integration/identityaccess/request_magic_link_test.go`: user, token hash, and event with real AES-GCM; reissuance reuses the user; outbox failure rolls back all writes. |
| Outbox tested only with fake cryptography | `integration/outboxevent/cryptography_test.go`: persisted ciphertext, unavailable historical key, payload and lease preservation, key restoration, and recovery with attempt increment. |
| Incorrect/expired lease not verified on all mutations | Same file: Complete, Retry, and Fail reject the wrong owner and the exact expiration instant; the event remains recoverable. |
| Payload protector without its own tests | `internal/outboxevent/adapters/cryptography/aesgcm_payload_protector_test.go`: round trip, different nonces, version, tampering, truncation, and unknown key. |
| Email limiter without a direct Redis test | `integration/cache/email_request_limiter_test.go`: exactly 10 permissions among 32 concurrent, isolation by email, expiration, key without plaintext address, cancellation, and cache failure. Uses miniredis. |
| Resend without an output contract test | `internal/email/resend/sender_test.go`: real SDK against a local HTTP server; method, path, authentication, recipient, sender, HTML/text, idempotency key, 401/429/500 errors, and cancellation. Sends no external emails. |
| PostgreSQL executor without a direct test | `integration/database/executor_test.go`: CopyFrom, Query, QueryRow, Exec, commit, rollback, isolation of uncommitted writes, savepoint, and rollback after CopyFrom error. |
| ReplaceBook without validation of the persisted result | `integration/catalog/repository_test.go`: empty catalog, book ordering, replacement/removal of old verses, preservation of another book, and acceptance of an empty replacement. |

## Existing tests that needed changes

- The identityaccess, catalog, and outbox setups shared tables, fixed IDs, and DELETE/TRUNCATE operations. Each test now receives an exclusive schema, with the real migrations applied automatically, using `integration/testdb.New`.
- The helper closes the pool and removes its schema even if the test fails, with a cleanup context independent of the test's canceled context.
- The catalog read test ignored cleanup errors; redundant cleanups were removed, since the schema starts empty.
- The publication suite modified a shared constraint. The constraint now belongs only to that test's schema.
- The connection that failed Ping in the old identityaccess helper could stay open; creation/cleanup was centralized in the helper.

## How to run

Without `DATABASE_URL`, the PostgreSQL tests are explicitly skipped. The other tests, including local HTTP and miniredis, still run.

```sh
go test ./...
```

To also exercise the PostgreSQL adapters, use a test database and a user with permission to create schemas. The helper does not depend on previously applied migrations and does not modify public schema tables.

```sh
DATABASE_URL='postgres://postgres:test@127.0.0.1:55440/postgres?sslmode=disable' go test -race -count=1 ./...
```

Go is the native language of this service; no JavaScript package installation or execution is involved in the suite.

## Coverage limits

- Miniredis verifies integration with the client and protocol on a simulated server; version-specific, cluster, and failover differences of Redis require their own infrastructure tests.
- The local HTTP server verifies integration with the Resend SDK; availability, real credentials, and delivery to the recipient depend on the provider.
- The end-to-end authentication test exercises HTTP, PostgreSQL, the outbox event processor, and a local HTTP server standing in for Resend. The worker startup test separately checks retention through the real worker entry point.
- Application of up migrations is exercised in every schema. Down migrations and compatibility between production versions are not verified here.

## Validation performed

### 2026-12-05 (authentication setup and scheduled retention)

- `go test -count=1 ./...` passed with PostgreSQL 16 for commit `fafcfc0`. The authentication journey publishes terms through the seed's application operation and checks repeat publication plus changed content under the same ID.
- `TestWorkerRunsRetentionOnStartup` checks cleanup through the real worker with PostgreSQL. `TestRetentionLoopRunsImmediatelyRepeatsAndStops` uses simulated time to verify the immediate run, the next interval, and cancellation.

### 2026-12-02 (final access-contract, session, security, retention, re-encryption, and E2E validation)

- Go toolchain: `go1.27.4` (`go version go1.27.4-X:nodwarf5 linux/amd64`); `GOTOOLCHAIN=local` used for local execution.
- Static analysis and builds (`cd api && GOTOOLCHAIN=local go vet ./... && GOTOOLCHAIN=local go build ./cmd/...`): passed with exit code 0.
- Full uncached suite with disposable PostgreSQL 16 (`PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2)`):
  - `cd api && DATABASE_URL='postgres://postgres:test@127.0.0.1:55440/postgres?sslmode=disable' GOTOOLCHAIN=local go test -race -count=1 ./...`: all 28 tested packages passed (0 failures, no races detected).
  - `cd api && DATABASE_URL='postgres://postgres:test@127.0.0.1:55440/postgres?sslmode=disable' GOTOOLCHAIN=local go test -race -count=1 -v ./integration/...`: all 32 top-level integration tests across 5 packages (`integration/cache`, `integration/catalog`, `integration/database`, `integration/identityaccess`, `integration/outboxevent`) passed with 0 skips, including full HTTP -> PostgreSQL -> Outbox `EventProcessor` -> local `httptest` Resend -> consumption -> session rotation/reuse -> logout/logout-all -> email change -> deletion E2E, retention purges, and key re-encryption through old-key removal.
- Evidence boundaries remain separated: `integration/{catalog,database,identityaccess,outboxevent}` ran against real PostgreSQL 16.15; `integration/cache`, `internal/cache/redis`, and `internal/transport/httpapi` ran against `miniredis` (not production Redis); `internal/email/resend` and E2E outbox delivery ran against a local `httptest` server (not live Resend delivery).
- `git diff --check`: passed.

### 2026-10-23 (historical)

- Full suite with a disposable PostgreSQL 17, `go test -race -count=1 ./...`: passed, including all PostgreSQL integrations, with no skips due to missing database and no races detected.
- An earlier run of the suite also passed with PostgreSQL 16; the final validation above includes the latest CopyFrom failure scenarios and the synchronized HTTP counter.
- `git diff --check`: passed.
- 10 test functions were added, with sub-scenarios for HTTP status, leases, commit/rollback, and invalid cryptographic inputs.