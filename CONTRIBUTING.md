# Contributing to QRTrail

Thank you for helping. QRTrail is a measurement tool for physical marketing,
so correctness, privacy and QR scannability matter more than feature count.
Please read [`mission.md`](mission.md) and [`ARCHITECTURE.md`](ARCHITECTURE.md)
first.

## Development setup

Requirements: Go 1.26 or newer, `curl` and `bash` for the smoke test.

```bash
go test ./...
bash scripts/smoke-phase1.sh
```

Run the race detector where cgo is available (CI runs it):

```bash
go test -race ./...
```

## Ground rules

- **Scope.** Work on the current phase in `docs/STATUS.md` unless an issue
  says otherwise. Open an issue before starting a large change.
- **No covert tracking.** Changes must not add fingerprinting, cookies on the
  redirect path, raw IP storage, or permission bypasses. See the privacy
  principles in `mission.md`.
- **Redirect path stays fast.** Nothing on `/r/{id}` may call an external
  service or wait on a write other than the bounded event buffer.
- **Destinations are validated** on write and at redirect time. Do not relax
  `internal/urlpolicy` without a test showing the new case is safe.
- **Migrations are append-only.** Add a new numbered file in
  `internal/store/migrations`; never edit an applied one.
- **Tests come with behaviour.** Bug fixes need a test that failed before.

## Pull requests

1. Branch from `main`.
2. Keep the change focused; describe what and why in the PR.
3. Run `gofmt -l .` (must print nothing), `go vet ./...` and `go test ./...`.
4. Update `docs/STATUS.md` and the README if behaviour or configuration changes.
5. Add a line to `CHANGELOG.md` under "Unreleased".

## Commit messages

Use the imperative mood and a short summary line, for example
`Add placement history table`. Explain the reason in the body when it is not
obvious.

## Conduct

Be respectful and constructive. Harassment or discrimination is not tolerated.
Maintainers may remove comments or contributions that break this.
