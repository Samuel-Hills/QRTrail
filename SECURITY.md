# Security policy

## Reporting a vulnerability

Please **do not** open a public issue for a security problem.

Report it privately through GitHub's "Report a vulnerability" button on the
repository's Security tab. If that is unavailable, contact the maintainer
through the address on their GitHub profile.

Include the version or commit, the steps to reproduce, and the impact you
expect. You will get an acknowledgement within 7 days. Confirmed issues are
fixed on `main`, released, and credited in the changelog unless you ask to
remain anonymous.

## Scope

In scope: the redirect route, the management API and authentication, the
dashboard, the CLI, and the database migrations.

Particularly important classes of issue for this project:

- Open redirects or any way for a request to choose a redirect target.
- Authentication or authorisation bypass, CSRF, or token leakage.
- Injection (SQL, HTML, header) and unsafe handling of uploads (later phases).
- Anything that stores or exposes more personal data than documented.

## Supported versions

Until 1.0, only the latest release receives security fixes.

## Operator guidance

- Serve QRTrail over HTTPS and keep the management API off the public internet
  unless it is behind authentication you trust. See `docs/deployment.md`.
- Keep `QRTRAIL_ALLOW_HTTP_DESTINATIONS` at its default (`false`) in production.
- Store the data directory on a volume with backups. The database contains
  campaign data and password and token verifiers, but no plaintext secrets.
