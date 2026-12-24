#!/usr/bin/env python3
"""Migrate the old Python panel's SQLite DB (panel.db) to the Go panel.

Stdlib only. Reads the old DB read-only and emits an import file for
PostgreSQL (SQL by default, or JSON). It never writes to the old DB and
never connects to PostgreSQL itself — review the output, then apply it:

    python3 scripts/migrate_from_python.py /path/to/panel.db --out migration.sql
    docker compose exec -T postgres psql -U mtproxy -d mtproxy < migration.sql

Use --dry-run to print only the conversion report (counts, converted legacy
rows, dropped bot settings) without writing an import file.

Conversions (owner decisions, docs/en/FEATURE_INVENTORY.md):
  * Legacy non-official subscriptions (engine != 'official', e.g. telemt /
    FakeTLS) become official MTProxy subscriptions keeping the SAME port and
    secret, so existing dd links keep working; tls_domain is dropped.
  * Telegram notification-bot settings are dropped and reported by key
    (values are never printed — the bot token must not leak into logs).
  * Sponsored proxy TAG (proxy_tag) is kept.
  * public_host is split into public_domain / server_ip (and kept as
    public_host for compatibility); both link variants then work.
  * Admin password hashes are carried over verbatim (Argon2id / PBKDF2);
    the Go backend verifies the legacy formats, so nobody is locked out.
  * API token hashes are carried over; existing Bearer tokens keep working.

Target schema: panel/backend/internal/repositories/migrations/0001_init.sql (same table names; differences
handled here: permissions TEXT[] instead of JSON text, group_id TEXT,
samples cpu/mem numeric instead of text, net counters BIGINT, port 0 ->
443). Emitted SQL is plain, commented, idempotent (ON CONFLICT DO NOTHING,
settings DO UPDATE) and wrapped in one transaction.
"""
from __future__ import annotations

import argparse
import ipaddress
import math
import os
import tempfile
import json
import re
import sqlite3
import sys
from pathlib import Path

# Settings that belonged to the removed Telegram notification bot, plus the
# old one-time seed marker. Dropped and reported (keys only, never values).
BOT_SETTING_KEYS = {
    "telegram_bot_token", "telegram_chat_id", "notify_events",
    "bot_last_chat_id", "bot_last_chat_name",
}
DROP_SETTING_KEYS = BOT_SETTING_KEYS | {"legacy_seed_done"}
SECRET_RE = re.compile(r"^[0-9a-fA-F]{32}$")
TAG_RE = re.compile(r"^[0-9a-fA-F]{32}$")


def table_columns(conn: sqlite3.Connection, table: str) -> list[str]:
    return [r[1] for r in conn.execute(f"PRAGMA table_info({table})")]


def fetch(conn: sqlite3.Connection, table: str) -> list[dict]:
    cols = table_columns(conn, table)
    if not cols:
        return []
    conn.row_factory = sqlite3.Row
    order = " ORDER BY id" if "id" in cols else ""
    return [dict(r) for r in conn.execute(f"SELECT * FROM {table}{order}")]


def clean_ts(v):
    """Old DB stores '' for unset timestamps; PostgreSQL wants NULL."""
    return None if v in ("", None) else v


def convert(db_path: str, include_samples: bool = True) -> tuple[dict, dict]:
    """Return (data, report). data: table -> list[row dict] ready to emit."""
    uri = Path(db_path).resolve().as_uri() + "?mode=ro"
    conn = sqlite3.connect(uri, uri=True)
    try:
        admins = fetch(conn, "admins")
        subs = fetch(conn, "subscriptions")
        settings_rows = fetch(conn, "settings")
        audit = fetch(conn, "audit")
        tokens = fetch(conn, "api_tokens")
        samples = fetch(conn, "samples") if include_samples else []
        port_samples = fetch(conn, "port_samples") if include_samples else []
    finally:
        conn.close()

    report: dict = {"converted_legacy": [], "dropped_settings": [],
                    "warnings": [], "counts": {}}

    out_admins = []
    for a in admins:
        perms = []
        if a.get("permissions"):
            try:
                parsed = json.loads(a["permissions"])
                perms = parsed if isinstance(parsed, list) else []
            except (ValueError, TypeError):
                report["warnings"].append(
                    f"admin {a.get('username')!r}: unparseable permissions, role preset will apply")
                perms = []
        out_admins.append({
            "id": a["id"], "username": a["username"], "pw_hash": a["pw_hash"],
            "role": a.get("role") or "admin", "permissions": perms,
            "quota_gb": a.get("quota_gb") or 0,
            "disabled": bool(a.get("disabled") or 0),
            "created_at": clean_ts(a.get("created_at")),
            "last_login": clean_ts(a.get("last_login")),
        })

    out_subs = []
    for s in subs:
        engine = (s.get("engine") or "official").strip().lower()
        secret = (s.get("secret") or "").strip().lower()
        if secret.startswith("dd") and len(secret) == 34:
            secret = secret[2:]
        if not SECRET_RE.match(secret):
            report["warnings"].append(
                f"subscription id={s['id']} name={s.get('name')!r}: secret is not 32 hex, kept as-is")
        if engine != "official":
            report["converted_legacy"].append({
                "id": s["id"], "name": s.get("name"), "from_engine": engine,
                "port": s.get("port") or 0, "tls_domain_dropped": s.get("tls_domain") or "",
            })
        out_subs.append({
            "id": s["id"], "name": s["name"], "secret": secret,
            "created_at": clean_ts(s.get("created_at")),
            "expires_at": clean_ts(s.get("expires_at")),
            "status": s.get("status") or "active", "note": s.get("note") or "",
            "port_name": s.get("port_name") or "",
            "volume_gb": s.get("volume_gb") or 0,
            "user_count": s.get("user_count") or 1,
            "ip_limit": s.get("ip_limit") or 0,
            "coefficient": s.get("coefficient") if s.get("coefficient") is not None else 1,
            "group_id": str(s["group_id"]) if s.get("group_id") else "",
            "port": s.get("port") or 443,
            "created_by": s.get("created_by") or "",
        })

    settings: dict[str, str] = {}
    for r in settings_rows:
        key, value = r["key"], r["value"]
        if key in DROP_SETTING_KEYS:
            report["dropped_settings"].append(key)
            continue
        settings[key] = "" if value is None else str(value)
    # public_host -> public_domain / server_ip split (both link variants).
    host = (settings.get("public_host") or "").strip()
    if host:
        try:
            ipaddress.ip_address(host)
            settings.setdefault("server_ip", host)
        except ValueError:
            settings.setdefault("public_domain", host)
    tag = (settings.get("proxy_tag") or "").strip()
    if tag and not TAG_RE.match(tag):
        report["warnings"].append("proxy_tag is not 32 hex; kept as-is, fix it in the Sponsored page")
    report["sponsored_tag_kept"] = bool(tag)
    report["public_host"] = host or None
    report["public_domain"] = settings.get("public_domain")
    report["server_ip"] = settings.get("server_ip")

    out_tokens = [{
        "id": t["id"], "username": t["username"], "name": t["name"],
        "token_hash": t["token_hash"], "created_at": clean_ts(t.get("created_at")),
        "last_used_at": clean_ts(t.get("last_used_at")),
        "revoked": bool(t.get("revoked") or 0),
    } for t in tokens]
    out_audit = [{
        "id": r["id"], "ts": clean_ts(r.get("ts")), "actor": r["actor"],
        "action": r["action"], "target": r.get("target") or "",
        "result": r.get("result") or "", "ip": r.get("ip") or "",
    } for r in audit]
    def num(v):  # old samples stored cpu/mem as text like '5%' / '100MiB'
        if isinstance(v, (int, float)):
            return float(v)
        m = re.match(r"\s*([0-9]+(?:\.[0-9]+)?)", str(v or ""))
        return float(m.group(1)) if m else 0.0
    out_samples = [{
        "id": r["id"], "ts": clean_ts(r.get("ts")),
        "running": bool(r.get("running") or 0), "cpu": num(r.get("cpu")),
        "mem": num(r.get("mem")), "net_in": int(round(r.get("net_in") or 0)),
        "net_out": int(round(r.get("net_out") or 0)),
        "host_cpu": r.get("host_cpu") or 0, "host_mem": r.get("host_mem") or 0,
    } for r in samples]
    out_port_samples = [{
        "id": r["id"], "ts": clean_ts(r.get("ts")), "port": r["port"],
        "net_in": int(round(r.get("net_in") or 0)),
        "net_out": int(round(r.get("net_out") or 0)),
    } for r in port_samples]

    data = {
        "admins": out_admins, "subscriptions": out_subs,
        "settings": [{"key": k, "value": v} for k, v in sorted(settings.items())],
        "audit": out_audit, "api_tokens": out_tokens,
        "samples": out_samples, "port_samples": out_port_samples,
    }
    report["counts"] = {t: len(rows) for t, rows in data.items()}
    return data, report


def sql_literal(v) -> str:
    if v is None:
        return "NULL"
    if isinstance(v, bool):
        return "TRUE" if v else "FALSE"
    if isinstance(v, (int, float)):
        if isinstance(v, float) and not math.isfinite(v):
            return "0"
        return repr(v)
    if isinstance(v, list):  # permissions -> TEXT[]
        if not v:
            return "'{}'::text[]"
        return "ARRAY[" + ", ".join(sql_literal(x) for x in v) + "]::text[]"
    return "'" + str(v).replace("'", "''") + "'"


def emit_sql(data: dict, report: dict) -> str:
    lines = [
        "-- MTProxy migration: Python/SQLite -> Go/PostgreSQL",
        "-- Generated by scripts/migrate_from_python.py — review before applying.",
        f"-- counts: {json.dumps(report['counts'])}",
        f"-- legacy rows converted to official: {len(report['converted_legacy'])}",
        f"-- bot settings dropped: {', '.join(report['dropped_settings']) or 'none'}",
        "BEGIN;",
    ]
    for table, rows in data.items():
        if not rows:
            continue
        cols = list(rows[0].keys())
        conflict = ("ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value"
                    if table == "settings" else "ON CONFLICT DO NOTHING")
        lines.append(f"\n-- {table}: {len(rows)} rows")
        for row in rows:
            vals = ", ".join(sql_literal(row[c]) for c in cols)
            lines.append(f"INSERT INTO {table} ({', '.join(cols)}) VALUES ({vals}) {conflict};")
        if "id" in cols:
            lines.append(
                f"SELECT setval(pg_get_serial_sequence('{table}', 'id'), "
                f"COALESCE((SELECT MAX(id) FROM {table}), 1));")
    lines.append("\nCOMMIT;")
    return "\n".join(lines) + "\n"


def print_report(report: dict) -> None:
    print("Migration report")
    print("  counts:", ", ".join(f"{k}={v}" for k, v in report["counts"].items()))
    print(f"  legacy non-official -> official: {len(report['converted_legacy'])}")
    for c in report["converted_legacy"]:
        print(f"    - id={c['id']} name={c['name']!r} engine={c['from_engine']} "
              f"port={c['port']} (secret kept, tls_domain dropped: {c['tls_domain_dropped']!r})")
    print("  bot settings dropped (values never shown):",
          ", ".join(report["dropped_settings"]) or "none")
    print(f"  sponsored TAG kept: {report['sponsored_tag_kept']}")
    print(f"  public_host={report['public_host']!r} -> "
          f"public_domain={report['public_domain']!r} server_ip={report['server_ip']!r}")
    for w in report["warnings"]:
        print("  WARNING:", w)


def main(argv=None) -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("db", help="path to the old panel.db (opened read-only)")
    p.add_argument("--format", choices=("sql", "json"), default="sql")
    p.add_argument("--out", help="output file (default: stdout; report goes to stderr)")
    p.add_argument("--dry-run", action="store_true",
                   help="print the report only, write nothing")
    p.add_argument("--skip-samples", action="store_true",
                   help="do not migrate samples/port_samples history")
    args = p.parse_args(argv)

    if not Path(args.db).is_file():
        print(f"ERROR: {args.db} not found", file=sys.stderr)
        return 2
    data, report = convert(args.db, include_samples=not args.skip_samples)
    # Report goes to stderr when the payload itself goes to stdout, so
    # `... > migration.sql` never mixes the report into the SQL.
    if args.out or args.dry_run:
        print_report(report)
    else:
        import contextlib
        with contextlib.redirect_stdout(sys.stderr):
            print_report(report)
    if args.dry_run:
        print("Dry run: nothing written.")
        return 0
    payload = emit_sql(data, report) if args.format == "sql" else \
        json.dumps({"data": data, "report": report}, ensure_ascii=False, indent=2) + "\n"
    if args.out:
        # Payload contains secrets/hashes: write atomically, mode 600,
        # never world-readable regardless of umask.
        out_path = Path(args.out)
        fd, tmp = tempfile.mkstemp(dir=str(out_path.parent or "."),
                                   prefix=out_path.name + ".tmp.")
        try:
            with os.fdopen(fd, "w", encoding="utf-8") as f:
                f.write(payload)
            os.chmod(tmp, 0o600)
            os.replace(tmp, out_path)
        except BaseException:
            try:
                os.unlink(tmp)
            except OSError:
                pass
            raise
        print(f"Wrote {args.out} ({len(payload)} bytes, {args.format}). "
              "It contains secrets/hashes — keep it private, delete after import.")
    else:
        sys.stdout.write(payload)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
