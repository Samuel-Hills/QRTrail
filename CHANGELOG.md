# Changelog

All notable changes are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses semantic versioning once it reaches 1.0.

## [Unreleased]

### Added
- Phase 1 vertical slice: campaigns, batches, immutable public IDs, asynchronous
  code generation with resumable progress, the `/r/{id}` redirect route,
  append-only destination history with code > batch > campaign precedence,
  a bounded, non-blocking event pipeline, and campaign analytics.
- First-run setup with a one-time token; Argon2id passwords; dashboard sessions
  with CSRF protection; scoped, revocable API tokens stored as verifiers.
- Login rate limiting for failed attempts per client address and per username.
- `qrtrail` CLI that drives the REST API (`login`, `campaign`, `batch`,
  `generate`, `code`, `analytics`, `job`, `status`).
- Dashboard: overview, campaign detail with analytics and code generation,
  code detail with destination history, and settings for API tokens.
- Smoke test (`scripts/smoke-phase1.sh`) and continuous integration.
