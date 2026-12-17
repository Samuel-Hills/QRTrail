-- Initial schema for QRTrail (Phase 1 vertical slice).
-- Timestamps are UTC strings in the form 2006-01-02T15:04:05.000Z so that
-- lexical comparison matches chronological order.

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE TABLE sessions (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    csrf_token  TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    expires_at  TEXT NOT NULL
);

CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    scopes       TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    last_used_at TEXT,
    revoked_at   TEXT
);

CREATE TABLE campaigns (
    id          INTEGER PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    tags        TEXT NOT NULL DEFAULT '[]',
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    starts_at   TEXT,
    ends_at     TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

-- Append-only destination history. The effective destination of a scope is
-- its most recent revision. A NULL url on a code or batch means "no override,
-- inherit from the parent" and is how an override is cleared.
CREATE TABLE destination_revisions (
    id         INTEGER PRIMARY KEY,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('campaign', 'batch', 'code')),
    scope_id   INTEGER NOT NULL,
    url        TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_destination_revisions_scope ON destination_revisions(scope_type, scope_id, id);

CREATE TABLE batches (
    id            INTEGER PRIMARY KEY,
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id),
    name          TEXT NOT NULL,
    design        TEXT NOT NULL DEFAULT '',
    label_prefix  TEXT NOT NULL UNIQUE,
    next_sequence INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT NOT NULL
);
CREATE INDEX idx_batches_campaign ON batches(campaign_id);

CREATE TABLE codes (
    id          INTEGER PRIMARY KEY,
    public_id   TEXT NOT NULL UNIQUE,
    label       TEXT NOT NULL UNIQUE,
    campaign_id INTEGER NOT NULL REFERENCES campaigns(id),
    batch_id    INTEGER REFERENCES batches(id),
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled', 'archived')),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX idx_codes_campaign ON codes(campaign_id, id);
CREATE INDEX idx_codes_batch ON codes(batch_id);

CREATE TABLE jobs (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL,
    status     TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    params     TEXT NOT NULL DEFAULT '{}',
    total      INTEGER NOT NULL DEFAULT 0,
    done       INTEGER NOT NULL DEFAULT 0,
    error      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- One row per redirect request that resolved to a registered code.
-- Requests for unknown public IDs are not stored (they cannot be attributed).
-- No IP address, cookie or device fingerprint is stored.
CREATE TABLE redirect_events (
    id                       TEXT PRIMARY KEY,
    occurred_at              TEXT NOT NULL,
    code_id                  INTEGER NOT NULL REFERENCES codes(id),
    campaign_id              INTEGER NOT NULL REFERENCES campaigns(id),
    batch_id                 INTEGER,
    design                   TEXT NOT NULL DEFAULT '',
    destination_revision_id  INTEGER,
    result                   TEXT NOT NULL CHECK (result IN ('redirected', 'inactive', 'destination_invalid')),
    method                   TEXT NOT NULL,
    classification           TEXT NOT NULL CHECK (classification IN ('likely_human', 'suspected_automation', 'head_request')),
    device_category          TEXT NOT NULL,
    os                       TEXT NOT NULL,
    browser                  TEXT NOT NULL,
    referrer_host            TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_events_campaign_time ON redirect_events(campaign_id, occurred_at);
CREATE INDEX idx_events_code_time ON redirect_events(code_id, occurred_at);
CREATE INDEX idx_events_batch_time ON redirect_events(batch_id, occurred_at);
