from __future__ import annotations

import os

_DIR = os.path.join(os.path.dirname(__file__), "ui")


def _read(name: str) -> str:
    with open(os.path.join(_DIR, name), encoding="utf-8") as fh:
        return fh.read()


LOGIN_HTML = _read("login.html")
_DASH = _read("dashboard.html")
_CSS = _read("dashboard.css")
_JS = _read("dashboard.js")
# The served document is assembled from the separate asset files, so the
# page stays a single self-contained document (no extra requests).
DASHBOARD_HTML = (_DASH.replace('<link rel="stylesheet" href="/static/dashboard.css">',
                                "<style>" + _CSS + "</style>")
                  .replace('<script src="/static/dashboard.js"></script>',
                           "<script>" + _JS + "</script>"))
