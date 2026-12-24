-- 0002: multi-node management. Central panel = control plane; proxy traffic
-- terminates on nodes (the local node is the master server itself and can be
-- switched off in Settings -> master_as_proxy_node).

CREATE TABLE IF NOT EXISTS nodes (
    id                BIGSERIAL PRIMARY KEY,
    name              TEXT NOT NULL,
    host              TEXT NOT NULL DEFAULT '',
    public_ip         TEXT NOT NULL DEFAULT '',
    public_domain     TEXT NOT NULL DEFAULT '',
    management_port   INTEGER NOT NULL DEFAULT 0,
    location          TEXT NOT NULL DEFAULT '',
    os                TEXT NOT NULL DEFAULT '',
    is_local          BOOLEAN NOT NULL DEFAULT FALSE,
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    maintenance       BOOLEAN NOT NULL DEFAULT FALSE,
    agent_version     TEXT NOT NULL DEFAULT '',
    hostname          TEXT NOT NULL DEFAULT '',
    config_version    BIGINT NOT NULL DEFAULT 0,
    registered_at     TIMESTAMPTZ,
    last_heartbeat_at TIMESTAMPTZ,
    logs_tail         TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS nodes_local_idx ON nodes (is_local) WHERE is_local;
CREATE INDEX IF NOT EXISTS nodes_enabled_idx ON nodes (enabled, maintenance);

-- Capacity settings per node (0 = no limit for counts/bandwidth).
CREATE TABLE IF NOT EXISTS node_capacity (
    node_id         BIGINT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    max_configs     INTEGER NOT NULL DEFAULT 0,
    cpu_pct         DOUBLE PRECISION NOT NULL DEFAULT 90,
    ram_pct         DOUBLE PRECISION NOT NULL DEFAULT 90,
    disk_pct        DOUBLE PRECISION NOT NULL DEFAULT 90,
    bandwidth_mbps  DOUBLE PRECISION NOT NULL DEFAULT 0
);

-- Node credentials: one-time registration token (hash only) and the agent's
-- Ed25519 public key. Private keys never leave the node.
CREATE TABLE IF NOT EXISTS node_credentials (
    node_id                BIGINT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    registration_token_hash TEXT NOT NULL DEFAULT '',
    registration_expires_at TIMESTAMPTZ,
    public_key             TEXT NOT NULL DEFAULT '',
    credential_created_at  TIMESTAMPTZ,
    credential_rotated_at  TIMESTAMPTZ,
    revoked_at             TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS node_heartbeats (
    id            BIGSERIAL PRIMARY KEY,
    node_id       BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    ts            TIMESTAMPTZ NOT NULL DEFAULT now(),
    agent_version TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS node_heartbeats_node_ts_idx ON node_heartbeats (node_id, ts DESC);

CREATE TABLE IF NOT EXISTS node_metrics (
    id              BIGSERIAL PRIMARY KEY,
    node_id         BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    ts              TIMESTAMPTZ NOT NULL DEFAULT now(),
    cpu_pct         DOUBLE PRECISION NOT NULL DEFAULT 0,
    ram_pct         DOUBLE PRECISION NOT NULL DEFAULT 0,
    ram_used        BIGINT NOT NULL DEFAULT 0,
    ram_total       BIGINT NOT NULL DEFAULT 0,
    disk_pct        DOUBLE PRECISION NOT NULL DEFAULT 0,
    disk_used       BIGINT NOT NULL DEFAULT 0,
    disk_total      BIGINT NOT NULL DEFAULT 0,
    net_in          BIGINT NOT NULL DEFAULT 0,
    net_out         BIGINT NOT NULL DEFAULT 0,
    uptime_seconds  BIGINT NOT NULL DEFAULT 0,
    load1           DOUBLE PRECISION NOT NULL DEFAULT 0,
    docker_available BOOLEAN NOT NULL DEFAULT FALSE,
    proxy_running   BOOLEAN NOT NULL DEFAULT FALSE,
    active_ports    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS node_metrics_node_ts_idx ON node_metrics (node_id, ts DESC);

-- Versioned, idempotent deployments of a node's desired proxy configuration.
CREATE TABLE IF NOT EXISTS node_deployments (
    id              BIGSERIAL PRIMARY KEY,
    node_id         BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    config_version  BIGINT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','applied','failed','rolled_back','superseded')),
    detail          TEXT NOT NULL DEFAULT '',
    rollback_status TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS node_deployments_node_idx ON node_deployments (node_id, id DESC);

-- Command queue pulled by agents (outbound-only management channel).
CREATE TABLE IF NOT EXISTS node_commands (
    id              BIGSERIAL PRIMARY KEY,
    node_id         BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    deployment_id   BIGINT REFERENCES node_deployments(id) ON DELETE SET NULL,
    type            TEXT NOT NULL CHECK (type IN ('apply_config','restart_proxy','stop_proxy')),
    config_version  BIGINT NOT NULL DEFAULT 0,
    payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','delivered','applied','failed','superseded')),
    detail          TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS node_commands_pending_idx ON node_commands (node_id, status, id);

CREATE TABLE IF NOT EXISTS node_activity_logs (
    id      BIGSERIAL PRIMARY KEY,
    node_id BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    ts      TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor   TEXT NOT NULL DEFAULT '',
    action  TEXT NOT NULL DEFAULT '',
    detail  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS node_activity_node_idx ON node_activity_logs (node_id, id DESC);

-- Replay protection for signed agent requests.
CREATE TABLE IF NOT EXISTS node_nonces (
    node_id BIGINT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    nonce   TEXT NOT NULL,
    ts      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, nonce)
);

-- Assignments: every subscription belongs to exactly one node.
ALTER TABLE subscriptions ADD COLUMN IF NOT EXISTS node_id BIGINT REFERENCES nodes(id);
ALTER TABLE subscriptions ADD COLUMN IF NOT EXISTS deployment_status TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE subscriptions ADD COLUMN IF NOT EXISTS last_synced_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS subscriptions_node_idx ON subscriptions (node_id, status);

-- The local node: the master server itself. Existing subscriptions move to
-- it, and master_as_proxy_node defaults ON so single-server installs and
-- upgrades keep working exactly as before.
INSERT INTO nodes (name, is_local, enabled, location, os)
SELECT 'سرور اصلی (محلی)', TRUE, TRUE, 'local', ''
WHERE NOT EXISTS (SELECT 1 FROM nodes WHERE is_local);
INSERT INTO node_capacity (node_id) SELECT id FROM nodes WHERE is_local
ON CONFLICT (node_id) DO NOTHING;
INSERT INTO node_credentials (node_id) SELECT id FROM nodes WHERE is_local
ON CONFLICT (node_id) DO NOTHING;
UPDATE subscriptions SET node_id = (SELECT id FROM nodes WHERE is_local)
WHERE node_id IS NULL;
INSERT INTO settings (key, value) VALUES ('master_as_proxy_node', 'true')
ON CONFLICT (key) DO NOTHING;
