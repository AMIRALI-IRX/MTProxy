"""MTProxy panel — application assembly.

The implementation lives in focused modules:
  config.py     environment + constants
  db.py         SQLite connection, schema, settings, encrypted secret store
  security.py   password hashing, login lockout, signed sessions, RBAC
  engines.py    Docker lifecycle + both proxy engines (official, telemt)
  notify.py     Telegram bot notifications
  monitoring.py host/container metrics + sampler thread
  backups.py    backup creation (plain or Fernet-encrypted)
  schemas.py    request models
  api/          HTTP routes, one module per area
  ui/           the panel's HTML/CSS/JS assets (assembled by ui.py)

This module only wires everything together and re-exports the public
surface for the CLI, the test suite and operational scripts.
"""
from __future__ import annotations

import threading

from fastapi import FastAPI

from . import config
from .api import (routes_admins, routes_backups, routes_pages, routes_platform,
                  routes_proxy, routes_subscriptions, routes_system)
from .backups import _backup_dir, _make_backup
from .config import (APP_NAME, APP_VERSION, CONTAINER, DB_PATH, PANEL_PASSWORD,
                     PANEL_USER, PROXY_PORT, PROXY_SECRET, PUBLIC_HOST, ROLE_RANK,
                     SESSION_COOKIE, SESSION_TTL, TELEMT_HOST_DIR, TELEMT_IMAGE,
                     TLS_DOMAIN_POOL, _default_db_path)
from .db import (_enc_key, audit, db, get_setting, init_db, public_host,
                 secret_store_get, secret_store_put, set_setting)
from .engines import (active_groups, active_secrets, apply_proxy_config, proxy_secrets, test_proxy_connection,
                      container_for, current_tag, parse_size, run_docker,
                      sub_engine, sub_port, sub_tls_domain, subscription_view,
                      telemt_config, telemt_name)
from .monitoring import (_sampler_loop, _sysinfo, _traffic_view, build_proxy_links,
                         host_metrics, main_port_secrets, sample_once)
from .notify import _bot_responder_loop, _expiry_alerts, _notify, _tg_api, send_telegram
from .schemas import (ActionResult, AdminIn, MePasswordIn, MeUsernameIn,
                      SettingsIn, SubscriptionIn)
from .security import (_bump_session_epoch, _cookie_secure, _session_epoch, api_token_user,
                       create_api_token, list_api_tokens, revoke_api_token,
                       authenticated_user, get_admin, hash_password, login_failed,
                       login_locked, login_succeeded, require_auth, require_role,
                       role_of, security, session_token, session_user, verify_admin,
                       verify_password)
from .ui import DASHBOARD_HTML, LOGIN_HTML
from .utils import redact, utc_now

app = FastAPI(title=APP_NAME, version=APP_VERSION, docs_url=None, redoc_url=None, openapi_url=None)

# The panel ships as one inlined HTML document (~280 KB of CSS/JS);
# gzip cuts that to a fraction on mobile connections (0.3.7).
from starlette.middleware.gzip import GZipMiddleware

app.add_middleware(GZipMiddleware, minimum_size=1024)
app.middleware("http")(routes_pages.security_headers)
for _mod in (routes_pages, routes_proxy, routes_admins, routes_subscriptions,
             routes_platform, routes_backups, routes_system):
    app.include_router(_mod.router)

init_db()
threading.Thread(target=_sampler_loop, daemon=True).start()
threading.Thread(target=_bot_responder_loop, daemon=True).start()
