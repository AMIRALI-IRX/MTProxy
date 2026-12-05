from __future__ import annotations

import re
import secrets as _secrets
from datetime import datetime, timedelta, timezone
from fastapi import APIRouter, Depends, HTTPException, Request
from typing import Any
from .. import config, notify
from ..db import allocated_gb, audit, db
from ..engines import apply_proxy_config, port_conflict, sub_port, subscription_view, test_proxy_connection
from ..engines import current_tag
from ..security import _ip
from ..schemas import SubscriptionIn
from ..security import get_admin, require_auth, require_perm, require_role, role_of
from ..utils import utc_now

router = APIRouter()


def _quota_of(owner: str) -> float:
    row = get_admin(owner)
    if not row or role_of(owner) == "super_admin":
        return 0.0
    try:
        return float(row["quota_gb"] or 0)
    except (IndexError, KeyError, TypeError, ValueError):
        return 0.0


def _quota_gate(owner: str, projected_total: float, wants_unlimited: bool) -> None:
    quota = _quota_of(owner)
    if quota <= 0:
        return
    if wants_unlimited:
        raise HTTPException(status_code=422, detail="برای ادمین دارای سقف حجم، پروکسی نامحدود نمی‌شود ساخت — A quota-limited admin cannot create an unlimited-volume proxy.")
    if projected_total > quota + 1e-9:
        raise HTTPException(status_code=422, detail=f"سقف حجم این ادمین {quota:g} گیگ است و تخصیص فعلی {allocated_gb(owner):g} گیگ است — This admin's volume quota is {quota:g} GB and {allocated_gb(owner):g} GB is already allocated.")


@router.get("/api/v1/subscriptions")
def list_subscriptions(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.view")
    with db() as conn:
        rows = conn.execute("SELECT * FROM subscriptions ORDER BY id").fetchall()
    # 24h traffic totals per port, from the per-port samples (one query).
    _since = (datetime.now(timezone.utc) - timedelta(hours=24)).isoformat()
    _totals: dict[int, list[float]] = {}
    _last: dict[int, tuple[float, float]] = {}
    with db() as conn:
        _srows = conn.execute(
            "SELECT port, net_in, net_out FROM port_samples WHERE ts>=? ORDER BY port, id",
            (_since,)).fetchall()
    for _sr in _srows:
        _p = int(_sr["port"])
        _acc = _totals.setdefault(_p, [0.0, 0.0])
        if _p in _last:
            _acc[0] += max(0.0, float(_sr["net_in"]) - _last[_p][0])
            _acc[1] += max(0.0, float(_sr["net_out"]) - _last[_p][1])
        _last[_p] = (float(_sr["net_in"]), float(_sr["net_out"]))
    _views = []
    for _r in rows:
        _v = subscription_view(_r)
        _t = _totals.get(sub_port(_r) or int(config.PROXY_PORT))
        _v["traffic_in"] = int(_t[0]) if _t else 0
        _v["traffic_out"] = int(_t[1]) if _t else 0
        _views.append(_v)
    return {"subscriptions": _views,
            "sponsored_tag_configured": bool(current_tag()),
            "note": "Traffic is measurable per proxy instance, not per subscription; expiry/suspension revoke the secret on the real proxy."}


@router.post("/api/v1/subscriptions")
def create_subscription(body: SubscriptionIn, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.manage")
    name = body.name.strip()
    if not (1 <= len(name) <= 48) or any(ord(ch) < 32 for ch in name):
        raise HTTPException(status_code=422, detail="Invalid subscription name.")
    port_name = body.port_name.strip()
    if port_name and not re.fullmatch(r"[\w .\-\u200c]{1,48}", port_name, re.UNICODE):
        raise HTTPException(status_code=422, detail="Invalid port name.")
    if body.users < 1 or body.users > 16:
        raise HTTPException(status_code=422, detail="Users must be between 1 and 16.")
    if body.volume_gb < 0 or body.volume_gb > 100000:
        raise HTTPException(status_code=422, detail="Invalid volume.")
    if body.ip_limit < 0 or body.ip_limit > 10000:
        raise HTTPException(status_code=422, detail="Invalid IP limit.")
    if body.coefficient < 0.1 or body.coefficient > 100:
        raise HTTPException(status_code=422, detail="Invalid coefficient.")
    if body.port and not (body.port == 443 or 1024 <= body.port <= 65535):
        raise HTTPException(status_code=422, detail="Invalid port.")
    if body.port and port_conflict(body.port):
        raise HTTPException(status_code=422, detail=f"پورت {body.port} روی سرور گرفته شده است — Port {body.port} is already in use on this server.")
    if body.engine not in ("official", "telemt"):
        raise HTTPException(status_code=422, detail="Invalid engine.")
    tls_domain = body.tls_domain.strip().lower()
    if tls_domain and not re.fullmatch(r"[a-z0-9.\-]{3,253}", tls_domain):
        raise HTTPException(status_code=422, detail="Invalid TLS domain.")
    if body.engine == "telemt" and not tls_domain:
        with db() as _c:
            used = {row[0] for row in _c.execute("SELECT DISTINCT tls_domain FROM subscriptions WHERE engine='telemt' AND tls_domain!=''").fetchall()}
        tls_domain = next((d for d in config.TLS_DOMAIN_POOL if d not in used), config.TLS_DOMAIN_POOL[0])
    with db() as conn:
        count = conn.execute("SELECT COUNT(*) AS c FROM subscriptions").fetchone()["c"]
    if count + body.users > 16:
        raise HTTPException(status_code=422, detail="Maximum of 16 secrets reached (official image limit).")
    _quota_gate(username, allocated_gb(username) + float(body.volume_gb) * int(body.users),
                float(body.volume_gb) <= 0)
    expires = ""
    if body.days:
        from datetime import timedelta
        expires = (datetime.now(timezone.utc) + timedelta(days=body.days)).isoformat()
    created = []
    with db() as conn:
        group_id = 0
        for i in range(body.users):
            label = name if body.users == 1 else f"{name} - {i + 1}"
            cur = conn.execute(
                "INSERT INTO subscriptions(name, secret, created_at, expires_at, note, port_name, volume_gb, user_count, ip_limit, coefficient, group_id, status, port, engine, tls_domain, created_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                (label, _secrets.token_hex(16), utc_now(), expires, body.note[:200], port_name,
                 float(body.volume_gb), int(body.users), int(body.ip_limit), float(body.coefficient), group_id,
                 "active" if body.active else "suspended", int(body.port), body.engine, tls_domain, username))
            if i == 0:
                group_id = int(cur.lastrowid)
                conn.execute("UPDATE subscriptions SET group_id=? WHERE id=?", (group_id, group_id))
            created.append(conn.execute("SELECT * FROM subscriptions WHERE id=?", (cur.lastrowid,)).fetchone())
    applied = apply_proxy_config("subscription created")
    audit(username, "subscription.create", name, "applied" if applied["applied"] else "stored_only", _ip(request))
    notify._notify("✅ اشتراک جدید ساخته شد: «" + name + "» — پورت " + str(body.port or config.PROXY_PORT)
            + (f" — {body.users} کاربر" if body.users > 1 else "")
            + (f" — اعتبار {body.days} روز" if body.days else " — بدون انقضا"))
    views = [subscription_view(r) for r in created]
    return {"subscription": views[0], "subscriptions": views, "apply": applied}



@router.put("/api/v1/subscriptions/{sub_id}")
def update_subscription(sub_id: int, body: SubscriptionIn, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.manage")
    name = body.name.strip()
    if not (1 <= len(name) <= 48) or any(ord(ch) < 32 for ch in name):
        raise HTTPException(status_code=422, detail="Invalid subscription name.")
    port_name = body.port_name.strip()
    if port_name and not re.fullmatch(r"[\w .\-\u200c]{1,48}", port_name, re.UNICODE):
        raise HTTPException(status_code=422, detail="Invalid port name.")
    if body.users < 1 or body.users > 16:
        raise HTTPException(status_code=422, detail="Users must be between 1 and 16.")
    if body.volume_gb < 0 or body.volume_gb > 100000:
        raise HTTPException(status_code=422, detail="Invalid volume.")
    if body.ip_limit < 0 or body.ip_limit > 10000:
        raise HTTPException(status_code=422, detail="Invalid IP limit.")
    if body.coefficient < 0.1 or body.coefficient > 100:
        raise HTTPException(status_code=422, detail="Invalid coefficient.")
    if body.port and not (body.port == 443 or 1024 <= body.port <= 65535):
        raise HTTPException(status_code=422, detail="Invalid port.")
    if body.port and port_conflict(body.port):
        raise HTTPException(status_code=422, detail=f"پورت {body.port} روی سرور گرفته شده است — Port {body.port} is already in use on this server.")
    if body.engine not in ("official", "telemt"):
        raise HTTPException(status_code=422, detail="Invalid engine.")
    tls_domain = body.tls_domain.strip().lower()
    if tls_domain and not re.fullmatch(r"[a-z0-9.\-]{3,253}", tls_domain):
        raise HTTPException(status_code=422, detail="Invalid TLS domain.")
    if body.engine == "telemt" and not tls_domain:
        with db() as _c:
            used = {row[0] for row in _c.execute("SELECT DISTINCT tls_domain FROM subscriptions WHERE engine='telemt' AND tls_domain!=''").fetchall()}
        tls_domain = next((d for d in config.TLS_DOMAIN_POOL if d not in used), config.TLS_DOMAIN_POOL[0])
    expires = ""
    if body.days:
        from datetime import timedelta
        expires = (datetime.now(timezone.utc) + timedelta(days=body.days)).isoformat()
    with db() as conn:
        row = conn.execute("SELECT * FROM subscriptions WHERE id=?", (sub_id,)).fetchone()
        if not row:
            raise HTTPException(status_code=404, detail="Subscription not found.")
        gid = row["group_id"] or row["id"]
        group = conn.execute("SELECT * FROM subscriptions WHERE (group_id=? AND group_id!=0) OR id=? ORDER BY id", (gid, gid)).fetchall()
        _owner = (row["created_by"] or "") if "created_by" in row.keys() else ""
        if not _owner:
            _owner = username
        _old_sum = sum(float(g["volume_gb"] or 0) for g in group)
        _quota_gate(_owner, allocated_gb(_owner) - _old_sum + float(body.volume_gb) * int(body.users),
                    float(body.volume_gb) <= 0)
        gids = [g["id"] for g in group]
        others = conn.execute("SELECT COUNT(*) AS c FROM subscriptions").fetchone()["c"] - len(gids)
        if others + body.users > 16:
            raise HTTPException(status_code=422, detail="Maximum of 16 secrets reached (official image limit).")
        keep = gids[:body.users]
        for extra in gids[body.users:]:
            conn.execute("DELETE FROM subscriptions WHERE id=?", (extra,))
        for idx, rid in enumerate(keep):
            label = name if body.users == 1 else f"{name} - {idx + 1}"
            conn.execute("UPDATE subscriptions SET name=?, port_name=?, volume_gb=?, ip_limit=?, coefficient=?, user_count=?, expires_at=?, group_id=?, status=?, port=?, engine=?, tls_domain=?, created_by=? WHERE id=?",
                         (label, port_name, float(body.volume_gb), int(body.ip_limit), float(body.coefficient), int(body.users), expires, gid,
                          "active" if body.active else "suspended", int(body.port), body.engine, tls_domain, _owner, rid))
        for j in range(len(keep), body.users):
            conn.execute("INSERT INTO subscriptions(name, secret, created_at, expires_at, note, port_name, volume_gb, user_count, ip_limit, coefficient, group_id, status, port, engine, tls_domain, created_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                         (f"{name} - {j + 1}", _secrets.token_hex(16), utc_now(), expires, "", port_name,
                          float(body.volume_gb), int(body.users), int(body.ip_limit), float(body.coefficient), gid,
                          "active" if body.active else "suspended", int(body.port), body.engine, tls_domain, _owner))
        rows = conn.execute("SELECT * FROM subscriptions WHERE group_id=? ORDER BY id", (gid,)).fetchall()
    applied = apply_proxy_config("subscription edited")
    audit(username, "subscription.edit", name, "applied" if applied["applied"] else "stored_only", _ip(request))
    return {"subscriptions": [subscription_view(r) for r in rows], "apply": applied}


@router.get("/api/v1/subscriptions/{sub_id}/traffic")
def subscription_traffic(sub_id: int, hours: int = 24, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "traffic.view")
    with db() as conn:
        row = conn.execute("SELECT * FROM subscriptions WHERE id=?", (sub_id,)).fetchone()
    if not row:
        raise HTTPException(status_code=404, detail="Subscription not found.")
    port = sub_port(row) or int(config.PROXY_PORT)
    since = (datetime.now(timezone.utc) - timedelta(hours=max(1, min(int(hours), 168)))).isoformat()
    with db() as conn:
        rows = conn.execute(
            "SELECT ts, net_in, net_out FROM port_samples WHERE port=? AND ts>=? ORDER BY id",
            (port, since)).fetchall()
    points = [{"ts": r["ts"], "in": float(r["net_in"]), "out": float(r["net_out"])} for r in rows]

    def _total(key: str) -> int:
        vals = [p[key] for p in points]
        return int(sum(max(0.0, b - a) for a, b in zip(vals, vals[1:])))

    return {"port": port, "points": points, "total_in": _total("in"), "total_out": _total("out")}


@router.post("/api/v1/subscriptions/{sub_id}/test")
def subscription_test(sub_id: int, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.manage")
    with db() as conn:
        row = conn.execute("SELECT * FROM subscriptions WHERE id=?", (sub_id,)).fetchone()
    if not row:
        raise HTTPException(status_code=404, detail="Subscription not found.")
    result = test_proxy_connection(row)
    audit(username, "subscription.test", str(sub_id), "ok" if result.get("ok") else "fail", _ip(request))
    return result


@router.post("/api/v1/subscriptions/{sub_id}/{op}")
def subscription_op(sub_id: int, op: str, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.manage")
    if op not in ("suspend", "reactivate", "delete", "renew"):
        raise HTTPException(status_code=404, detail="Unknown operation.")
    with db() as conn:
        row = conn.execute("SELECT * FROM subscriptions WHERE id=?", (sub_id,)).fetchone()
        if not row:
            raise HTTPException(status_code=404, detail="Subscription not found.")
        if op == "suspend":
            conn.execute("UPDATE subscriptions SET status='suspended' WHERE id=?", (sub_id,))
        elif op == "reactivate":
            conn.execute("UPDATE subscriptions SET status='active' WHERE id=?", (sub_id,))
        elif op == "renew":
            from datetime import timedelta
            base = row["expires_at"] if (row["expires_at"] and row["expires_at"] > utc_now()) else utc_now()
            base_dt = datetime.fromisoformat(base.replace("Z", "+00:00")) if "T" in base else datetime.now(timezone.utc)
            conn.execute("UPDATE subscriptions SET status='active', expires_at=? WHERE id=?",
                         ((base_dt + timedelta(days=30)).isoformat(), sub_id))
        elif op == "delete":
            conn.execute("DELETE FROM subscriptions WHERE id=?", (sub_id,))
    applied = apply_proxy_config(f"subscription {op}")
    audit(username, f"subscription.{op}", str(sub_id), "applied" if applied["applied"] else "stored_only", _ip(request))
    _op_msgs = {"delete": "🗑 اشتراک حذف شد", "suspend": "⏸ اشتراک تعلیق شد",
                "reactivate": "▶️ اشتراک فعال شد", "renew": "🔄 اشتراک تمدید شد"}
    if op in _op_msgs:
        notify._notify(f"{_op_msgs[op]}: «{row['name']}»")
    return {"ok": True, "apply": applied}
