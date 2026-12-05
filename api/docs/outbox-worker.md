# Outbox worker

`cmd/worker/main.go` composes PostgreSQL, cryptography, the Resend sender, the
magic link handler, and the processor. The serial loop lives in
`internal/outboxevent/adapters/polling`; SQL lives in the DAO and the conversion
from encrypted payload to event in the delivery repository.

In addition to the shared configuration in `.env.example`, configure
`RESEND_API_KEY`, `EMAIL_FROM` (verified sender), and `MAGIC_LINK_ACCESS_URL`
(HTTPS confirmation page, without query or fragment). `.env` is optional when the
environment already provides the variables. The shared loader still requires
`REDIS_URL`, although this process does not open a Redis connection. The
confirmation URL and HTTP consumption must exist in the client/API before testing
real access; the worker does not create those routes.

Run `go run ./cmd/worker`. The existing migrations must be applied. The process
does not alter the schema automatically. SIGINT/SIGTERM cancel polling and
in-flight operations; the pool is closed and unconfirmed deliveries are
recovered after the lease expires.

Acquisition uses a single statement with `FOR UPDATE SKIP LOCKED` and
`UPDATE RETURNING`, in autocommit. Do not pass a transactional executor to the
delivery DAO: no lock should stay open during sending. Each claim emits a lease
UUID and increments attempts. Confirmation, retry, and failure require the
corresponding lease still valid.

Initial configuration: 60-second lease, 20-second handler timeout, retry after
30 seconds, five attempts, one-second idle polling. Each instance processes one
event at a time; multiple instances share the leases. Retry has a fixed interval.
Confirmation and terminal failure erase the encrypted payload, preserving the
metadata. That metadata still needs a retention policy/job.

Processing errors are logged by fixed code, without the raw provider error, email,
token, or URL. An undecipherable payload keeps ciphertext/lease for operational
recovery of keys, without sending; it can be acquired again after the lease
expires. After repairing the keys, the processor's attempt limit still applies.

Delivery is at least once: keep the idempotency key and content stable. Sending
may have reached the provider when the process is interrupted. There is no
distributed transaction between the database and Resend, nor a concurrent send
lock against user deletion. The security limitations of the flow are in
`auth-known-limitations.md`.