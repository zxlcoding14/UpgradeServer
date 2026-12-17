-- Mirror for `psql -f` users / DBAs. The authoritative copy lives in
-- internal/store/schema.sql (embedded, applied idempotently on boot). This file
-- is the incremental DDL for existing databases created before the telemetry
-- and feedback features were added.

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
