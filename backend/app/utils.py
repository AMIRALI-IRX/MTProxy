from __future__ import annotations

import os
import re
from datetime import UTC, datetime

from . import config


def utc_now() -> str:
    return datetime.now(UTC).isoformat()


def redact(value: str) -> str:
    """Remove configured secrets and common credential-shaped values from output."""
    candidates = [config.PANEL_PASSWORD, os.getenv("TELEGRAM_BOT_TOKEN", "")]
    candidates += [part.strip() for part in config.PROXY_SECRET.split(",")]
    for secret in candidates:
        if secret and len(secret) >= 4:
            value = value.replace(secret, "[REDACTED]")
    return re.sub(r"(?i)(password|token|secret|api[_-]?key)(\s*[=:]\s*)[^\s,;]+", r"\1\2[REDACTED]", value)
