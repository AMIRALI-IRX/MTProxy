from __future__ import annotations

import os
import re
import shutil
import time
from fastapi import APIRouter, Depends, HTTPException, Request
from typing import Any
from .. import backups, config, engines
from ..db import db, get_setting
from ..engines import active_groups, container_for, telemt_name
from ..security import require_auth, require_role, require_perm
from ..utils import utc_now

router = APIRouter()


@router.get("/api/v1/audit")
def read_audit(limit: int = 100, q: str = "", result: str = "", username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "audit.view")
    limit = max(1, min(limit, 500))
    sql = "SELECT ts, actor, action, target, result, ip FROM audit"
    conds: list[str] = []
    args: list[Any] = []
    q = q.strip()
    if q:
        conds.append("(actor LIKE ? OR action LIKE ? OR target LIKE ? OR ip LIKE ?)")
        like = f"%{q}%"
        args.extend([like, like, like, like])
    if result in ("ok", "denied", "error", "restart_required"):
        conds.append("result = ?")
        args.append(result)
    if conds:
        sql += " WHERE " + " AND ".join(conds)
    sql += " ORDER BY id DESC LIMIT ?"
    args.append(limit)
    with db() as conn:
        rows = conn.execute(sql, args).fetchall()
    return {"entries": [dict(r) for r in rows]}



@router.get("/api/v1/health-checks")
def health_checks(lang: str = "en", username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "monitoring.view")
    _fa = lang == "fa"
    _idle = "بیکار — اشتراک فعالی نیست" if _fa else "Idle — no active subscriptions"
    checks: list[dict[str, Any]] = []
    try:
        with db() as conn:
            conn.execute("SELECT 1").fetchone()
        _size = os.path.getsize(config.DB_PATH) if os.path.exists(config.DB_PATH) else 0
        checks.append({"key": "database", "status": "ok", "detail": (f"سالم · {_size // 1024} KB" if _fa else f"SQLite OK \u00b7 {_size // 1024} KB")})
    except Exception as exc:
        checks.append({"key": "database", "status": "fail", "detail": str(exc)[:120]})
    _dinfo = engines.run_docker(["version", "--format", "{{.Server.Version}}"], 8)
    checks.append({"key": "docker", "status": "ok" if _dinfo.get("ok") else "fail",
                   "detail": ((_dinfo.get("stdout") or _dinfo.get("error") or "").strip() or ("در دسترس نیست" if _fa else "unavailable"))[:120]})
    try:
        with db() as conn:
            _active_n = conn.execute(
                "SELECT COUNT(*) AS c FROM subscriptions WHERE status='active'").fetchone()["c"]
    except Exception:
        _active_n = 0
    _insp = engines.run_docker(["inspect", "--format", "{{.State.Running}}", config.CONTAINER], 6)
    _running = bool(_insp.get("ok") and (_insp.get("stdout") or "").strip() == "true")
    if _running:
        checks.append({"key": "container", "status": "ok",
                       "detail": "در حال اجرا" if _fa else "running"})
    elif _active_n == 0:
        checks.append({"key": "container", "status": "ok", "detail": _idle})
    else:
        checks.append({"key": "container", "status": "fail",
                       "detail": "در حال اجرا نیست" if _fa else "not running"})
    import socket as _socket
    import struct as _struct
    _gw = ""
    try:
        for _line in open("/proc/net/route").read().splitlines()[1:]:
            _parts = _line.split()
            if _parts[1] == "00000000":
                _gw = _socket.inet_ntoa(_struct.pack("<L", int(_parts[2], 16)))
                break
    except Exception:
        _gw = ""
    if _gw:
        try:
            with _socket.create_connection((_gw, int(config.PROXY_PORT)), timeout=2):
                pass
            checks.append({"key": "port", "status": "ok",
                           "detail": (f"پورت {config.PROXY_PORT} باز است" if _fa
                                      else f"TCP {config.PROXY_PORT} reachable via host gateway")})
        except Exception as exc:
            if _active_n == 0:
                checks.append({"key": "port", "status": "ok", "detail": _idle})
            else:
                checks.append({"key": "port", "status": "fail", "detail": str(exc)[:120]})
    else:
        if _active_n == 0:
            checks.append({"key": "port", "status": "ok", "detail": _idle})
        else:
            checks.append({"key": "port", "status": "fail",
                           "detail": "درگاه شبکه پیدا نشد" if _fa else "host gateway unavailable"})
    _ps = engines.run_docker(["ps", "--format", "{{.Names}}"], 8)
    _names = [n.strip() for n in (_ps.get("stdout") or "").splitlines() if n.strip()]
    _pat = re.compile(re.escape(config.CONTAINER) + r"(-p\d+|-telemt-p\d+)?$")
    _inst = [n for n in _names if _pat.fullmatch(n)]
    checks.append({"key": "instances", "status": "ok", "detail": (f"{len(_inst)} نمونه در حال اجرا" if _fa else f"{len(_inst)} proxy instance(s) running")})
    try:
        _u = shutil.disk_usage(os.path.dirname(config.DB_PATH) or "/")
        _pct = round(_u.used / _u.total * 100, 1)
        checks.append({"key": "disk", "status": "warn" if _pct >= 85 else "ok",
                       "detail": (f"مصرف {_pct}% · {_u.free // (1024 ** 3)} GB آزاد" if _fa else f"{_pct}% used \u00b7 {_u.free // (1024 ** 3)} GB free")})
    except Exception as exc:
        checks.append({"key": "disk", "status": "warn", "detail": str(exc)[:120]})
    try:
        _files = sorted(f for f in os.listdir(backups._backup_dir()) if f.endswith(".zip"))
        if _files:
            _age = round((time.time() - os.path.getmtime(os.path.join(backups._backup_dir(), _files[-1]))) / 3600, 1)
            checks.append({"key": "backup", "status": "warn" if _age > 72 else "ok",
                           "detail": (f"آخرین بکاپ {_age} ساعت پیش · {len(_files)} فایل" if _fa else f"last backup {_age} h ago \u00b7 {len(_files)} file(s)")})
        else:
            checks.append({"key": "backup", "status": "warn", "detail": "هنوز بکاپی نیست" if _fa else "no backups yet"})
    except Exception as exc:
        checks.append({"key": "backup", "status": "warn", "detail": str(exc)[:120]})
    _overall = "fail" if any(c["status"] == "fail" for c in checks) else ("warn" if any(c["status"] == "warn" for c in checks) else "ok")
    return {"overall": _overall, "checks": checks, "version": config.APP_VERSION, "timestamp": utc_now()}
