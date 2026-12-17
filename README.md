<p align="center">
  <img src="assets/banner.svg" alt="QRTrail: make the physical world measurable" width="720">
</p>

# QRTrail

Make the physical world measurable. QRTrail is a self-hosted, CLI-first
service for generating individually identified QR codes, redirecting them
through a permanent URL and measuring link opens per physical asset.

> **Status: Phase 1 (vertical slice).** Campaigns, batches, codes, redirects,
> analytics, the API, the dashboard and the CLI work end to end. Print sheets,
> placement mapping and production hardening come in later phases. See
> [`docs/STATUS.md`](docs/STATUS.md).

## Quick start

Requirements: Go 1.26 or newer. No cgo or C compiler is needed. For a
container, see [Docker](#docker) below.

```bash
go build -o bin/qrtrail ./cmd/qrtrail

export QRTRAIL_DATA_DIR=./data
export QRTRAIL_LISTEN=127.0.0.1:8080
export QRTRAIL_REDIRECT_BASE_URL=http://localhost:8080/r/   # https in production

./bin/qrtrail serve
```

On first start the server prints a one-time setup token. Open
`http://127.0.0.1:8080/`, enter the token and create the administrator account.

Then from the command line:

```bash
qrtrail login --server http://127.0.0.1:8080 --username admin   # prompts for password
qrtrail campaign create --name "Zurich posters" --destination https://example.com/launch
qrtrail generate --campaign zurich-posters --count 1000 --label-prefix ZRH --name "A3 launch"
qrtrail code list --campaign zurich-posters --limit 5
qrtrail code update ZRH-0001 --destination https://example.com/offer
qrtrail analytics --campaign zurich-posters --format table
qrtrail analytics --campaign zurich-posters --format json > analytics.json
```

`qrtrail login` exchanges the password for an API token and stores it in the
user configuration directory. Scripts can instead set `QRTRAIL_SERVER` and
`QRTRAIL_TOKEN`. Run `qrtrail help` for every command.

Exit codes: `0` success, `1` error, `2` usage error.

## Docker

```bash
cp .env.example .env        # set QRTRAIL_REDIRECT_BASE_URL
docker compose up -d --build
```

The service binds to `127.0.0.1:8080`. Put an HTTPS reverse proxy in front of
it; [`docs/deployment.md`](docs/deployment.md) has working Caddy and nginx
examples, path-prefix setup, and backup instructions.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `QRTRAIL_LISTEN` | `127.0.0.1:8080` | Bind address |
| `QRTRAIL_DATA_DIR` | `./data` | Directory holding `qrtrail.db` |
| `QRTRAIL_REDIRECT_BASE_URL` | `http://localhost:8080/r/` | Prefix encoded into every QR code. Use https in production. |
| `QRTRAIL_ALLOW_HTTP_DESTINATIONS` | `false` | Permit `http://` destinations (development only) |
| `QRTRAIL_MAX_CODES_PER_JOB` | `10000` | Upper bound on one generation request |
| `QRTRAIL_CONFIG` | user config dir | CLI configuration file |
| `QRTRAIL_SERVER`, `QRTRAIL_TOKEN` | from config | CLI target and credential |
| `QRTRAIL_PASSWORD` | unset | Password for `qrtrail login` (non-interactive use) |

Full reference and deployment notes: [`docs/deployment.md`](docs/deployment.md).

## API

All management routes are under `/api/v1` and need a session cookie with
`X-CSRF-Token` (for writes) or `Authorization: Bearer <token>`.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/setup` | Whether first-run setup is needed |
| POST | `/setup` | Create the administrator (needs setup token) |
| POST | `/auth/login` | Dashboard sign-in (sets session cookie) |
| POST | `/auth/tokens` | Exchange username and password for an API token |
| GET/POST | `/tokens` | List or create API tokens |
| DELETE | `/tokens/{id}` | Revoke a token |
| GET/POST | `/campaigns` | List or create campaigns |
| GET/PATCH | `/campaigns/{id-or-slug}` | Read or update a campaign |
| GET/POST | `/campaigns/{id-or-slug}/batches` | List or create batches |
| GET/PATCH | `/batches/{id}` | Read or update a batch (destination override) |
| POST | `/batches/{id}/generate` | Queue generation of `count` codes (returns `202` and a job) |
| GET | `/jobs/{id}` | Job status and progress |
| GET | `/codes?campaign=&batch=&label=&after=&limit=` | Keyset-paginated code list |
| GET/PATCH | `/codes/{id}` | Read a code, or set its destination (`null` clears) and status |
| GET | `/analytics?campaign=&batch=&from=&to=` | Totals, daily series, top codes, breakdowns |
| GET | `/system/status` | Version, schema, event pipeline counters |
| GET | `/r/{public_id}` | **Public.** Permanent redirect (`302`). Not under `/api`. |

Example:

```bash
curl -s -X POST http://127.0.0.1:8080/api/v1/campaigns \
  -H "Authorization: Bearer $QRTRAIL_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Zurich posters","destination":"https://example.com/launch"}'
```

Errors use a stable shape: `{"error":{"code":"invalid_request","message":"..."}}`.

## Privacy

Redirect events store the time, the resolved code, the broad device category,
OS and browser family, a classification, and the referrer host. They do not
store IP addresses, cookies, fingerprints or precise location. Analytics are
link opens, not unique people. The mission document explains the
classification.

## Tests

```bash
go vet ./...
go test ./...   # add -race where cgo is available (CI runs it)
bash scripts/smoke-phase1.sh   # builds the binary and drives it end to end
```

## Documentation

- [`docs/openapi.yaml`](docs/openapi.yaml): management API description
- [`docs/deployment.md`](docs/deployment.md): Docker, reverse proxy, backups
- [`ARCHITECTURE.md`](ARCHITECTURE.md): design decisions and trade-offs
- [`docs/STATUS.md`](docs/STATUS.md): what is implemented, partial and deferred
- [`mission.md`](mission.md): product specification
- [`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md), [`CHANGELOG.md`](CHANGELOG.md)

## Licence

MIT. See [`LICENSE`](LICENSE).
