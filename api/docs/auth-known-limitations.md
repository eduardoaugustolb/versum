# Authentication and privacy implementation status and external limits

Updated on 2026-12-02 on branch `feat/auth`.

## Implemented in the Go API

- **Access contract and provisional activation (migration `000004_access-contract`):**
  - `POST /auth/magic-link` requires an email and an active `terms_version_id` from `terms_versions` (recoverable full text + SHA-256) and returns uniform responses across new, provisional, and confirmed accounts.
  - New accounts are persisted as provisional (`users.confirmed_at IS NULL`) and activated atomically in `ConsumeMagicLink`, which also records contractual acceptance in `user_terms_acceptances` (separate from privacy-notice awareness and optional consents).
  - Issuing a new magic link locks the user row and invalidates previous pending `login_tokens` (`invalidated_at`); the outbox worker skips invalidated tokens.
  - Public catalog routes (`/books`, `/books/{bookId}/chapters/{number}`) remain accessible without login or terms acceptance.
- **HTTP consumption, sessions, cookies, and CSRF:**
  - `POST /auth/magic-link/consume` consumes the single-use token, sets the `versum_session` cookie (`HttpOnly`, `SameSite=Lax`, `Path=/`, configurable `Domain` and `Secure`) only after commit, and returns only `session_id` and `expires_at` in JSON.
  - Authenticated session middleware (`AuthenticateSession`) validates credentials against PostgreSQL, revokes the entire session family on reuse of a substituted credential (`401`), rejects unconfirmed users, updates `last_used_at` monotonically, and fails closed (`503`) on database outage.
  - `POST /auth/sessions/rotate`, `GET /auth/sessions/current`, `GET /auth/sessions`, `DELETE /auth/sessions/{sessionId}`, `POST /auth/logout` (family), and `POST /auth/logout-all` (all families) are wired with CSRF validation (`Sec-Fetch-Site: cross-site` rejection + `ALLOWED_ORIGINS` allowlist on mutations) and `Referrer-Policy: no-referrer` / `Cache-Control: no-store`.
- **HTTP input hardening, rate limits, proxy, and logs:**
  - Strict JSON decoding (`16 KiB` `http.MaxBytesReader`, `mime.ParseMediaType` supporting UTF-8 charset, `DisallowUnknownFields`, concatenated JSON rejection).
  - Email rate limiting uses versioned HMAC-SHA256 (`RATE_LIMIT_HMAC_KEY*`) with quota preservation across key rotations; `ClientIPResolver` honors `X-Forwarded-For` only from configured `TRUSTED_PROXIES`.
  - HTTP handlers and `ResendSender` sanitize errors before returning or logging; synthetic-secret tests verify no email, token, cookie, or auth URL is emitted in logs or error bodies.
- **Retention, purge, key re-encryption, and data-subject rights (migration `000005_email-change-tokens`):**
  - Batched, idempotent, resumable retention/scrub commands: `PurgeAbandonedUnconfirmedUsers`, `PurgeIdentityRetention`, and `PurgeAndScrubOutbox`.
  - Batched, idempotent key rotation re-encryption commands: `ReencryptUserEmails` and `ReencryptOutboxPayloads`, verified in PostgreSQL tests through old-key removal.
  - Data-subject endpoints: `GET /me`, `GET /me/export` (account, minimal session metadata, and recoverable accepted terms text; zero hashes/secrets/keys), `POST /me/email-change` + `POST /auth/email-change/confirm` (atomic email update, pending-link invalidation, and full session revocation), and `DELETE /me`.

## Remaining limits outside the Go API

- **Web confirmation frontend:** The API exposes `POST /auth/magic-link/consume` and `POST /auth/email-change/confirm`, but the web confirmation page at `MAGIC_LINK_ACCESS_URL` / `EMAIL_CHANGE_CONFIRM_URL` (which requires explicit user action to defeat email scanners and strips the token from URL/history) is outside this repository.
- **Live Resend / Gmail delivery:** Sending is verified against a local `httptest` server using the official Resend Go SDK. Real domain verification, sender credentials, and delivery to real mailboxes remain deployment/operational validation steps.
- **Android credential contract:** Web cookie flow is implemented; the native mobile bearer/storage contract belongs to the separate `mobile/` plan.
- **Production operations & scheduled execution:** The API provides the retention purge and key re-encryption use cases, while periodic cron/worker scheduling, production Redis persistence/ACL hardening, and backup-restore deletion-reapplication procedures remain operational deployment tasks.
- **Legal, governance, and publication:** Controller identity/contact, DPO designation, terms/privacy-policy publication, initial active `terms_versions` seeding, and external legal review remain non-code launch prerequisites (no draft legal text is seeded by migrations).
- **Consent module intentionally inactive:** No consent-dependent features (synchronized reading progress, push reminders, or analytics) are enabled on this branch, so the optional LGPD consent ledger and routes are intentionally absent until such modules are built.
