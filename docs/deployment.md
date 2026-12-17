# Deployment

QRTrail is one process with one SQLite file. Deploying it means running the
binary (or the container), putting HTTPS in front of it, and backing up the
data directory.

## 1. Choose the public URLs

- **Redirect base** (`QRTRAIL_REDIRECT_BASE_URL`): the prefix printed on every
  QR code, for example `https://qr.example.com/r/`. It is permanent. Changing
  it later breaks printed codes, so decide before printing.
- **Admin host**: where operators reach the dashboard and API, for example
  `https://qr-admin.example.com`. It can be the same host with a different
  path, but a separate host keeps the two surfaces apart.

## 2. Run with Docker Compose

```bash
cp .env.example .env          # edit QRTRAIL_REDIRECT_BASE_URL
docker compose up -d --build
docker compose logs qrtrail   # shows the one-time setup token on first start
```

The container listens on port 8080 and the compose file binds it to
`127.0.0.1` only. The data lives in the `qrtrail-data` volume.

## 3. Run as a binary

```bash
go build -o /usr/local/bin/qrtrail ./cmd/qrtrail
export QRTRAIL_LISTEN=127.0.0.1:8080
export QRTRAIL_DATA_DIR=/var/lib/qrtrail
export QRTRAIL_REDIRECT_BASE_URL=https://qr.example.com/r/
qrtrail serve
```

Run it under systemd or another supervisor so it restarts on failure. Stop it
with `SIGTERM`: the server stops accepting requests, finishes in-flight ones
for up to 10 seconds, and flushes buffered analytics events before exiting.

## 4. Reverse proxy and HTTPS

Route two things through the proxy: the redirect path and the admin surface.
Both can use one upstream. Keep `QRTRAIL_LISTEN` on loopback.

### Caddy (automatic HTTPS)

```caddyfile
qr.example.com {
    # Public redirects only. Everything else on this host is refused.
    handle /r/* {
        reverse_proxy 127.0.0.1:8080
    }
    respond 404
}

qr-admin.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### nginx

```nginx
server {
    listen 443 ssl http2;
    server_name qr.example.com;
    # ssl_certificate / ssl_certificate_key from your ACME client

    location /r/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;   # not trusted by QRTrail; see below
    }
    location / { return 404; }
}

server {
    listen 443 ssl http2;
    server_name qr-admin.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_read_timeout 60s;
    }
}
```

### Serving under an existing site's path

To serve the redirects at `https://example.com/qr/`, set
`QRTRAIL_REDIRECT_BASE_URL=https://example.com/qr/` and strip the prefix at the
proxy:

```nginx
location /qr/ {
    rewrite ^/qr/(.*)$ /r/$1 break;
    proxy_pass http://127.0.0.1:8080;
}
```

Only the redirect route should be exposed under that path. Never proxy
`/api/` or `/` from a public website path.

## Proxy headers

QRTrail does not read `X-Forwarded-For` or similar headers, so a client cannot
spoof its address to avoid the login rate limit. Its analytics do not record
IP addresses at all. Login limits therefore see the proxy's address. A proxy
that terminates many users' connections makes the per-address limit coarser;
the per-username limit still applies. Trusted-proxy configuration is a planned
addition.

## 5. Backups

The database is one file, `qrtrail.db`, in `QRTRAIL_DATA_DIR`. Use SQLite's
online backup so a copy is consistent while the server runs:

```bash
sqlite3 /var/lib/qrtrail/qrtrail.db ".backup '/backups/qrtrail-$(date +%F).db'"
```

Restore by stopping the server, replacing `qrtrail.db`, and starting it again.
Also copy the `-wal` file if it exists and the server is not stopped cleanly.

## 6. Health checks

- `GET /healthz`: the process is alive.
- `GET /readyz`: the database answers.
- `GET /api/v1/system/status` (authenticated): the event pipeline counters.
  Alert on a rising `dropped`, `lost_on_write` or `write_errors`.

## Upgrades

Back up first. Migrations run automatically at start and are recorded in
`schema_migrations`. Read `CHANGELOG.md` for any manual step.
