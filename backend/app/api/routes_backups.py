from __future__ import annotations

import hashlib
import io
import os
import re
import zipfile
from fastapi import APIRouter, Depends, HTTPException, Request
from fastapi.responses import FileResponse
from typing import Any
from .. import backups, config, notify
from ..db import audit
from ..db import _enc_key
from ..security import _ip
from ..security import require_auth, require_perm, require_role
from ..utils import utc_now

router = APIRouter()


@router.post("/api/v1/backups")
def create_backup(request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "backups.manage")
    _res = backups._make_backup(username, _ip(request))
    if _res.get("ok"):
        notify._notify(f"💾 بکاپ جدید ساخته شد: {_res.get('name', '')}")
    return _res


@router.get("/api/v1/backups")
def list_backups(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "backups.manage")
    out = []
    for fn in sorted(os.listdir(backups._backup_dir())):
        if fn.endswith(".zip") or fn.endswith(".zip.enc"):
            fp = os.path.join(backups._backup_dir(), fn)
            out.append({"name": fn, "size": os.path.getsize(fp), "encrypted": fn.endswith(".enc"),
                        "sha256": hashlib.sha256(open(fp, "rb").read()).hexdigest()})
    return {"backups": out}


@router.delete("/api/v1/backups/{name}")
def delete_backup(name: str, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "backups.manage")
    if not re.fullmatch(r"mtproxy-backup-(auto-)?[0-9\-]+\.zip(\.enc)?", name):
        raise HTTPException(status_code=404, detail="Backup not found.")
    fp = os.path.join(backups._backup_dir(), name)
    if not os.path.exists(fp):
        raise HTTPException(status_code=404, detail="Backup not found.")
    os.remove(fp)
    audit(username, "backup.delete", name, "ok", _ip(request))
    return {"ok": True}


@router.get("/api/v1/backups/{name}/download")
def download_backup(name: str, username: str = Depends(require_auth)):
    require_perm(username, "backups.manage")
    if not re.fullmatch(r"mtproxy-backup-(auto-)?[0-9\-]+\.zip(\.enc)?", name):
        raise HTTPException(status_code=404, detail="Backup not found.")
    fp = os.path.join(backups._backup_dir(), name)
    if not os.path.exists(fp):
        raise HTTPException(status_code=404, detail="Backup not found.")
    return FileResponse(fp, filename=name, media_type="application/octet-stream" if name.endswith(".enc") else "application/zip")


@router.post("/api/v1/backups/{name}/restore")
def restore_backup(name: str, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "backups.manage")
    require_role(username, "super_admin")
    if not re.fullmatch(r"mtproxy-backup-(auto-)?[0-9\-]+\.zip(\.enc)?", name):
        raise HTTPException(status_code=404, detail="Backup not found.")
    fp = os.path.join(backups._backup_dir(), name)
    if not os.path.exists(fp):
        raise HTTPException(status_code=404, detail="Backup not found.")
    safety = create_backup(request, username)
    raw = open(fp, "rb").read()
    if name.endswith(".enc"):
        from cryptography.fernet import Fernet
        raw = Fernet(_enc_key()).decrypt(raw)
    with zipfile.ZipFile(io.BytesIO(raw)) as zf:
        if "panel.db" not in zf.namelist():
            raise HTTPException(status_code=422, detail="Backup has no panel.db.")
        data = zf.read("panel.db")
    tmp = config.DB_PATH + ".restore"
    with open(tmp, "wb") as fh:
        fh.write(data)
    os.replace(tmp, config.DB_PATH)
    audit(username, "backup.restore", name, "restart_required", _ip(request))
    return {"ok": True, "safety_backup": safety["name"], "restart_required": True,
            "detail": "Database restored. Restart the panel container to apply."}
