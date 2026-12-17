-- UpgradeServer schema. Idempotent; applied automatically on service boot and
-- also usable directly with `psql -f migrations/0001_init.sql`.
-- (This file lives next to the Go code so it can be embedded via go:embed.)

CREATE TABLE IF NOT EXISTS releases (
    id           BIGSERIAL PRIMARY KEY,
    product      TEXT        NOT NULL,
    channel      TEXT        NOT NULL,
    arch         TEXT        NOT NULL,
    version      TEXT        NOT NULL,
    strategy     TEXT        NOT NULL,
    url          TEXT        NOT NULL,
    sha256       TEXT        NOT NULL DEFAULT '',
    size         BIGINT      NOT NULL DEFAULT 0,
    min_version  TEXT        NOT NULL DEFAULT '',
    changelog_cn TEXT        NOT NULL DEFAULT '',
    changelog_en TEXT        NOT NULL DEFAULT '',
    notes_url    TEXT        NOT NULL DEFAULT '',
    rollout      INT         NOT NULL DEFAULT 100,
    active       BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (product, channel, arch, version)
);

CREATE TABLE IF NOT EXISTS devices (
    device_id    TEXT        PRIMARY KEY,
    product      TEXT        NOT NULL DEFAULT '',
    channel      TEXT        NOT NULL DEFAULT '',
    arch         TEXT        NOT NULL DEFAULT '',
    last_version TEXT        NOT NULL DEFAULT '',
    ip           TEXT        NOT NULL DEFAULT '',
    user_agent   TEXT        NOT NULL DEFAULT '',
    first_seen   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS events (
    id              BIGSERIAL PRIMARY KEY,
    ts              TIMESTAMPTZ NOT NULL DEFAULT now(),
    device_id       TEXT        NOT NULL DEFAULT '',
    product         TEXT        NOT NULL DEFAULT '',
    channel         TEXT        NOT NULL DEFAULT '',
    arch            TEXT        NOT NULL DEFAULT '',
    kind            TEXT        NOT NULL,
    current_version TEXT        NOT NULL DEFAULT '',
    target_version  TEXT        NOT NULL DEFAULT '',
    ip              TEXT        NOT NULL DEFAULT '',
    user_agent      TEXT        NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS events_ts_idx       ON events (ts);
CREATE INDEX IF NOT EXISTS events_device_idx   ON events (device_id);
CREATE INDEX IF NOT EXISTS events_kind_ts_idx  ON events (kind, ts);
CREATE INDEX IF NOT EXISTS releases_pc_idx     ON releases (product, channel, arch);

-- One installed record per (device, target version): makes the report endpoint
-- idempotent and lets `SUM(installs)` == distinct upgraded users.
CREATE UNIQUE INDEX IF NOT EXISTS events_installed_uniq
    ON events (device_id, target_version) WHERE kind = 'installed';

-- ---- telemetry -----------------------------------------------------------
-- Client-side analytics (DuiLib EventTelemetry) funnel: named events with
-- string props, batched by the client. props stays as TEXT (not JSONB) so the
-- schema parses without pgx's extended-protocol JSON typing.

CREATE TABLE IF NOT EXISTS track_events (
    id          BIGSERIAL PRIMARY KEY,
    ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
    client      TEXT        NOT NULL DEFAULT '',
    app_version TEXT        NOT NULL DEFAULT '',
    name        TEXT        NOT NULL DEFAULT '',
    event_ts_ms BIGINT      NOT NULL DEFAULT 0,
    props       TEXT        NOT NULL DEFAULT '{}',
    ip          TEXT        NOT NULL DEFAULT '',
    user_agent  TEXT        NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS track_ts_idx      ON track_events (ts);
CREATE INDEX IF NOT EXISTS track_client_idx  ON track_events (client, ts);
CREATE INDEX IF NOT EXISTS track_name_idx    ON track_events (name, ts);

-- ---- feedback ------------------------------------------------------------
-- User problem reports. contact_* fields are encrypted (AES-GCM, base64url)
-- when PII_KEY is configured; otherwise plaintext. Attachments are stored as
-- metadata only — bytes live in the filestore backend under storage_key.

CREATE TABLE IF NOT EXISTS feedback (
    id             BIGSERIAL PRIMARY KEY,
    device_id      TEXT        NOT NULL DEFAULT '',
    product        TEXT        NOT NULL DEFAULT 'app',
    channel        TEXT        NOT NULL DEFAULT 'stable',
    arch           TEXT        NOT NULL DEFAULT '',
    app_version    TEXT        NOT NULL DEFAULT '',
    content        TEXT        NOT NULL,
    contact_phone  TEXT        NOT NULL DEFAULT '',
    contact_qq     TEXT        NOT NULL DEFAULT '',
    contact_wechat TEXT        NOT NULL DEFAULT '',
    status         TEXT        NOT NULL DEFAULT 'new',
    ip             TEXT        NOT NULL DEFAULT '',
    user_agent     TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS feedback_created_idx  ON feedback (created_at);
CREATE INDEX IF NOT EXISTS feedback_product_idx ON feedback (product, status);

CREATE TABLE IF NOT EXISTS feedback_attachments (
    id          BIGSERIAL PRIMARY KEY,
    feedback_id BIGINT      NOT NULL,
    kind        TEXT        NOT NULL,
    filename    TEXT        NOT NULL DEFAULT '',
    mime        TEXT        NOT NULL DEFAULT '',
    size        BIGINT      NOT NULL DEFAULT 0,
    storage_key TEXT        NOT NULL,
    sha256      TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS fb_attach_fid_idx ON feedback_attachments (feedback_id);