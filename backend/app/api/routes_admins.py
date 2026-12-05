from __future__ import annotations

import json as _json
import re
import sqlite3
from typing import Any

from fastapi import APIRouter, Depends, HTTPException, Request

from .. import config
from ..db import allocated_gb, audit, db
from ..schemas import AdminIn, AdminUpdateIn, MePasswordIn, MeUsernameIn, TokenIn
from ..security import (
    ALL_PERMS,
    ROLE_PERMS,
    _bump_session_epoch,
    _ip,
    create_api_token,
    get_admin,
    hash_password,
    is_disabled,
    list_api_tokens,
    perms_of,
    require_auth,
    require_perm,
    revoke_api_token,
    role_of,
    verify_admin,
)
from ..utils import utc_now

router = APIRouter()


def _clean_perms(value):
    if value is None:
        return None
    return sorted({p for p in value if p in ALL_PERMS})


def _check_ceilings(caller: str, role: str, perms) -> None:
    if config.ROLE_RANK.get(role, 0) > config.ROLE_RANK.get(role_of(caller), 0):
        raise HTTPException(status_code=403, detail="You cannot grant a role higher than your own.")
    if perms is not None and role_of(caller) != "super_admin":
        if set(perms) - perms_of(caller):
            raise HTTPException(status_code=403, detail="You cannot grant permissions you do not hold.")


def _admin_view(row) -> dict[str, Any]:
    uname = row["username"]
    with db() as conn:
        cnt = conn.execute("SELECT COUNT(*) AS c FROM subscriptions WHERE created_by=?",
                           (uname,)).fetchone()["c"]
    def _f(key, cast, default):
        try:
            return cast(row[key])
        except (IndexError, KeyError, TypeError, ValueError):
            return default
    return {"id": row["id"], "username": uname, "role": row["role"],
            "created_at": row["created_at"], "last_login": row["last_login"],
            "quota_gb": _f("quota_gb", float, 0.0) or 0.0,
            "disabled": _f("disabled", bool, False),
            "custom_permissions": _f("permissions", lambda v: v is not None, False),
            "permissions": sorted(perms_of(uname)),
            "allocated_gb": allocated_gb(uname), "proxies": cnt}


def _other_super_exists(exclude: str) -> bool:
    if config.PANEL_USER:
        return True
    with db() as conn:
        rows = conn.execute("SELECT username FROM admins WHERE role='super_admin' AND username!=?",
                            (exclude,)).fetchall()
    return any(not is_disabled(r["username"]) for r in rows)


@router.get("/api/v1/admins")
def list_admins(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "admins.manage")
    with db() as conn:
        rows = conn.execute("SELECT * FROM admins ORDER BY id").fetchall()
    return {"admins": [_admin_view(r) for r in rows],
            "bootstrap_admin": config.PANEL_USER or None,
            "catalog": ALL_PERMS, "presets": ROLE_PERMS}


@router.post("/api/v1/admins")
def create_admin(body: AdminIn, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "admins.manage")
    if body.role not in config.ROLE_RANK:
        raise HTTPException(status_code=422, detail="Unknown role.")
    if not re.fullmatch(r"[A-Za-z0-9_.-]{3,32}", body.username):
        raise HTTPException(status_code=422, detail="Username must be 3-32 chars: letters, digits, _ . -")
    if len(body.password) < 10:
        raise HTTPException(status_code=422, detail="Password must be at least 10 characters.")
    if body.quota_gb < 0 or body.quota_gb > 1000000:
        raise HTTPException(status_code=422, detail="Invalid volume quota.")
    perms = _clean_perms(body.permissions)
    _check_ceilings(username, body.role, perms)
    try:
        with db() as conn:
            conn.execute(
                "INSERT INTO admins(username, pw_hash, role, created_at, permissions, quota_gb) VALUES(?,?,?,?,?,?)",
                (body.username, hash_password(body.password), body.role, utc_now(),
                 _json.dumps(perms) if perms is not None else None, float(body.quota_gb)))
            row = conn.execute("SELECT * FROM admins WHERE username=?", (body.username,)).fetchone()
    except sqlite3.IntegrityError:
        raise HTTPException(status_code=409, detail="Username already exists.")
    audit(username, "admin.create", body.username, body.role, _ip(request))
    return {"ok": True, "admin": _admin_view(row)}


@router.put("/api/v1/admins/{target}")
def update_admin(target: str, body: AdminUpdateIn, request: Request,
                 username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "admins.manage")
    if target == username:
        raise HTTPException(status_code=422, detail="Edit your own account from My Account.")
    with db() as conn:
        row = conn.execute("SELECT * FROM admins WHERE username=?", (target,)).fetchone()
    if not row:
        raise HTTPException(status_code=409, detail="This account is managed by the server environment and cannot be edited here.")
    new_role = body.role if body.role is not None else row["role"]
    if new_role not in config.ROLE_RANK:
        raise HTTPException(status_code=422, detail="Unknown role.")
    perms = _clean_perms(body.permissions) if body.permissions is not None else None
    _check_ceilings(username, new_role, perms)
    if row["role"] == "super_admin" and (new_role != "super_admin" or body.disabled is True) \
            and not _other_super_exists(target):
        raise HTTPException(status_code=422, detail="حداقل یک مدیر ارشد فعال باید بماند — At least one active super admin must remain.")
    if body.password and len(body.password) < 10:
        raise HTTPException(status_code=422, detail="Password must be at least 10 characters.")
    if body.quota_gb is not None and (body.quota_gb < 0 or body.quota_gb > 1000000):
        raise HTTPException(status_code=422, detail="Invalid volume quota.")
    sets: list[str] = []
    args: list[Any] = []
    if body.role is not None:
        sets.append("role=?")
        args.append(new_role)
    if body.quota_gb is not None:
        sets.append("quota_gb=?")
        args.append(float(body.quota_gb))
    if body.disabled is not None:
        sets.append("disabled=?")
        args.append(1 if body.disabled else 0)
    if body.permissions is not None:
        sets.append("permissions=?")
        args.append(_json.dumps(perms))
    if body.password:
        sets.append("pw_hash=?")
        args.append(hash_password(body.password))
    if sets:
        with db() as conn:
            conn.execute(f"UPDATE admins SET {', '.join(sets)} WHERE username=?", (*args, target))
            row = conn.execute("SELECT * FROM admins WHERE username=?", (target,)).fetchone()
    if body.password or body.disabled is True:
        _bump_session_epoch(target)
    audit(username, "admin.update", target, new_role, _ip(request))
    return {"ok": True, "admin": _admin_view(row)}


@router.delete("/api/v1/admins/{target}")
def delete_admin(target: str, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "admins.manage")
    if target == username:
        raise HTTPException(status_code=422, detail="You cannot delete your own account.")
    _row = get_admin(target)
    if _row and _row["role"] == "super_admin" and not _other_super_exists(target):
        raise HTTPException(status_code=422, detail="حداقل یک مدیر ارشد فعال باید بماند — At least one active super admin must remain.")
    with db() as conn:
        cur = conn.execute("DELETE FROM admins WHERE username=?", (target,))
    audit(username, "admin.delete", target, "ok" if cur.rowcount else "not_found", _ip(request))
    return {"ok": bool(cur.rowcount)}

@router.get("/api/v1/admins/me")
def admins_me(username: str = Depends(require_auth)) -> dict[str, Any]:
    with db() as conn:
        row = conn.execute("SELECT * FROM admins WHERE username=?",
                           (username,)).fetchone()
    if not row:
        # bootstrap account from the server environment (no DB row yet):
        # it is the installer admin; credential changes for it live in the
        # terminal menu, so the change endpoints answer 409 below.
        return {"username": username, "role": "super_admin", "managed": False,
                "permissions": sorted(ALL_PERMS), "quota_gb": 0, "allocated_gb": allocated_gb(username)}
    _v = _admin_view(row)
    return {"username": row["username"], "role": row["role"], "managed": True,
            "permissions": _v["permissions"], "quota_gb": _v["quota_gb"],
            "allocated_gb": _v["allocated_gb"], "disabled": _v["disabled"]}


@router.put("/api/v1/admins/me/username")
def change_my_username(body: MeUsernameIn, request: Request,
                       username: str = Depends(require_auth)) -> dict[str, Any]:
    if not verify_admin(username, body.current_password):
        raise HTTPException(status_code=403, detail="Current password is incorrect.")
    new = body.username.strip()
    if not re.fullmatch(r"[A-Za-z0-9_.-]{3,32}", new):
        raise HTTPException(status_code=422,
                            detail="Username must be 3-32 chars: letters, digits, _ . -")
    if new == username:
        return {"ok": True, "username": new, "relogin": False}
    try:
        with db() as conn:
            cur = conn.execute("UPDATE admins SET username=? WHERE username=?", (new, username))
            if not cur.rowcount:
                raise HTTPException(status_code=409, detail="This account is managed by the server environment; change it from the terminal (MTProxy menu).")
    except sqlite3.IntegrityError:
        raise HTTPException(status_code=409, detail="Username already exists.")
    audit(username, "admin.username_change", new, "ok", _ip(request))
    # the session token carries the old username -> the client must sign in again
    return {"ok": True, "username": new, "relogin": True}


@router.put("/api/v1/admins/me/password")
def change_my_password(body: MePasswordIn, request: Request,
                       username: str = Depends(require_auth)) -> dict[str, Any]:
    if not verify_admin(username, body.current_password):
        raise HTTPException(status_code=403, detail="Current password is incorrect.")
    if len(body.new_password) < 10:
        raise HTTPException(status_code=422, detail="Password must be at least 10 characters.")
    if body.new_password == body.current_password:
        raise HTTPException(status_code=422, detail="New password must differ from the current one.")
    with db() as conn:
        cur = conn.execute("UPDATE admins SET pw_hash=? WHERE username=?",
                           (hash_password(body.new_password), username))
        if not cur.rowcount:
            raise HTTPException(status_code=409, detail="This account is managed by the server environment; change it from the terminal (MTProxy menu).")
    audit(username, "admin.password_change", username, "ok", _ip(request))
    _bump_session_epoch(username)
    return {"ok": True, "relogin": True}



@router.post("/api/v1/admins/me/revoke-sessions")
def revoke_my_sessions(request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    _bump_session_epoch(username)
    audit(username, "admin.sessions_revoke", username, "ok", _ip(request))
    return {"ok": True, "detail": "All sessions for this account were revoked; sign in again."}


@router.get("/api/v1/admins/me/tokens")
def list_my_tokens(username: str = Depends(require_auth)) -> dict[str, Any]:
    return {"tokens": list_api_tokens(username)}


@router.post("/api/v1/admins/me/tokens")
def create_my_token(body: TokenIn, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    if not get_admin(username):
        raise HTTPException(status_code=409, detail="API tokens need a panel-managed account (not the environment bootstrap account).")
    name = (body.name or "").strip()
    if not (1 <= len(name) <= 40) or any(ord(c) < 32 for c in name):
        raise HTTPException(status_code=422, detail="Token name must be 1-40 characters.")
    tid, value = create_api_token(username, name)
    audit(username, "token.create", name, "ok", _ip(request))
    return {"id": tid, "name": name, "token": value}


@router.delete("/api/v1/admins/me/tokens/{token_id}")
def revoke_my_token(token_id: int, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    if not revoke_api_token(username, token_id):
        raise HTTPException(status_code=404, detail="Token not found.")
    audit(username, "token.revoke", str(token_id), "ok", _ip(request))
    return {"ok": True}


@router.post("/api/v1/admins/{target}/revoke-sessions")
def revoke_admin_sessions(target: str, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "admins.manage")
    _bump_session_epoch(target)
    audit(username, "admin.sessions_revoke", target, "ok", _ip(request))
    return {"ok": True}
