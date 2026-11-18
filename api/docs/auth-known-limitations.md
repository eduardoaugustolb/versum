# Known limitations of the magic link flow

> Detailed pending-work snapshot updated on 2026-11-07: [completion roadmap](auth-pending-work.md). The details below preserve the 10/22 review.

Updated on 2026-10-22. Request, persistence, transactional publication, delivery handler, and the PostgreSQL worker exist; HTTP integration of consumption is not yet complete. No real delivery has been validated in Gmail, nor has production readiness been proven. The implementation roadmap is in [feat-auth-implementation.md](../.lgpd/feat-auth-implementation.md).

## Delivery and consumption still incomplete

The request payload contains `login_token_id` and the raw token, encrypted by the outbox adapter; `user_id` stays in the linkage column. `login_tokens` keeps persisting only the hash. The handler looks up by secret, checks ID and owner, ignores consumed/expired tokens and deleted records, builds HTML/text, and propagates sender failures. The [worker](outbox-worker.md) acquires and confirms by lease on PostgreSQL, with limited retry and signal-based cancellation. Completion and terminal failure erase the payload; consumption/expiration without worker processing and metadata retention still need their own cleanup.

The handler constructor requires a `clock.Clock` and the HTTPS URL of the web confirmation page, without query, fragment, or credentials. The handler adds `?token=...` with encoding; the destination must avoid logging/capturing that URL, remove the secret from history, and require an explicit action to consume the link, avoiding consumption by email scanners. That page is not yet implemented by the API.

The sending key is `magic-link/<event_id>`. HTML/text use absolute expiration and remain identical across retries with the same dependencies/configuration. Per the [Resend documentation](https://resend.com/docs/dashboard/emails/idempotency-keys), deduplication lasts 24 hours and requires the same payload. Do not change template, URL, sender, or recipient of a pending delivery under the same key; a rollout needs to drain or preserve the delivery material version. The key does not replace outbox confirmation nor guarantee exactly-once delivery.

The checks performed before sending are not an atomic barrier against concurrent deletion/consumption. A provider may already have received the email when the account is deleted; consumption must keep rejecting the link. These interleavings still need demonstration in integration tests, and provider errors need sanitization before being logged.

The `ConsumeMagicLink` and `RotateSession` use cases exist, with transactional session issuance, rotation, and family revocation on reuse detection. There is still no HTTP integration of these use cases nor a complete session cookie cycle. IP and user-agent are risk metadata, not proof of the token bearer's identity.

## Concurrency and HTTP edge coverage

The suite does not run two simultaneous requests for the same email against PostgreSQL. The flow uses conditional find and create of the user inside a transaction, so that scenario must be covered to guarantee both requests create tokens for the same user and that no conflict or transaction error escapes to the client.

Tests are also missing for concatenated JSON bodies, `Content-Type: application/json; charset=utf-8`, excessively large bodies, and use-case dependency failures. These cases must confirm the adequate HTTP response and that email and token are not included in responses or logs.

## Email encryption key rotation

When it finds a user by an old lookup key, the application updates the HMAC and the lookup version. It does not re-encrypt the email with the current AES-GCM key. Thus the old encryption key remains necessary while those records exist.

Before removing a key from `ENCRYPTION_SECRET_PREVIOUS_KEYS`, a migration must run that reads each email with its current version, re-encrypts with the current key, and updates `email_ciphertext` and `email_encryption_key_version` transactionally. The migration must be idempotent, observable, and covered by tests with keys in distinct versions.

## Endpoint abuse protection

`POST /auth/magic-link` already limits requests per IP and email via Redis: 10 per minute per key, failing closed when the auth cache is unavailable. The global limit is 50 per minute per IP and may degrade open. The email identifier uses SHA-256 without a secret; replace it with HMAC under a separate key to reduce dictionary attacks. IP and derived identifiers remain linkable personal data.

Body limiting before JSON decoding, rejection of concatenated documents, and handling of JSON media type with charset are still missing. Confirm the client address behind a trusted proxy without accepting forged headers. The response must remain uniform for existing and nonexistent users, avoiding account enumeration. A one-minute operational TTL does not demonstrate disposal of Redis backups/dumps.

## Retention, rights, and operations

The issuance policy exposes only `TTL`. Retention, invalidation of previous links, and delivery attempts are not active settings; they depend on their own use cases and workers. Logical expiration does not remove records. `DeleteUser` revalidates the session after locking the user in the same transaction as the deletion; FKs remove linked tokens, sessions, and events. HTTP integration of deletion, state-based cleanup, cache disposal, barrier against concurrent delivery, export/correction, and the channel for other rights remain pending. Error logs need demonstrated sanitization. Re-encryption must also cover the outbox and backup dependencies before removing an old key.

Common-access basis defined: art. 7, V for the optional free account agreement; see [access-contract.md](../.lgpd/access-contract.md). Adjust the current creation to confirm email control before activating the account. Controller/contact, retention, providers/regions, and production controls still require definition. Awareness of the notice does not substitute consent; do not add a mandatory `conta_acesso` gate by default. Foundations and pending items are in [.lgpd/STATUS.md](../.lgpd/STATUS.md).