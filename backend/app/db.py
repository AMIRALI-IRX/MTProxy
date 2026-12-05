from __future__ import annotations

import base64 as _b64
import hashlib
import os
import secrets as _secrets
import sqlite3

from . import config
from .utils import utc_now


def db() -> sqlite3.Connection:
    conn = sqlite3.connect(config.DB_PATH, timeout=10)
    conn.row_factory = sqlite3.Row
    return conn


def init_db() -> None:
    parent = os.path.dirname(config.DB_PATH)
    if parent:
        os.makedirs(parent, exist_ok=True)
    with db() as conn:
        conn.executescript(
            """
            CREATE TABLE IF NOT EXISTS admins(
              id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL, pw_hash TEXT NOT NULL,
              role TEXT NOT NULL DEFAULT 'admin',
              created_at TEXT NOT NULL, last_login TEXT DEFAULT '');
            CREATE TABLE IF NOT EXISTS audit(
              id INTEGER PRIMARY KEY, ts TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL,
              target TEXT DEFAULT '', result TEXT DEFAULT '', ip TEXT DEFAULT '');
            CREATE TABLE IF NOT EXISTS subscriptions(
              id INTEGER PRIMARY KEY, name TEXT NOT NULL, secret TEXT UNIQUE NOT NULL,
              created_at TEXT NOT NULL, expires_at TEXT DEFAULT '', status TEXT NOT NULL DEFAULT 'active',
              note TEXT DEFAULT '');
            CREATE TABLE IF NOT EXISTS port_samples(
              id INTEGER PRIMARY KEY, ts TEXT NOT NULL, port INTEGER NOT NULL,
              net_in REAL NOT NULL DEFAULT 0, net_out REAL NOT NULL DEFAULT 0);
            CREATE TABLE IF NOT EXISTS samples(
              id INTEGER PRIMARY KEY, ts TEXT NOT NULL, running INTEGER NOT NULL,
              cpu TEXT DEFAULT '', mem TEXT DEFAULT '', net_in REAL DEFAULT 0, net_out REAL DEFAULT 0,
              host_cpu REAL, host_mem REAL);
            CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS login_fails(username TEXT NOT NULL, ip TEXT NOT NULL, ts REAL NOT NULL);
            CREATE TABLE IF NOT EXISTS api_tokens(
              id INTEGER PRIMARY KEY, username TEXT NOT NULL, name TEXT NOT NULL,
              token_hash TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL,
              last_used_at TEXT DEFAULT '', revoked INTEGER NOT NULL DEFAULT 0);
            """
        )
        cols = {r["name"] for r in conn.execute("PRAGMA table_info(subscriptions)").fetchall()}
        for _col, _ddl in (("port_name", "TEXT DEFAULT ''"), ("volume_gb", "REAL DEFAULT 0"),
                           ("user_count", "INTEGER DEFAULT 1"), ("ip_limit", "INTEGER DEFAULT 0"),
                           ("coefficient", "REAL DEFAULT 1"), ("group_id", "INTEGER DEFAULT 0"),
                           ("port", "INTEGER DEFAULT 0"), ("engine", "TEXT DEFAULT 'official'"),
                           ("tls_domain", "TEXT DEFAULT ''"), ("created_by", "TEXT DEFAULT ''")):
            if _col not in cols:
                conn.execute(f"ALTER TABLE subscriptions ADD COLUMN {_col} {_ddl}")
        acols = {r["name"] for r in conn.execute("PRAGMA table_info(admins)").fetchall()}
        for _col, _ddl in (("permissions", "TEXT"), ("quota_gb", "REAL DEFAULT 0"),
                           ("disabled", "INTEGER DEFAULT 0")):
            if _col not in acols:
                conn.execute(f"ALTER TABLE admins ADD COLUMN {_col} {_ddl}")
        scols = {r["name"] for r in conn.execute("PRAGMA table_info(samples)").fetchall()}
        for _col, _ddl in (("host_cpu", "REAL"), ("host_mem", "REAL")):
            if _col not in scols:
                conn.execute(f"ALTER TABLE samples ADD COLUMN {_col} {_ddl}")
        # Seed proxy subscriptions from the environment secrets — ONCE, as a
        # first-install migration. The marker matters: without it, an admin
        # who deletes every subscription gets the legacy secret resurrected
        # as a ghost row on the next panel restart (seen live, v3.20.0).
        _seeded = conn.execute("SELECT value FROM settings WHERE key='legacy_seed_done'").fetchone()
        if not _seeded:
            row = conn.execute("SELECT COUNT(*) AS c FROM subscriptions").fetchone()
            if row and row["c"] == 0:
                from .engines import proxy_secrets  # lazy: avoids an import cycle
                for i, sec in enumerate(proxy_secrets(), start=1):
                    conn.execute(
                        "INSERT OR IGNORE INTO subscriptions(name, secret, created_at, status) VALUES(?,?,?, 'active')",
                        (f"user-{i}", sec, utc_now()),
                    )
            conn.execute("INSERT OR REPLACE INTO settings(key, value) VALUES('legacy_seed_done', '1')")


def audit(actor: str, action: str, target: str = "", result: str = "", ip: str = "") -> None:
    try:
        with db() as conn:
            conn.execute("INSERT INTO audit(ts, actor, action, target, result, ip) VALUES(?,?,?,?,?,?)",
                         (utc_now(), actor, action, target, result, ip))
    except Exception:
        pass


def get_setting(key: str, default: str = "") -> str:
    try:
        with db() as conn:
            row = conn.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone()
        return row["value"] if row else default
    except Exception:
        return default


def set_setting(key: str, value: str) -> None:
    with db() as conn:
        conn.execute("INSERT INTO settings(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
                     (key, value))


def public_host() -> str:
    return get_setting("public_host", "") or config.PUBLIC_HOST


def _enc_key() -> bytes:
    key = os.getenv("PANEL_ENC_KEY", "")
    if key:
        return key.encode()
    path = os.path.join(os.path.dirname(config.DB_PATH) or ".", "enc.key")
    try:
        if os.path.exists(path):
            return open(path, "rb").read().strip()
        raw = _b64.urlsafe_b64encode(_secrets.token_bytes(32))
        with open(path, "wb") as fh:
            fh.write(raw)
        os.chmod(path, 0o600)
        return raw
    except Exception:
        return _b64.urlsafe_b64encode(hashlib.sha256((config.PANEL_PASSWORD or "mtproxy").encode()).digest())


def secret_store_put(key: str, value: str) -> None:
    try:
        from cryptography.fernet import Fernet
        token = Fernet(_enc_key()).encrypt(value.encode()).decode()
        set_setting(key, "enc:" + token)
    except Exception:
        set_setting(key, value)


def secret_store_get(key: str) -> str:
    raw = get_setting(key, "")
    if raw.startswith("enc:"):
        try:
            from cryptography.fernet import Fernet
            return Fernet(_enc_key()).decrypt(raw[4:].encode()).decode()
        except Exception:
            return ""
    return raw


def allocated_gb(username: str) -> float:
    """Total plan volume (GB) of the proxies an admin has created."""
    try:
        with db() as conn:
            row = conn.execute(
                "SELECT COALESCE(SUM(volume_gb), 0) AS s FROM subscriptions WHERE created_by=?",
                (username,)).fetchone()
        return float(row["s"] or 0)
    except Exception:
        return 0.0
