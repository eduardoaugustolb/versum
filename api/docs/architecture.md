# API architecture boundaries

The domain keeps entities and invariants without dependencies on transport or persistence. The application coordinates use cases and declares ports. Adapters implement those ports; `cmd/api` composes the implementations. HTTP handlers receive small interfaces and translate application results into responses.

Queries return DTOs and depend on read ports, such as `CatalogReader`, implemented by DAOs. Do not reconstitute aggregates to build projections. Commands keep using domain repositories: their adapters receive DAOs and convert between entities and records, including protection of sensitive fields. SQL, scanning, result iteration, and batch operations live in the DAOs. The public JSON format remains the responsibility of the HTTP transport.

Transactional managers create the DAOs with the transaction's executor and inject them into the repositories. Splitting data access does not create independent transactions or change the locks and conditional updates of authentication.

## Catalog

`PublishBook` validates the book and the composition of verses before persisting. The domain rejects verses from another book, chapters above `ChapterCount`, and duplicate verse identifiers. `Chapter` validates its composition and copies the input and output slices.

`PublishCatalog` publishes all books and the version in a single unit of work. The seed reads files and converts entries, but does not determine the commit boundary. Transactional managers always schedule rollback, including for panic or commit failure.

## Identity and access

User deletion, logout, and rotation use a transaction and the user lock defined by `LockSessionsByUserID`. After acquiring the lock, use cases re-read the session. Deletion requires a valid session at the instant provided by `clock.Clock`; logout preserves the possibility of revoking the family with a replaced credential that is still not expired.

`RequestMagicLink` requires an `EmailRequestLimiter` port. The per-email quota is checked before the transaction, including outside HTTP. The cache adapter implements the quota; HTTP keeps the per-IP limit and translates an exhausted quota to 429 and unavailability to 503. The issuance policy configures only the TTL actually implemented. Delivery, retention, and invalidation of previous links remain pending, per `auth-known-limitations.md`.

The event name `identityaccess.magic_link_requested` belongs to the integration contract of the identity application. The outbox accepts generic types and does not know publisher module event names.

## Verification

Run `go test ./...` and `go vet ./...`. Tests in `integration` require `DATABASE_URL` pointing to a disposable database with migrations applied. They modify data and must run with `go test -count=1 -p 1 ./integration/...`, because the packages share tables. There are rollback tests for content and version and for concurrent revocation during a deletion.