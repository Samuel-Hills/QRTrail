# QRTrail — Project Mission

**Project:** `qrtrail`  
**Tagline:** Make the physical world measurable.  
**GitHub description:** Open-source, CLI-first infrastructure for mass-generating, deploying and tracking individually serialized QR codes, with self-hosted analytics, dynamic redirects and map-based campaign management.

## 1. Mission

Build a genuinely useful, open-source, self-hosted platform for physical-world marketing analytics. QRTrail should make it as straightforward to create, distribute, manage and measure thousands of physical QR codes as it is to run an online advertising campaign.

The product is not merely a QR image generator or URL shortener. Its core is a programmable system that ties a uniquely identified physical asset to a campaign, a planned or actual deployment location, a configurable destination and an observable history of link opens and conversions.

QRTrail must be usable from a web dashboard, a standalone CLI and a documented REST API. Users must own their domains, data and infrastructure, be free to generate codes without artificial limits, and be able to keep printed codes working without depending on a proprietary hosted service.

## 2. Product principles

- **One physical copy, one unique ID.** A thousand identical-looking stickers may have the same destination but must be distinguishable individually.
- **Maps are first-class.** Operators may register deployment coordinates before printing, arrange planned placements on a map, and confirm or amend their actual locations later. Never require scanner location permission to measure a known placement.
- **Permanent QR links, changeable destinations.** Printed artwork stays valid when the campaign destination is updated.
- **CLI-first, not CLI-only.** All core operations must have noninteractive, scriptable command-line and API equivalents, including analytics and placement management.
- **Own your infrastructure.** A single self-hosted installation should provide everything needed to generate, redirect and analyze codes. Integrating it into an existing website must be straightforward.
- **Honest analytics.** Distinguish observed HTTP requests, estimated human visits, returning browsers, known physical placements, approximate network location and explicitly shared visitor coordinates. Do not claim access to physical camera IDs or exact unique people.
- **Privacy by design.** Collect only data proportionate to the configured purpose. Detailed analytics must not depend on covert device fingerprinting or bypassing browser permissions.

## 3. Core user journey

1. Install QRTrail locally or on a server and configure a permanent HTTPS redirect base URL, e.g. `https://qr.example.com/r/` or `https://example.com/qr/`.
2. Create a campaign such as `zurich-poster-launch`, with a default destination and optional UTM parameters.
3. Choose a design and generate 1,000 QR codes in a batch. Every code receives an immutable public identifier and human-readable asset label, e.g. `ZRH-0001`. The code encodes a permanent public redirect URL, not the final destination or internal database ID.
4. Either import known locations from CSV/GeoJSON and associate them with assets before printing, or create planned placements manually on the map. Unassigned codes are valid too.
5. Export individually named PNG/SVG files, a manifest and print-ready PDFs. When using a poster or sticker template, stamp the corresponding unique code and optional serial label into each copy.
6. Confirm actual deployments from the mobile-friendly dashboard: select or scan your own code in an authenticated placement workflow, confirm a map pin or grant one-time device location permission, add a description and optionally a photo.
7. A visitor opens a QR URL. The public redirect route records the permitted event data, resolves the current validated destination and redirects the visitor quickly. No unnecessary interstitial should appear by default.
8. View campaign and asset performance across a map, timeline, device categories, placement groups and designs. Export reports, compare results and update destinations without reprinting.

### Example: known locations

Suppose a campaign contains 250 stickers with 250 known legal advertising placements. Import a manifest of the asset-to-location assignments, generate the corresponding print sheet, and place each numbered sticker at its assigned location. The campaign map can show total visits per sticker as soon as the links are opened. The map represents **registered asset locations**, not necessarily where every visitor physically was when they opened the URL. A photographed or shared QR code could be opened elsewhere.

## 4. Functional scope

### 4.1 Campaigns, designs and batches

- Create, edit, archive and list campaigns, with names, descriptions, tags, default destinations, default tracking policies and optional start/end dates.
- Organize codes into batches and design variants; support per-code and batch-level destination overrides.
- Generate arbitrary positive quantities, with bounded asynchronous jobs, progress feedback and configurable server limits for safe resource usage. No artificial licensing caps.
- Preserve stable code identifiers, campaign associations and existing analytics when a destination is edited.
- Enable, disable or archive codes individually or in bulk, with explicit behavior for inactive codes. Never automatically recycle identifiers or silently reassign them to unrelated campaigns.
- Support CSV import and export; validate duplicate IDs, invalid coordinates, URLs and missing columns before applying changes. Offer dry runs and useful error reports.
- Include a batch manifest mapping asset labels, public identifiers, URLs, filenames, campaign/design IDs, destinations and placement metadata. Do not include API credentials.

### 4.2 QR generation and printing

- Use a maintained QR encoding library. Generate valid QR codes on demand without third-party QR services.
- Export individual SVG and high-resolution PNG files, ZIP archives and print-ready vector PDF label sheets.
- Configure dimensions in millimetres, paper size (A4, A3, Letter or custom), columns, spacing, margins, optional cut lines and serial labels.
- Include an adequate quiet zone, appropriate error correction, high contrast and validation that codes remain readable. Do not sacrifice scannability for styling.
- Support a simple reusable artwork template with a defined QR rectangle, label position and output dimensions; overlay the unique code on each copy. Start with PNG/SVG artwork upload and defer complex WYSIWYG editing.
- Decode-test generated outputs as part of automated tests; print and scan a sample batch before release.

### 4.3 Planned and actual placement mapping

A placement is a record of where an asset is intended to be or was deployed. It is distinct from visitor geolocation.

- Store asset coordinates (latitude/longitude), optional accuracy, location label, address or notes, deployment status, placement time, and optional reference photo.
- Support creating and moving map pins, entering coordinates manually, bulk import from CSV/GeoJSON, and filtering by campaign, batch, design and status.
- Distinguish `unassigned`, `planned`, `deployed`, `removed` and `unknown` states. Preserve placement history if an asset is moved; one active placement per physical asset in the MVP.
- Let authenticated operators register placements on mobile by scanning an asset, finding it by serial label or choosing an existing planned placement. Use one-time location permission only when the operator requests it; manual selection must always work.
- Map view: marker clustering, scan-count visualization, placement status, click-through to asset details, map bounds filtering, and a list/table alternative.
- Provide an asset-placement heatmap and campaign comparisons. For assets with no registered location, show an unassigned group rather than fabricating coordinates.
- If visitor geography is enabled, show it in a clearly separate layer/report with its source and uncertainty. Do not substitute IP-derived positions for verified asset locations.
- Use configurable map tiles and required attribution; never send private placement or event data to a geocoding provider without explicit configuration. Do not rely on unrestricted access to a public tile server at scale.

### 4.4 Redirect service and existing-website integration

The canonical public URL pattern is configurable. A typical request is `GET /r/<public_id>`.

- Resolve the immutable ID to the enabled asset and its effective destination (asset override, batch override, or campaign default).
- Use a temporary redirect (`302` by default) and appropriate cache controls so destination changes and future link opens are not lost to permanent browser or CDN caching.
- Accept only configured destination URLs and safe schemes (`https` by default; development HTTP only when configured). Never accept an arbitrary redirect target from a request query parameter.
- Public redirect routes are unauthenticated; administrative APIs, assets, analytics and exports are authenticated and access-controlled.
- Record an event in a bounded, reliable local pipeline without calling external analytics or GeoIP services in the redirect critical path. Analytics errors must not unnecessarily break a valid redirect; monitor and surface event-recording failures.
- Use short, unguessable public IDs, distinct from internal IDs. Return appropriate responses for missing or disabled codes. Avoid revealing private campaign information.
- Provide a Docker Compose setup and a standalone server, plus clear reverse-proxy instructions for serving the public redirect route under an existing website's subdomain or path. Separate public redirect and authenticated management endpoints.
- The CLI must be able to target a remote QRTrail server and optionally render files locally for registered codes. Do not create unregistered, purportedly trackable QR links by accident.
- Provide an optional documented HTTP event/webhook integration for external applications; authenticated management and conversion endpoints must not be confused with the public redirect URL encoded into a code.

### 4.5 Analytics and event semantics

Capture and report accurately, with tracking policies configurable per deployment or campaign.

**Baseline redirect events (cookie-free by default):**

| Field | Semantics |
| --- | --- |
| Event ID | Unique internal identifier for the event |
| Asset, campaign, batch, design | Attribution from the resolved code |
| Timestamp | UTC server receipt time; display in the selected timezone |
| Placement association | Active known placement, if any, at the time of the event |
| Request classification | Redirect request, suspected bot/prefetch, operator/test traffic, or other supported category |
| Device category, OS, browser | Broad estimates from available request metadata, with `unknown` when unavailable |
| Country/region/city | Optional approximate IP-derived geography, with source and uncertainty when available |
| Network/ASN | Optional coarse network information where appropriate |
| Referrer | Optional sanitized origin/host only by default; may be absent |
| Destination revision | Which destination was resolved at the time |
| Response/result | Success, inactive, invalid, or other defined result where relevant |

A normal QR link cannot tell whether a camera merely recognized the code, whether the URL was typed manually, or whether a preview service fetched it. Call the primary metric **link opens / redirect requests**, with a filtered estimate of likely human visits. Avoid inflated claims; expose the limits of bot and preview filtering. Treat HEAD requests, known crawlers, authenticated placement activity and test events separately.

**Returning visits:** Optional consent-based first-party browser identifiers may support estimated unique/returning browser counts and attribution where appropriate. Without suitable consent/identity, report the metric as unavailable or explicitly estimated; do not invent exact counts. Shared browsers, cleared cookies and different devices make this inherently approximate. No persistent cross-site or covert fingerprinting, MAC addresses, IMEIs, camera identifiers, WebRTC IP discovery or permission bypasses.

**IP handling:** IP addresses are visible to most server deployments as network identifiers, not necessarily a person's original address. Respect explicitly configured trusted proxy boundaries; do not trust arbitrary forwarded headers. Use local GeoIP enrichment where possible and avoid retaining full raw IP addresses in normal analytics. If an operator has a justified, reviewed requirement to retain raw IPs for operational/security logging, make it separately opt-in, restricted, time-limited, auditable and off by default. Do not treat hashing as guaranteed anonymization.

**Precise visitor location:** Optional, explicitly enabled consent mode only. Use an HTTPS landing page with a clear explanation, a user-initiated location request and an equally usable skip/continue route. Collect a one-time coordinate observation and reported accuracy only if permission is granted; denial, timeout, lack of GPS or browser limitations must not prevent the destination opening. Prefer aggregated reports and configurable precision/retention. Do not silently track subsequent movements. Default instant redirects do not request precise location.

**Conversions:** Provide an optional destination integration accepting authenticated server-to-server conversion events or a deliberately configured first-party integration. Associate a conversion with the originating code/campaign using a short-lived opaque attribution token or another documented method, respecting consent and applicable requirements. Deduplicate events using stable event IDs. Support aggregate actions such as sign-up, form submission and purchase, without requiring names, emails or payment data. Distinguish deterministic attribution from estimated attribution and do not expose tokens on unrelated destinations by default.

**Dashboard reports:**

- Total requests, likely human link opens, suspected automation and optional distinct browser counts.
- Time series by hour/day/week, time-of-day distribution and trends.
- Top campaigns, batches, designs, placements and individual codes.
- Map of registered placements with event counts, plus separate optional visitor-region reports.
- Device, operating system, browser and network/geographic breakdowns where available.
- Conversion totals and rates (display denominator and attribution coverage), and optional campaign cost/CPA.
- Filters for date range, campaign, batch, design, tag, placement, status and classification.
- CSV/JSON exports with a documented schema, pagination, field permissions, and data-minimizing defaults.
- No scan-through rate or impressions metric unless the operator has supplied a real impression denominator; no demographic, identity or location guesses based on unsupported signals.

### 4.6 CLI

Ship a first-class, cross-platform CLI binary. Commands below are the proposed public interface; preserve intent if naming is refined.

```bash
# Configure a running instance; prompt securely for credentials or use env vars.
qrtrail init --server https://admin.example.com
qrtrail campaign create zurich-posters --destination https://example.com

# Generate and register 1,000 codes in a campaign, then export them.
qrtrail generate --campaign zurich-posters --count 1000 \
  --label-prefix ZRH --format svg --output ./stickers

# Import pre-planned physical locations from a manifest.
qrtrail placement import --campaign zurich-posters --file placements.csv --dry-run
qrtrail placement import --campaign zurich-posters --file placements.csv
qrtrail placement set ZRH-0001 --lat 47.3769 --lng 8.5417 \
  --label "Authorized poster board" --status planned
qrtrail placement confirm ZRH-0001

# Export a print-ready PDF and update a destination after printing.
qrtrail export --campaign zurich-posters --format pdf --paper a4 \
  --width-mm 45 --height-mm 45 --output ./stickers.pdf
qrtrail code update ZRH-0001 --destination https://example.com/offer

# Query or export analytics.
qrtrail analytics --campaign zurich-posters --from 2026-12-01 --format table
qrtrail analytics --campaign zurich-posters --format json
qrtrail export --campaign zurich-posters --type events --format csv --output ./events.csv
```

- Human-readable output and stable machine-readable JSON/CSV, consistent exit codes, `--help`, and environment-variable configuration.
- Support pagination, noninteractive automation, idempotent creation/import where practical and explicit confirmation for destructive operations.
- Never print access tokens or raw personal data to normal console logs. Support safe credential handling, e.g. environment variables or an OS credential store.
- CLI bulk actions use the same API and validation as the dashboard. Analytics are not computed independently by the CLI.

### 4.7 Web UI

Build a clean, fast, mobile-friendly dashboard with an original visual identity. The main views are:

1. **Overview:** Campaign totals, recent activity and quick links.
2. **Campaign detail:** Analytics, map, batches, designs, codes, filters and exports.
3. **Bulk generator:** Quantity, destination, serial format, design/template, print sheet configuration and preview.
4. **Placement map:** Import, plan, register, confirm, edit, cluster and inspect assets.
5. **Code detail:** Stable URL, downloadable image, effective destination, location/status, revision history and individual performance.
6. **Settings:** Public base URL, access/API tokens, tracking/consent policy, retention and integrations.

Keep placement registration practical on a smartphone. Prioritize clear metrics and functional maps rather than decorative charts. Include loading, empty, disabled, failure and partial-data states. Do not expose private analytics via public redirect endpoints.

### 4.8 REST API and webhooks

Version the management API (`/api/v1`). Document it using OpenAPI and include example requests with authentication, validation errors, pagination and idempotency behavior.

Minimum resources: campaigns, batches, designs, codes, placements and placement history, destination revisions, analytics aggregates, exports, jobs and API tokens. Provide bulk endpoints rather than requiring users to issue thousands of individual HTTP requests.

Example routes (refine after documenting the resource model):

- `POST /api/v1/campaigns`
- `POST /api/v1/campaigns/{id}/batches`
- `POST /api/v1/batches/{id}/generate`
- `PATCH /api/v1/codes/{id}`
- `POST /api/v1/placements/import`
- `PATCH /api/v1/codes/{id}/placement`
- `GET /api/v1/analytics`
- `POST /api/v1/exports`
- `GET /api/v1/jobs/{id}`
- `POST /api/v1/conversions`

Optional subsequent feature: signed outbound webhooks for completed jobs and permitted, minimized analytics events. Include retries, idempotency, delivery status and explicit destination/egress security controls. Never send full IP addresses or precise visitor locations through webhooks by default.

## 5. Proposed technical architecture

Prefer a small, maintainable modular monolith over microservices for the first release. These are default design decisions, not immutable requirements; document any reasonable changes.

| Layer | Proposed choice |
| --- | --- |
| Server and CLI | Go; shared types and API client; a single server binary and standalone CLI distribution |
| Web app | TypeScript + React, production assets embedded in or served by the backend |
| Storage | SQLite with migrations and indexes for the single-instance MVP; PostgreSQL support after the core is stable and load-tested |
| Background jobs | Bounded persistent database-backed jobs for generation, export, cleanup and optional GeoIP enrichment |
| Maps | Leaflet or MapLibre with configurable tiles and map attribution |
| QR/print rendering | Maintained QR encoder and PDF library; deterministic SVG/PNG generation |
| Deployment | Docker Compose and direct binary; documented reverse proxy, HTTPS, persistent data volume, backup/restore |
| API documentation | OpenAPI, example curl/CLI requests and clear error contracts |
| Licence | MIT proposed; verify dependencies are compatible and include third-party notices where required |

### Data model

At minimum, create explicit tables/entities for users/admin accounts, API tokens, campaigns, designs, batches, assets/codes, placement records/history, destination revisions, redirect events, optional consented browser identifiers, conversion events, jobs and configuration. Separate optional sensitive event fields and operational logs using restricted access and retention controls. Use indexes for public IDs, campaign/time queries, asset/time queries and active placements. Track schema migrations in source control.

Use a deterministic approach to precedence (asset > batch > campaign). Use a stable label plus an immutable random public ID for each asset. Labels may be editable but are never the sole permanent lookup identity. Do not encode location, user identity, campaign metadata or administrative secrets directly in the public QR URL.

### Security, reliability and data governance

- Secure first-run admin setup; authenticated dashboard sessions with secure cookies and CSRF protection where applicable. Scoped, revocable API tokens; store token verifiers rather than plaintext secrets.
- Enforce access checks server-side. Validate uploaded artwork, file sizes and content types; handle SVG and templates safely, sanitize paths/filenames and avoid executing uploaded content.
- Rate-limit abusive traffic, protect admin endpoints, prevent injection, open redirects and SSRF, and configure trusted reverse proxies explicitly.
- Require HTTPS in production. Keep credentials in environment configuration or secret storage; no hard-coded secrets.
- Configure reasonable event retention, deletion, export controls and periodic purge tasks. Default to minimized analytics; publish a transparent explanation of what each tracking mode collects. Operators must review applicable privacy and marketing rules, including for Switzerland/EU where relevant. Provide tools rather than claiming universal compliance.
- Keep public routes fast and robust under normal and burst traffic. Make backpressure, failed analytics writes and job failures observable.
- Provide health/readiness endpoints, structured logs with sensitive data removed, backup/restore procedures and automated migration tests.
- Maintain clear README, CONTRIBUTING, SECURITY, LICENSE, example environment config and deployment guide. Include dependency/version pinning, CI tests and release instructions.

## 6. Implementation roadmap

### Phase 1 — Working vertical slice (required)

Create the repository structure, backend, migrations, secure admin setup, authenticated API, campaign and batch CRUD, immutable IDs, URL redirect, baseline cookie-free event storage and a CLI to create a campaign and generate a real batch. Add a simple campaign analytics page.

**Demo:** A new user starts a local instance, generates 100 codes all pointing to one destination, opens two different links, sees counts assigned to the correct assets, changes a destination and verifies the original QR URL still resolves correctly.

### Phase 2 — Physical deployment and print (required)

Implement manifest import/export, planning and registration map, placement history/status, mobile placement workflow, individual SVG/PNG downloads, ZIP and print-ready PDF sheets. Add simple artwork overlay and asset detail views.

**Demo:** Import 100 planned locations, tie them to generated serials, export a print sheet, confirm several placements and see the correct visit totals on the placement map. Moving one asset preserves previous placement attribution.

### Phase 3 — Analytics and hardening (required before public v1)

Improve bot/prefetch classification, optional coarse local GeoIP, filtering, aggregate analytics, event export, admin settings, retention and deployment documentation. Verify common browser/scanner behavior, stress test burst redirects/batch creation, and harden authentication and upload paths.

### Phase 4 — Optional advanced features (after the MVP)

Add consented returning-browser estimates and optional permission-based visitor geolocation, conversion attribution, A/B design reporting, signed webhooks, PostgreSQL deployment, team/project permissions, SDKs and potentially an MCP server. Work on these only after the core end-to-end experience is reliable. Avoid broadening scope into a general-purpose marketing suite.

## 7. Definition of done and acceptance tests

The first public MVP is complete only when all of the following are reproducible:

- [ ] Clone the repo, configure an environment file, start the service and sign in using documented commands.
- [ ] Use the CLI/API to generate 1,000 distinct, valid QR codes sharing one campaign and destination. Decode a sample (and ideally every generated code) to confirm the expected unique URLs; receive a manifest and correctly labeled files.
- [ ] Load a known-location CSV with 1,000 rows and visualize the correctly assigned assets on a clustered map. Reject invalid coordinates/duplicates without silent corruption.
- [ ] Generate printable PDFs with correct physical dimensions, quiet zones and serial labels; scan a physical test print.
- [ ] Open multiple codes and verify they resolve correctly; repeated requests increment the proper event counts; bot/preview/operator traffic is clearly classified rather than silently asserted to be human.
- [ ] Modify a destination and demonstrate that the original printed QR URL still works; reject unsafe targets and demonstrate that arbitrary URL parameters cannot turn the service into an open redirect.
- [ ] Confirm/move/remove a placement and preserve its history and past-event association. Show registered placement data even when no visitor location is available.
- [ ] Display dashboard totals and filtered reports matching API and CLI output, and export the corresponding CSV/JSON with documented fields.
- [ ] Verify ordinary mode neither requests visitor GPS permission nor sets a tracking cookie nor retains full raw IPs. If an optional consented mode is implemented, test acceptance, refusal, timeout, revocation and normal onward navigation.
- [ ] Verify no public route exposes private analytics; test unauthorized management requests, revocation, unsafe uploads and proxy spoofing.
- [ ] Demonstrate persistence across restart, successful backup/restore, retention cleanup and documented recovery from failed jobs.
- [ ] Run automated unit, integration and end-to-end tests, including a load test with documented hardware, dataset size and measured redirect throughput/latency. Publish real results rather than promised performance numbers.

## 8. Instructions to the implementation agent

Treat this document as the product mission and initial specification. Build working software, not merely a mockup or a long design proposal.

1. Inspect the existing repository, if any. Preserve legitimate prior work and do not overwrite unrelated files. Establish the repository layout and a concise `ARCHITECTURE.md` recording key trade-offs.
2. Convert phases into a tracked implementation checklist; prioritize the smallest vertical slice that genuinely works end to end. Choose stable dependencies and document versions.
3. Make pragmatic implementation choices when details are unspecified. Keep interfaces extensible but avoid premature abstractions. Ask for clarification only when a material decision cannot be safely inferred.
4. Build incrementally: implement, run and test each vertical slice before moving to the next. Use realistic demo campaigns and synthetic events only in a clearly labeled demo or test environment.
5. Prioritize data correctness, scannability, security, physical placement usability, migration safety and clean setup over superficial feature parity. Never include fabricated metrics, pretend that a QR camera read is observable, or implement covert tracking.
6. Provide actual commands to run the application and CLI, test the API, generate a batch, print a sheet, import known placements, simulate safe test requests, inspect analytics and deploy behind a reverse proxy. Document any missing functionality honestly.
7. Finish with a working repository, passing tests, an installation guide, API documentation, a clear licence and a report separating implemented, partially implemented and deferred functionality.

**The product is successful when someone can deploy and measure real printed campaigns with their own infrastructure and trust both the stability of their QR links and the meaning of their analytics.**
