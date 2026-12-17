# QRTrail architecture

This records the key trade-offs behind the Phase 1 vertical slice. The
product specification is in `mission.md`.

## Shape

A single Go binary (`cmd/qrtrail`) provides three things:

- `qrtrail serve`: the HTTP server. It exposes the public redirect route
  (`/r/{id}`), the management API (`/api/v1`) and the embedded dashboard.
- The CLI (`qrtrail login|campaign|batch|generate|code|analytics|...`). It
  calls the same REST API as the dashboard and never reads the database.
- Background workers inside the server process: the event recorder and the
  job runner.

Modular monolith, as the mission recommends. Packages:

| Package | Responsibility |
| --- | --- |
| `internal/store` | SQLite access, migrations, every query |
| `internal/api` | HTTP handlers, auth, redirect route |
| `internal/events` | Request classification and the bounded event recorder |
| `internal/jobs` | Persisted, chunked background jobs (code generation) |
| `internal/urlpolicy` | Destination validation, used on write and on redirect |
| `internal/auth` | Argon2id password hashing |
| `internal/ids` | Public IDs, secrets, token verifiers |
| `internal/cli` | Command-line client |
| `internal/web` | Embedded dashboard (plain HTML, CSS and JS, no build step) |

## Key decisions

**Go + SQLite, pure-Go driver.** `modernc.org/sqlite` avoids cgo, so
cross-compiling the binary stays simple. SQLite in WAL mode is the single-
instance storage the mission specifies. Migrations are embedded SQL files
tracked in `schema_migrations`.

**Immutable public IDs.** Each code gets 12 characters of RFC 4648 base32
from `crypto/rand` (60 bits), stored with a unique index. The printed URL is
`<base>/r/<public_id>`. It encodes nothing about campaign, location or
database rows. Labels such as `ZRH-0001` are human-readable and unique; they
are never reused, because a label prefix belongs to exactly one batch and the
sequence only moves forward.

**Destinations are revisions, not mutable columns.** `destination_revisions`
is append-only. A scope's effective destination is its newest revision. A
code or batch can hold a `NULL` revision to mean "inherit". Precedence is
code, then batch, then campaign, resolved in one SQL statement on the redirect
path. Every redirect event records the revision that was used, so history
stays honest after a change.

**Redirect path.** Responds `302` with `Cache-Control: no-store`, sets no
cookies, ignores the query string, and re-validates the stored destination
with the same policy used on write. Unknown IDs return 404 and are not stored,
because they cannot be attributed. Inactive codes or campaigns return 410.
Destinations that point at the redirect route itself are refused to prevent
loops.

**Non-blocking event pipeline.** The redirect handler enqueues an event into a
bounded channel (capacity 50,000) and returns. A single writer drains it in
batches of up to 500 every 250 ms. When the buffer is full the event is
dropped and counted, so an analytics or database problem can never slow or
fail a valid redirect. Drops and write errors are exposed at
`/api/v1/system/status` and logged. Batches that fail to commit are discarded
rather than retried indefinitely; the trade-off is explicit and counted.

**Privacy by construction.** Events store no IP address, cookie, device
fingerprint or precise location. They store a broad device category, OS and
browser family, and the referrer *host* only. The analytics responses state
this in `tracking` and `unavailable`.

**Honest classification.** Requests are labelled `likely_human`,
`suspected_automation` or `head_request` from user-agent heuristics. The
headline metric is "link opens", and the API and dashboard say so.

**Asynchronous generation with resumable progress.** `POST
/batches/{id}/generate` returns `202` and a job. Codes are inserted in
transactions of up to 500, and each chunk also advances the batch sequence and
the job's `done` counter in that same transaction. A crash therefore never
leaves a half-applied chunk. On restart, interrupted jobs are marked `failed`
with the progress kept, and the remaining count can be re-requested.

**Authentication.**
- First run: when no account exists, the server prints a one-time setup token
  (valid one hour, stored as a hash) and `POST /api/v1/setup` requires it.
- Dashboard: an `HttpOnly`, `SameSite=Lax` session cookie (`Secure` when the
  redirect base is https). Every state-changing request also needs an
  `X-CSRF-Token` header matching the session's CSRF token.
- API and CLI: bearer tokens with `read` and/or `write` scopes. Only SHA-256
  verifiers are stored. Tokens can be revoked and track last use.
- Passwords: Argon2id, minimum 12 characters.

**Admin and public surfaces are separate.** Only `/r/{id}`, `/healthz`,
`/readyz` and the static dashboard assets are unauthenticated. Analytics,
exports and management are behind authentication.

## Deferred on purpose

See `docs/STATUS.md`. Notably: QR image rendering and PDF sheets (Phase 2),
placement mapping (Phase 2), rate limiting beyond login, retention and purge
jobs, GeoIP, backup tooling and trusted-proxy configuration (Phase 3).
