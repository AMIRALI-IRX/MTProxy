from __future__ import annotations

from fastapi import APIRouter, Depends, Request
from fastapi.responses import HTMLResponse, RedirectResponse
from fastapi.security import HTTPBasicCredentials
from typing import Any
from .. import config
from ..db import audit
import shutil
import time
from urllib.parse import parse_qs
from ..db import db
from ..utils import utc_now
from ..engines import run_docker
from ..security import (_cookie_secure, authenticated_user, login_failed, login_locked, login_succeeded, security, session_token, verify_admin)
from ..ui import DASHBOARD_HTML, LOGIN_HTML

router = APIRouter()


async def security_headers(request: Request, call_next):
    response = await call_next(request)
    response.headers["X-Content-Type-Options"] = "nosniff"
    response.headers["X-Frame-Options"] = "DENY"
    response.headers["Referrer-Policy"] = "no-referrer"
    response.headers["Cache-Control"] = "no-store"
    response.headers["Content-Security-Policy"] = "default-src 'self' 'unsafe-inline'; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'"
    return response


@router.get("/health")
def health() -> dict[str, Any]:
    return {"ok": True, "service": config.APP_NAME, "version": config.APP_VERSION, "timestamp": utc_now()}


@router.get("/ready")
def readiness() -> dict[str, Any]:
    configured = bool(config.PANEL_USER and config.PANEL_PASSWORD)
    docker_available = bool(shutil.which("docker"))
    return {"ok": configured and docker_available, "credentials_configured": configured, "docker_cli_available": docker_available, "timestamp": utc_now()}


@router.get("/login", response_class=HTMLResponse)
def login_page(request: Request) -> HTMLResponse:
    if authenticated_user(request):
        return RedirectResponse("/", status_code=303)
    return HTMLResponse(LOGIN_HTML)


@router.post("/login", response_class=HTMLResponse, response_model=None)
async def login(request: Request) -> HTMLResponse | RedirectResponse:
    form = parse_qs((await request.body()).decode("utf-8"), keep_blank_values=True)
    username = form.get("username", [""])[0]
    password = form.get("password", [""])[0]
    ip = request.client.host if request.client else ""
    lang = form.get("lang", ["fa"])[0]
    if login_locked(username, ip):
        audit(username, "login.locked", "", "denied", ip)
        msg = "تلاش‌های ناموفق زیادی ثبت شد. ۱۵ دقیقه دیگر تلاش کنید." if lang == "fa" else "Too many failed attempts. Try again in 15 minutes."
        return HTMLResponse(LOGIN_HTML.replace("<!--ERROR-->", f'<div class="error">{msg}</div>'), status_code=429)
    if not verify_admin(username, password):
        login_failed(username, ip)
        audit(username, "login.failed", "", "denied", ip)
        msg = "نام کاربری یا رمز عبور اشتباه است." if lang == "fa" else "Invalid username or password."
        return HTMLResponse(LOGIN_HTML.replace("<!--ERROR-->", f'<div class="error">{msg}</div>'), status_code=401)
    login_succeeded(username, ip)
    try:
        with db() as conn:
            conn.execute("UPDATE admins SET last_login=? WHERE username=?", (utc_now(), username))
    except Exception:
        pass
    audit(username, "login.success", "", "ok", ip)
    response = RedirectResponse("/", status_code=303)
    response.set_cookie(config.SESSION_COOKIE, session_token(username, int(time.time()) + config.SESSION_TTL), max_age=config.SESSION_TTL, httponly=True, samesite="lax", secure=_cookie_secure(request), path="/")
    return response


@router.get("/logout")
def logout() -> RedirectResponse:
    response = RedirectResponse("/login", status_code=303)
    response.delete_cookie(config.SESSION_COOKIE, path="/")
    return response


@router.get("/", response_class=HTMLResponse)
def dashboard(request: Request, credentials: HTTPBasicCredentials | None = Depends(security)) -> HTMLResponse:
    if not authenticated_user(request, credentials):
        return HTMLResponse(LOGIN_HTML, status_code=200)
    return HTMLResponse(DASHBOARD_HTML)
