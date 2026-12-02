# API authentication and privacy pending work

Updated on 2026-12-02. Inspected branch: `feat/auth` (test consolidation on top of `62f76ae`). Previously uncommitted local tests (`4e8fcfc`..`251672d`) and the test-consolidation cleanup are now consolidated on `feat/auth`. This remains the technical snapshot and completion roadmap; Vault plans and the October audit preserve historical context. It does not represent implemented auth completion, legal approval, or production readiness.

## 1. What is implemented

| Area | Evidence | Current limit |
| --- | --- | --- |
| HTTP request | `internal/transport/httpapi/identityaccess/routes.go`: `POST /auth/magic-link` | It is the only registered authentication route. |
| Transactional issuance | `RequestMagicLink`: user, token hash, and event in the same unit of work | Creates the user before confirmation; does not receive a terms version. |
| Data protection | Email AES-GCM, versioned HMAC lookup, tokens/sessions persisted as hash, encrypted payload | Re-encryption and safe removal of old keys pending. |
| Delivery | Handler, HTML/text templates, Resend sender, and `cmd/worker` | No validated real delivery; confirmation client and HTTP consumption absent. |
| Outbox | Concurrent claims, leases, limited retries, conditional confirmation, and terminal payload removal | Cleanup by expiration/consumption and metadata retention pending. |
| Consumption | `ConsumeMagicLink` and PostgreSQL atomic/concurrent consumption tests | Not exposed over HTTP. |
| Sessions | `RotateSession`, `RevokeSessionFamily`, repository, and tests | Not equivalent to an authenticating middleware, global logout, or device management ready for use. |
| Deletion | `DeleteUser`, session revalidation under lock, and database cascades | No endpoint and no coverage of the full external deletion cycle. |
| Consolidated local tests | Inventory in [integration-tests.md](integration-tests.md) | Consolidated on `feat/auth` and re-validated on 2026-12-02 with `go vet`, `-race -count=1`, and PostgreSQL 16.15 (0 skips); `miniredis` and local `httptest` remain simulated boundaries. |

## 2. Execution order

1. ~~Review and consolidate local tests; update validation evidence.~~ (Completed on 2026-12-02; see [integration-tests.md](integration-tests.md).)
2. Fix the access contract, account activation, HTTP, and session credentials.
3. Connect consumption, authentication, rotation, and logout; verify the full journey.
4. Close HTTP entry, concurrency, logs, proxy, and limits.
5. Implement retention, cleanup, re-encryption, and data-subject rights.
6. Implement consents only for purposes actually enabled that depend on them.
7. Reconcile documentation and gather operational evidence before launch.

Steps 2-4 close the main functional auth gap. The others do not disappear because login works. Consents for a future module must be ready before activating the corresponding processing.

## 3. Access contract and account activation

- [ ] Define and document the representation of the provisional request/identity and the transition to a confirmed account. Today `RequestMagicLink` persists `User` before proving email control.
- [ ] Reference a recoverable version of the terms in the informed request; define how confirmation binds that version to the account. Separate contractual acceptance, awareness of the notice, and optional consents.
- [ ] Define expiration/cleanup of unconfirmed requests and handling of users already persisted without confirmation.
- [ ] Spell out the policy for multiple links: coexistence or invalidation, effects on the outbox, and behavior under concurrency. Do not assume previous links are invalidated merely because a TTL exists.
- [ ] Keep public reading and the request response uniform for existing and nonexistent accounts.

Completion criterion: tests demonstrate that requesting a link does not activate an account, confirming once activates the correct identity, terms are recoverable, and abandoned requests are removed per the defined rule. Existing decisions: [access contract](../.lgpd/access-contract.md).

## 4. HTTP consumption and session cycle

New route names must be defined in the contract; the list below describes necessary operations, without declaring existing endpoints.

- [ ] Adapt `ConsumeMagicLink` to HTTP and inject it into bootstrap. Define request, status, neutral errors, and credential issuance only after commit.
- [ ] Reject nonexistent, expired, consumed, and deleted-linkage tokens without exposing the secret or account existence. Two concurrent consumptions must issue a single session.
- [ ] Implement server-side session authentication: resolve the secret, validate expiration/revocation/substitution, and provide a trusted identity to private handlers.
- [ ] Define whether a substituted credential is rejected on common routes and when its presentation constitutes reuse. Preserve the family revocation already implemented in rotation.
- [ ] Connect HTTP rotation to `RotateSession`; document absolute expiration and concurrency. The successor session currently keeps the previous `ExpiresAt`; sliding renewal would require an explicit decision.
- [ ] Implement lookup of the current session, minimal listing of sessions, and individual revocation per device, with authorization by owner.
- [ ] Connect family logout to `RevokeSessionFamily`; implement separately logout of all families. Revoking a family does not equal revoking all account sessions.
- [ ] Complete web cookies: name, Path/Domain, HttpOnly, Secure, SameSite, validity, and removal. Define CSRF protection and allowed origins per the real deployment.
- [ ] Define the Android credential contract in its plan; avoid exposing the web secret in JSON unnecessarily.
- [ ] Keep the public catalog and block private routes without a valid session; database failures must not grant access.

Completion criterion: HTTP and PostgreSQL tests cover issuance, access, expiration, rotation, reuse, logout, and isolation of users/devices. Cookies are issued/cleared correctly; the secret does not appear in logs or error responses.

## 5. Client confirmation and real delivery

- [ ] Implement the web confirmation page and integration with HTTP consumption. The email points to `MAGIC_LINK_ACCESS_URL`; the worker does not create the page.
- [ ] Require an explicit action to consume the link, avoiding automatic consumption by scanners; remove the token from URL/history and prevent capture by analytics, referrer, proxy, and APM.
- [ ] Validate redirects and prevent arbitrary destinations; apply a compatible referrer policy.
- [ ] Test the HTTP → PostgreSQL → worker → synthetic email server → consumption → session journey. The current suite covers parts, not this complete journey.
- [ ] Validate real sending in a controlled environment with configured sender and credentials; record only operational result without token/personal address.
- [ ] Cover concurrent deletion/consumption at send time. The link must remain unusable after deletion even if the provider already received the message.
- [ ] Document template, sender, and URL rollout with pending events: preserve the send payload under the same idempotency key or drain before the change.

Completion criterion: evidence of the complete journey, recovery after interruption, and no second consumption. Delivery remains at least once; provider idempotency does not replace outbox confirmation.

## 6. Input, abuse, concurrency, and logs

- [ ] Limit body before decoding; reject additional JSON documents and invalid fields; accept JSON media type with charset using an appropriate parser.
- [ ] Define status/contract of errors and test dependency failures. The current handler requires a literal Content-Type and logs the raw use-case error.
- [ ] Replace the Redis key derived from SHA-256 of the email with HMAC under a separate secret, namespace, and rotation policy that does not inadvertently reset the quota.
- [ ] Define trusted proxies and the origin of the IP without accepting a forged header. Cover direct access and traffic through the proxy.
- [ ] Test closed failure of the auth limit, quota concurrency, and expiration; record miniredis limitations versus real Redis.
- [ ] Test two simultaneous requests for the same email in PostgreSQL: one user, consistent tokens/events, and no aborted-transaction error reaching the client.
- [ ] Sanitize database, cache, and provider errors at all boundaries. Add tests with synthetic secrets capturing logs and responses.

Completion criterion: oversized/concatenated body, charset, unavailable cache, forged headers, and concurrency have predictable responses; no test captures email, token, cookie, or authentication URL in public logs.

## 7. Retention, purge, and key rotation

- [ ] Fix per entity/state: deadline, trigger, exceptions, and owner; do not confuse logical expiration with physical deletion.
- [ ] Implement a batched, idempotent, resumable job for unconfirmed requests, tokens, sessions, and outbox events/metadata.
- [ ] Clean payloads of consumed, expired, and canceled links even without successful worker processing; coordinate cleanup with leases and in-flight attempts.
- [ ] Cover cache and other derivatives; document replicas, backups, and restoration that reapply deletions.
- [ ] Implement email and outbox re-encryption with the current version, resumption, and verification. Updating the lookup does not re-encrypt old ciphertext.
- [ ] Remove a previous key only after verifying dependencies of records, pending deliveries, and backups.

Completion criterion: controlled clock demonstrates retention boundaries, repetition causes no undue effects, and partial failure allows resumption. Rotation keeps reading/delivery of old data working. Deadlines still need definition in the [retention plan](../.lgpd/retention.md).

## 8. Data-subject rights

- [ ] Implement authenticated lookup of account/sessions and comprehensible export, including terms and consents when they exist. Never export hashes, secrets, or keys.
- [ ] Implement email correction with confirmation of the new address, atomic update of ciphertext/lookup, and a policy for revoking links/sessions.
- [ ] Expose `DeleteUser` over HTTP with protection against undue requests and cookie removal; complete derivative cleanup and coordination with in-flight deliveries.
- [ ] Define handling of rights not automated: channel, requester verification, protocol, owners, and minimal record of the response.
- [ ] Define which evidence may remain after deletion, for how long, and under which justification; do not preserve the ledger indefinitely for convenience.

Completion criterion: A does not query/alter/delete B's data; a revoked session does not authorize deletion; worker retry does not recreate data; export contains no authentication material. The existing deletion use case is part of this delivery.

## 9. Consent by purpose

There are no policy/consent version migrations nor a ledger module/routes implemented. The project distinguishes an optional account by access agreement, privacy notice, and specific consents. This roadmap records that existing decision; it does not reassess or approve the legal bases.

### Decisions before the schema

- [ ] Identify which purposes will actually be enabled and which depend on consent; record separately account, progress, reminders, and analytics.
- [ ] Define specific text, version, need for new consent, effects of refusal/revocation, and retention of proof for each purpose.
- [ ] Keep dependent modules disabled until the corresponding controls are complete; do not create a generic mandatory checkbox to release the account.

### Model and use cases

- [ ] Keep immutable, recoverable versions of the presented text: identifier, purpose, version, content/hash, and publication/effectiveness. Hash alone does not recover the text.
- [ ] Implement an append-only ledger during retention: subject, purpose, version, grant/revoke action, event instant, and deterministic tie-breaking.
- [ ] Define ordering with revocation prevailing at the same instant, idempotency, and concurrency handling. Do not derive state solely from `granted_at`.
- [ ] Implement lookup of purposes/texts and current state, authenticated grant and revocation; the server determines the subject. Route names still to be defined.
- [ ] Reject nonexistent/incompatible version and unknown or disabled purpose. Do not automatically migrate a grant to materially different text.
- [ ] Minimize origin/evidence; IP and user-agent are not required fields by default.

### Operational effect and tests

- [ ] Verify authorization by purpose at the processing point; persisting the ledger without connecting it to the module does not complete delivery.
- [ ] Propagate revocation to applicable jobs, queues, caches, and providers; define the limit for work already started and data disposal per the recorded decision.
- [ ] Allow optional refusal/revocation without blocking public reading or independent functions.
- [ ] Include evidence in lookup/export and reconcile account deletion with justified retention of proof.
- [ ] Test grant/revoke/re-grant, idempotent repetition, concurrency, tie-breaking, invalid version, isolation, unavailability, and effective blocking of processing.

Completion criterion: a consented purpose processes data only with valid state; revoking produces a verifiable effect in the involved components. If none is enabled in this branch, document that limit explicitly and do not mark the module as implemented. Context: [consent review](../.lgpd/consent/review.md).

## 10. Validation and closure

- [x] Review local tests, isolated schema helper, and documentation before consolidating into a commit.
- [x] Run the suite without relying on cached results; PostgreSQL configured not to skip integrations, race detector, and static analysis. Record commands, database version, result, and skips.
- [ ] Separate evidence of real Redis, miniredis, local HTTP of the SDK, and real delivery; none automatically substitutes for another.
- [ ] Validate the public catalog after connecting the session middleware.
- [ ] Update README, active plans, implementation checklist, and limitations as each delivery lands; record completed items with evidence.
- [ ] Before launch, complete factual information for controller/channels, terms/notice, providers/regions, retention, and operations of secrets/backups/incidents per the existing plans. Drafts do not equal publication.

Auth functionality complete: request, deliver, confirm, authenticate, rotate, and end access via the API, with authorization and complete tests. Privacy/consents complete in scope: activation/terms, retention, rights, and controls for each purpose actually enabled, with effects and evidence. Do not treat auth closure as automatic completion of Plan 04.

## References and limits of this update

- [Auth limitations](auth-known-limitations.md)
- [Outbox worker](outbox-worker.md)
- [Test inventory](integration-tests.md)
- [Historical branch checklist](../.lgpd/feat-auth-implementation.md)

Test consolidation and validation update on 2026-12-02; see [integration-tests.md](integration-tests.md) for exact commands, Go/PostgreSQL versions, results, and simulated boundaries. No route, migration, policy, or approval was created by this update.