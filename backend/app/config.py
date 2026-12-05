from __future__ import annotations

import os
import tempfile


APP_NAME = "MTProxy"
APP_VERSION = "0.0.1"
CONTAINER = os.getenv("MTPROXY_CONTAINER", "mtproxy-pro")
PANEL_USER = os.getenv("PANEL_USERNAME", "")
PANEL_PASSWORD = os.getenv("PANEL_PASSWORD", "")
PROXY_SECRET = os.getenv("MTPROXY_SECRET", "")
PUBLIC_HOST = os.getenv("PUBLIC_HOST", "")
PROXY_PORT = os.getenv("MTPROXY_PORT", "443")
# Edge mode (0.4.0): an SNI router owns the public default port and
# forwards by ClientHello — the academy's domain to the website, any
# other SNI to FakeTLS, no SNI to the official engine. The default
# groups then bind internal host ports; links, the create form and
# connection tests keep using PROXY_PORT, which is what clients dial.
EDGE_ENABLED = os.getenv("MTPROXY_EDGE", "0") == "1"
EDGE_OFFICIAL_PORT = int(os.getenv("MTPROXY_EDGE_OFFICIAL_PORT", "18443"))
EDGE_TELEMT_PORT = int(os.getenv("MTPROXY_EDGE_TELEMT_PORT", "18444"))
TELEMT_IMAGE = os.getenv("TELEMT_IMAGE", "ghcr.io/telemt/telemt:latest")
TELEMT_HOST_DIR = os.getenv("TELEMT_HOST_DIR", "/var/lib/mtproxy-pro/telemt")
TLS_DOMAIN_POOL = ["google.com", "apple.com", "microsoft.com", "wikipedia.org", "github.com", "cloudflare.com", "amazon.com", "ebay.com", "mozilla.org", "docker.com"]
PROXY_TAG = os.getenv("MTPROXY_TAG", "")
SESSION_COOKIE = "mtproxy_session"
SESSION_TTL = 12 * 60 * 60


def _default_db_path() -> str:
    env = os.getenv("PANEL_DB", "")
    if env:
        return env
    if os.path.isdir("/data"):
        return "/data/panel.db"
    return os.path.join(tempfile.gettempdir(), "mtproxy-panel.db")

DB_PATH = _default_db_path()
ROLE_RANK = {"read_only": 0, "operator": 1, "admin": 2, "super_admin": 3}
