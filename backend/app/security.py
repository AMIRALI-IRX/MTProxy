from __future__ import annotations

import base64
import hashlib
import hmac
import time
from fastapi import Depends, HTTPException, Request
from fastapi.security import HTTPBasic, HTTPBasicCredentials
from . import config
from .db import audit, db
import base64 as _b64
import secrets as _secrets
from .db import get_setting, set_setting
from .utils import utc_now
from typing import Any

security = HTTPBasic(auto_error=False)


_login_fails: dict[str, list[float]] = {}
try:
    from argon2 import PasswordHasher as _ArgonHasher
    _ph = _ArgonHasher()
except Exception:  # pragma: no cover - fallback when argon2-cffi is unavailable
    _ph = None



def hash_password(password: str) -> str:
    if _ph is not None:
        return _ph.hash(password)
    salt = _secrets.token_bytes(16)
    dk = hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 200_000)
    return "pbkdf2$" + _b64.b64encode(salt).decode() + "$" + _b64.b64encode(dk).decode()


def verify_password(stored: str, password: str) -> bool:
    try:
        if stored.startswith("pbkdf2$"):
            _, salt_b64, dk_b64 = stored.split("$", 2)
            dk = hashlib.pbkdf2_hmac("sha256", password.encode(), _b64.b64decode(salt_b64), 200_000)
            return hmac.compare_digest(_b64.b64encode(dk).decode(), dk_b64)
        if _ph is not None:
            return bool(_ph.verify(stored, password))
    except Exception:
        return False
    return False


def get_admin(username: str):
    try:
        with db() as conn:
            return conn.execute("SELECT * FROM admins WHERE username=?", (username,)).fetchone()
    except Exception:
        return None


def role_of(username: str) -> str:
    row = get_admin(username)
    if row:
        return row["role"]
    if config.PANEL_USER and hmac.compare_digest(username, config.PANEL_USER):
        return "super_admin"
    return "read_only"


def require_role(username: str, min_role: str) -> None:
    if config.ROLE_RANK.get(role_of(username), 0) < config.ROLE_RANK[min_role]:
        raise HTTPException(status_code=403, detail=f"Requires role {min_role} or higher.")


ALL_PERMS = ["proxies.view", "proxies.manage", "traffic.view", "monitoring.view",
             "sponsored.manage", "settings.manage", "backups.manage", "audit.view",
             "admins.manage"]
ROLE_PERMS: dict[str, list[str]] = {
    "super_admin": list(ALL_PERMS),
    "admin": [p for p in ALL_PERMS if p != "admins.manage"],
    "operator": ["proxies.view", "proxies.manage", "traffic.view", "monitoring.view"],
    "read_only": ["proxies.view", "traffic.view", "monitoring.view"],
}


def perms_of(username: str) -> set[str]:
    """Effective permissions: super_admin always has all; a stored custom
    list wins; otherwise the role preset applies."""
    role = role_of(username)
    if role == "super_admin":
        return set(ALL_PERMS)
    row = get_admin(username)
    if row is not None:
        try:
            raw = row["permissions"]
        except (IndexError, KeyError):
            raw = None
        if raw:
            try:
                import json as _json
                stored = _json.loads(raw)
                if isinstance(stored, list):
                    return {p for p in stored if p in ALL_PERMS}
            except Exception:
                pass
    return set(ROLE_PERMS.get(role, ROLE_PERMS["read_only"]))


def has_perm(username: str, perm: str) -> bool:
    return perm in perms_of(username)


def require_perm(username: str, perm: str) -> None:
    if not has_perm(username, perm):
        raise HTTPException(status_code=403,
                            detail="دسترسی کافی ندارید — This account lacks the required permission (" + perm + ").")


def is_disabled(username: str) -> bool:
    row = get_admin(username)
    if row is None:
        return False
    try:
        return bool(row["disabled"])
    except (IndexError, KeyError):
        return False


def login_locked(username: str, ip: str) -> bool:
    """Persistent (SQLite) lockout: survives panel restarts."""
    now = time.time()
    with db() as conn:
        conn.execute("DELETE FROM login_fails WHERE ts < ?", (now - 900,))
        row = conn.execute("SELECT COUNT(*) AS c FROM login_fails WHERE username=? AND ip=? AND ts>=?",
                           (username, ip, now - 900)).fetchone()
    return bool(row and row["c"] >= 5)


def login_failed(username: str, ip: str) -> None:
    with db() as conn:
        conn.execute("INSERT INTO login_fails(username, ip, ts) VALUES(?,?,?)", (username, ip, time.time()))


def login_succeeded(username: str, ip: str) -> None:
    with db() as conn:
        conn.execute("DELETE FROM login_fails WHERE username=? AND ip=?", (username, ip))


def verify_admin(username: str, password: str) -> bool:
    """DB admins first (Argon2id/pbkdf2), then the bootstrap env admin."""
    row = get_admin(username)
    if row:
        if is_disabled(username):
            return False
        return verify_password(row["pw_hash"], password)
    if config.PANEL_USER and config.PANEL_PASSWORD:
        return (hmac.compare_digest(username.encode(), config.PANEL_USER.encode())
                and hmac.compare_digest(password.encode(), config.PANEL_PASSWORD.encode()))
    return False


def _session_epoch(username: str) -> int:
    try:
        return int(get_setting(f"epoch:{username}", "0") or 0)
    except (TypeError, ValueError):
        return 0


def _bump_session_epoch(username: str) -> int:
    new = _session_epoch(username) + 1
    set_setting(f"epoch:{username}", str(new))
    return new


def _cookie_secure(request: Request) -> bool:
    proto = (request.headers.get("x-forwarded-proto") or "").split(",")[0].strip()
    return request.url.scheme == "https" or proto == "https"


def session_token(username: str, expires: int) -> str:
    payload = f"{username}|{expires}|{_session_epoch(username)}".encode()
    signature = hmac.new(config.PANEL_PASSWORD.encode(), payload, "sha256").hexdigest().encode()
    return base64.urlsafe_b64encode(payload).decode().rstrip("=") + "." + signature.decode()


def session_user(token: str | None) -> str | None:
    if not token or "." not in token or not config.PANEL_PASSWORD:
        return None
    encoded, signature = token.rsplit(".", 1)
    try:
        padded = encoded + "=" * (-len(encoded) % 4)
        payload = base64.urlsafe_b64decode(padded.encode())
        _parts = payload.decode().rsplit("|", 2)
        if len(_parts) == 3:
            username, raw_expires, raw_epoch = _parts
            epoch = int(raw_epoch)
        else:
            username, raw_expires = payload.decode().rsplit("|", 1)
            epoch = 0
        expires = int(raw_expires)
    except (ValueError, UnicodeDecodeError, base64.binascii.Error):
        return None
    expected = hmac.new(config.PANEL_PASSWORD.encode(), payload, "sha256").hexdigest()
    if expires < int(time.time()) or not hmac.compare_digest(signature, expected):
        return None
    if epoch != _session_epoch(username):
        return None
    if is_disabled(username):
        return None
    if config.PANEL_USER and hmac.compare_digest(username, config.PANEL_USER):
        return username
    return username if get_admin(username) else None


def _token_hash(value: str) -> str:
    return hashlib.sha256(value.encode()).hexdigest()


def create_api_token(username: str, name: str) -> tuple[int, str]:
    value = "mtp_" + _secrets.token_hex(24)
    with db() as conn:
        cur = conn.execute(
            "INSERT INTO api_tokens(username, name, token_hash, created_at) VALUES(?,?,?,?)",
            (username, name, _token_hash(value), utc_now()))
        return int(cur.lastrowid), value


def list_api_tokens(username: str) -> list[dict[str, Any]]:
    with db() as conn:
        rows = conn.execute(
            "SELECT id, name, created_at, last_used_at, revoked FROM api_tokens "
            "WHERE username=? ORDER BY id DESC", (username,)).fetchall()
    return [{"id": r["id"], "name": r["name"], "created_at": r["created_at"],
             "last_used_at": r["last_used_at"] or "", "revoked": bool(r["revoked"])} for r in rows]


def revoke_api_token(username: str, token_id: int) -> bool:
    with db() as conn:
        cur = conn.execute(
            "UPDATE api_tokens SET revoked=1 WHERE id=? AND username=? AND revoked=0",
            (token_id, username))
        return cur.rowcount > 0


def api_token_user(request: Request) -> str | None:
    auth = request.headers.get("authorization") or ""
    if not auth.lower().startswith("bearer "):
        return None
    value = auth[7:].strip()
    if not value.startswith("mtp_"):
        return None
    try:
        with db() as conn:
            row = conn.execute(
                "SELECT id, username, last_used_at FROM api_tokens "
                "WHERE token_hash=? AND revoked=0", (_token_hash(value),)).fetchone()
            if not row or not get_admin(row["username"]) or is_disabled(row["username"]):
                return None
            if not (row["last_used_at"] or "").startswith(utc_now()[:16]):
                conn.execute("UPDATE api_tokens SET last_used_at=? WHERE id=?",
                             (utc_now(), row["id"]))
            return str(row["username"])
    except Exception:
        return None


def authenticated_user(request: Request, credentials: HTTPBasicCredentials | None = None) -> str | None:
    bearer = api_token_user(request)
    if bearer:
        return bearer
    user = session_user(request.cookies.get(config.SESSION_COOKIE))
    if user:
        return user
    if credentials and credentials.username and verify_admin(credentials.username, credentials.password):
        return credentials.username
    return None


def require_auth(request: Request, credentials: HTTPBasicCredentials | None = Depends(security)) -> str:
    if not config.PANEL_USER or not config.PANEL_PASSWORD or credentials is None:
        user = authenticated_user(request)
    else:
        user = authenticated_user(request, credentials)
    if not user:
        raise HTTPException(status_code=401, detail="Authentication is required.")
    return user


def _ip(request: Request) -> str:
    return request.client.host if request.client else ""
