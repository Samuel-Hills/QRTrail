# Implementation status

Checked against `mission.md`. "Implemented" means it runs and has automated
tests or a scripted check. Nothing here is a mockup.

## Phase 1 — working vertical slice: complete

| Requirement | State | Evidence |
| --- | --- | --- |
| Repository layout, backend, migrations | Implemented | `internal/store/migrations/001_initial.sql` |
| Secure first-run admin setup | Implemented | `TestPhase1EndToEnd`, smoke script |
| Authenticated API, sessions, CSRF | Implemented | `TestPhase1EndToEnd`, `TestTokenScopesAndRevocation` |
| Scoped, revocable API tokens (verifier stored) | Implemented | `TestTokenScopesAndRevocation` |
| Campaign CRUD (name, tags, description, default destination, status, dates) | Implemented | `TestCampaignValidation` |
| Campaign archive, explicit inactive behaviour | Implemented (archive, disable) | `TestArchivedCampaignDisablesRedirects` |
| Batches with destination override | Implemented | `TestPhase1EndToEnd` |
| Immutable IDs, unique labels, never reused | Implemented | 250-code enumeration, duplicate-prefix rejection |
| Asynchronous bounded generation with progress | Implemented | `waitJob`, `generate` CLI, `TestGenerateRejectsBadCounts` |
| `302` redirect, cache controls, no cookies, query ignored | Implemented | `TestPhase1EndToEnd` |
| Destination validation on write and at redirect time | Implemented | `internal/urlpolicy` tests |
| Destination precedence code > batch > campaign; history | Implemented | `TestPhase1EndToEnd` |
| Baseline cookie-free event storage | Implemented | Event schema; no IP/cookie columns |
| Bounded, non-blocking event pipeline with counters | Implemented | `/api/v1/system/status`, `Recorder` |
| Bot/prefetch/operator classification (heuristic) | Partial: bots, HEAD, empty UA. No operator/test traffic class yet | `internal/events` tests |
| Campaign analytics page | Implemented (totals, daily series, top codes, device/OS/browser) | `TestClassification` |
| Login rate limiting (per address and per username) | Implemented | `TestLoginFailuresAreRateLimited` |
| API description | Implemented as hand-written OpenAPI 3.0 | `docs/openapi.yaml` parses; routes match the code |
| Dashboard rendering | Checked in jsdom against the live server (all main screens, no JS errors) | Manual check, not yet automated |
| Container image and Compose file | Written, **not built** (no Docker daemon was available) | `Dockerfile`, `docker-compose.yml` |
| CLI: create campaign, generate batch, query analytics | Implemented | `scripts/smoke-phase1.sh` |
| Restart persistence | Verified by hand against the real binary | See below |
| Demo: 100 codes, two opens, counts on correct assets, destination change | Demonstrated by the smoke script | `scripts/smoke-phase1.sh` |

Restart persistence was checked manually: stopping the server and starting a
new process kept the destination change, the analytics totals and the job
record. It is not yet an automated test.

## Partially implemented

- **Event classification** is heuristic. There is no operator or test traffic
  class yet, since that depends on authenticated placement activity (Phase 2).
- **Campaign analytics filters** cover campaign, batch and date range. Design,
  tag, placement and status filters are deferred.
- **Codes listing** is keyset-paginated, with filters for campaign, batch and
  label. Public-ID lookup is not exposed through the list API.
- **Campaign UTM parameters** are not appended to destinations yet.

## Deferred (later phases)

- Phase 2: QR SVG/PNG rendering and decode tests, ZIP and PDF print sheets,
  artwork overlay, CSV/GeoJSON placement import, the placement map, mobile
  placement workflow, placement history, manifest import/export.
- Phase 3: rate limiting for the redirect route and API, retention and purge jobs, CSV
  and JSON event export with documented schema, OpenAPI document, optional
  coarse GeoIP, backup/restore tooling, Docker Compose, reverse-proxy guide,
  load-test results, stress testing of burst redirects, trusted-proxy settings.
- Phase 4: consented returning-browser estimates, visitor geolocation,
  conversions, webhooks, PostgreSQL, team permissions.

## Known limitations of this release

- The dashboard was exercised in jsdom, not a real browser. Visual layout and
  mobile behaviour have not been reviewed by eye.
- File modes are not enforced on Windows, so the CLI config file's `0600` is
  advisory there. It lives under the user's profile directory.
- Rate limiting covers login only. The redirect route and API are not
  rate-limited yet (Phase 3). Use a strong password, and deploy behind HTTPS.
- The redirect route uses the URL path `/r/`. Serving it under another path
  requires a reverse proxy rewrite (documented in Phase 3).
- Event write failures drop the batch (counted, logged) rather than retrying.
