from __future__ import annotations

import hashlib
import io
import json
import os
import sqlite3
import zipfile
from datetime import datetime, timezone
from typing import Any
from . import config
from .db import _enc_key, audit, db, get_setting
from .utils import utc_now


def _backup_dir() -> str:
    d = os.path.join(os.path.dirname(config.DB_PATH) or ".", "backups")
    os.makedirs(d, exist_ok=True)
    return d


def _make_backup(actor: str, ip: str = "", auto: bool = False) -> dict[str, Any]:
    name = "mtproxy-backup-" + ("auto-" if auto else "") + datetime.now(timezone.utc).strftime("%Y%m%d-%H%M%S") + ".zip"
    path = os.path.join(_backup_dir(), name)
    with db() as conn:
        snap = os.path.join(_backup_dir(), ".snap.db")
        dest = sqlite3.connect(snap)
        conn.backup(dest)
        dest.close()
    manifest = {"app": config.APP_NAME, "version": config.APP_VERSION, "created_at": utc_now(),
                "contains": ["panel.db (admins, subscriptions, settings, audit, samples)"],
                "warning": "Contains proxy secrets and settings. Keep this file private (0600 storage)."}
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        zf.write(snap, "panel.db")
        zf.writestr("manifest.json", json.dumps(manifest, indent=2))
    os.remove(snap)
    os.chmod(path, 0o600)
    encrypted = False
    if get_setting("backup_encrypt", "0") == "1":
        from cryptography.fernet import Fernet
        enc_path = path + ".enc"
        with open(enc_path, "wb") as fh:
            fh.write(Fernet(_enc_key()).encrypt(open(path, "rb").read()))
        os.chmod(enc_path, 0o600)
        os.remove(path)
        name, path, encrypted = name + ".enc", enc_path, True
    digest = hashlib.sha256(open(path, "rb").read()).hexdigest()
    audit(actor, "backup.create", name, digest[:12], ip)
    return {"ok": True, "name": name, "sha256": digest, "size": os.path.getsize(path), "encrypted": encrypted}
