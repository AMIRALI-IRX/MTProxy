-- MTProxy panel schema (PostgreSQL). 0001: core tables.
CREATE TABLE IF NOT EXISTS admins (
    id          BIGSERIAL PRIMARY KEY,
    username    TEXT NOT NULL,
    pw_hash     TEXT NOT NULL,
    role        TEXT NOT NULL DEFAULT 'read_only'
                CHECK (role IN ('super_admin','admin','operator','read_only')),
    permissions TEXT[] NOT NULL DEFAULT '{}',
    quota_gb    DOUBLE PRECISION NOT NULL DEFAULT 0,
    disabled    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login  TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS admins_username_lower_idx ON admins (lower(username));

CREATE TABLE IF NOT EXISTS api_tokens (
    id           BIGSERIAL PRIMARY KEY,
    username     TEXT NOT NULL,
    name         TEXT NOT NULL DEFAULT '',
    token_hash   TEXT NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked      BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS api_tokens_username_idx ON api_tokens (lower(username));

CREATE TABLE IF NOT EXISTS login_fails (
    id        BIGSERIAL PRIMARY KEY,
    username  TEXT NOT NULL,
    ip        TEXT NOT NULL,
    failed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS login_fails_lookup_idx ON login_fails (lower(username), ip, failed_at DESC);

CREATE TABLE IF NOT EXISTS subscriptions (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    secret      TEXT NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ,
    status      TEXT NOT NULL DEFAULT 'active'
                CHECK (status IN ('active','suspended','expired')),
    note        TEXT NOT NULL DEFAULT '',
    port_name   TEXT NOT NULL DEFAULT '',
    volume_gb   DOUBLE PRECISION NOT NULL DEFAULT 0,
    user_count  INTEGER NOT NULL DEFAULT 1,
    ip_limit    INTEGER NOT NULL DEFAULT 0,
    coefficient DOUBLE PRECISION NOT NULL DEFAULT 1,
    group_id    TEXT NOT NULL DEFAULT '',
    port        INTEGER NOT NULL DEFAULT 443,
    created_by  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS subscriptions_group_idx ON subscriptions (group_id);
CREATE INDEX IF NOT EXISTS subscriptions_port_status_idx ON subscriptions (port, status);
CREATE INDEX IF NOT EXISTS subscriptions_created_by_idx ON subscriptions (lower(created_by));
CREATE INDEX IF NOT EXISTS subscriptions_expires_idx ON subscriptions (expires_at) WHERE status = 'active';

CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS audit (
    id     BIGSERIAL PRIMARY KEY,
    ts     TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor  TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT 'ok',
    ip     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS audit_ts_idx ON audit (ts DESC);
CREATE INDEX IF NOT EXISTS audit_actor_idx ON audit (lower(actor));

CREATE TABLE IF NOT EXISTS samples (
    id       BIGSERIAL PRIMARY KEY,
    ts       TIMESTAMPTZ NOT NULL DEFAULT now(),
    running  BOOLEAN NOT NULL DEFAULT FALSE,
    cpu      DOUBLE PRECISION NOT NULL DEFAULT 0,
    mem      DOUBLE PRECISION NOT NULL DEFAULT 0,
    net_in   BIGINT NOT NULL DEFAULT 0,
    net_out  BIGINT NOT NULL DEFAULT 0,
    host_cpu DOUBLE PRECISION NOT NULL DEFAULT 0,
    host_mem DOUBLE PRECISION NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS samples_ts_idx ON samples (ts DESC);

CREATE TABLE IF NOT EXISTS port_samples (
    id      BIGSERIAL PRIMARY KEY,
    ts      TIMESTAMPTZ NOT NULL DEFAULT now(),
    port    INTEGER NOT NULL,
    net_in  BIGINT NOT NULL DEFAULT 0,
    net_out BIGINT NOT NULL DEFAULT 0,
    cpu     DOUBLE PRECISION NOT NULL DEFAULT 0,
    mem     DOUBLE PRECISION NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS port_samples_port_ts_idx ON port_samples (port, ts DESC);
