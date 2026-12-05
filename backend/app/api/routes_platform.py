from __future__ import annotations

import csv
import io
import json
import re
from fastapi import APIRouter, Depends, HTTPException, Request
from fastapi.responses import PlainTextResponse
from typing import Any
from .. import config, engines, notify
from ..db import audit, db, get_setting, public_host, secret_store_put, set_setting
from ..db import secret_store_get
from ..security import _ip
from ..engines import apply_proxy_config, current_tag
from ..monitoring import main_port_secrets
from ..schemas import SettingsIn
from ..security import require_auth, require_perm, require_role
from ..utils import utc_now

router = APIRouter()


@router.get("/api/v1/sponsored")
def sponsored_info(lang: str = "en", username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "sponsored.manage")
    host = public_host()
    secs = main_port_secrets()
    steps_fa = [
                "تلگرام را باز کنید و به ‎@MTProxyBot پیام بدهید.",
                "دستور ‎/newproxy را بفرستید و وقتی بات خواست، آدرس این سرور، پورت و سکرت اشتراکی را که می‌خواهید ثبت کنید وارد کنید.",
                "بات برای همان پروکسی یک تگ (TAG) می‌دهد. آن را همین‌جا در فیلد تگ وارد و ذخیره کنید — پنل کانتینر MTProxy را با همان تگ بازسازی می‌کند.",
                "بعد از آن تلگرام ممکن است کانال تبلیغاتی شما را به کاربران این پروکسی نشان دهد. تگ ساختگی هیچ اثری ندارد؛ فقط تگی که بات صادر کرده کار می‌کند.",
                "دامنه به‌جای آی‌پی: برای دامنه (یا زیردامنه) خود یک رکورد A بسازید که به آی‌پی این سرور اشاره کند، بعد در بخش تنظیمات، «هاست عمومی» را همان دامنه بگذارید — لینک‌های تلگرام با دامنه ساخته می‌شوند (t.me/proxy?server=YOUR_DOMAIN&port=...&secret=<redacted> و کلاینت‌ها آن را به همین سرور وصل می‌کنند؛ روی خود پروکسی تغییری لازم نیست."]
    return {"tag_configured": bool(current_tag()), "server": host, "port": config.PROXY_PORT,
            "steps": steps_fa if lang == "fa" else [
                "Open Telegram and message @MTProxyBot.",
                "Send /newproxy and enter this server address, port and the secret of the subscription you want to register when the bot asks.",
                "The bot returns a TAG for that exact proxy. Paste it in the TAG field on this page and save — the panel recreates the MTProxy container with TAG set.",
                "Telegram then may show your promoted channel to users of this proxy. A self-invented TAG does nothing; only the bot-issued TAG works.",
                "Domain instead of IP: point a DNS A record for your domain (or subdomain) to this server's IP, then set Public host in Settings to that domain — Telegram links will use the domain (t.me/proxy?server=YOUR_DOMAIN&port=...&secret=...) and clients resolve it to this server. No proxy-side change is needed."],
            "registration_server": host, "registration_port": config.PROXY_PORT,
            "first_secret_hint": (secs[0][:6] + "…") if secs else None}


@router.get("/api/v1/host/history")
def host_history(limit: int = 120, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "traffic.view")
    limit = max(1, min(limit, 2000))
    with db() as conn:
        rows = conn.execute("SELECT ts, host_cpu, host_mem FROM samples WHERE host_cpu IS NOT NULL OR host_mem IS NOT NULL ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    return {"samples": [dict(r) for r in reversed(rows)]}


@router.get("/api/v1/traffic/history")
def traffic_history(limit: int = 200, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "traffic.view")
    limit = max(1, min(limit, 2000))
    with db() as conn:
        rows = conn.execute("SELECT ts, running, cpu, mem, net_in, net_out FROM samples ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    return {"samples": [dict(r) for r in reversed(rows)], "source": "docker stats NetIO of the MTProxy container (per-instance, cumulative bytes)"}


@router.get("/api/v1/traffic/export.csv")
def traffic_export(username: str = Depends(require_auth)) -> PlainTextResponse:
    require_perm(username, "traffic.view")
    with db() as conn:
        rows = conn.execute("SELECT ts, running, cpu, mem, net_in, net_out FROM samples ORDER BY id").fetchall()
    buf = io.StringIO()
    w = csv.writer(buf)
    w.writerow(["timestamp", "running", "cpu", "memory", "net_in_bytes", "net_out_bytes"])
    for r in rows:
        w.writerow([r["ts"], r["running"], r["cpu"], r["mem"], r["net_in"], r["net_out"]])
    return PlainTextResponse(buf.getvalue(), media_type="text/csv",
                             headers={"Content-Disposition": "attachment; filename=mtproxy-traffic.csv"})


@router.get("/api/v1/ports")
def ports_info(check: int | None = None, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "monitoring.view")
    result = engines.run_docker(["ps", "--format", "{{json .}}"], 8)
    published: list[dict[str, Any]] = []
    used: set[int] = set()
    if result.get("ok"):
        for line in result.get("stdout", "").splitlines():
            try:
                item = json.loads(line)
            except json.JSONDecodeError:
                continue
            ports_field = item.get("Ports", "")
            for m2 in re.finditer(r"(\d+)->", ports_field):
                used.add(int(m2.group(1)))
            published.append({"container": item.get("Names", ""), "ports": ports_field, "status": item.get("Status", "")})
    return {"published": published, "used_ports": sorted(used), "proxy_port": int(config.PROXY_PORT),
            "check": ({"port": check, "conflict": check in used} if check else None)}


@router.get("/api/v1/settings")
def read_settings(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "settings.manage")
    return {"public_host": public_host(), "proxy_tag_configured": bool(current_tag()),
            "telegram_chat_id": get_setting("telegram_chat_id", ""),
            "telegram_token_configured": bool(secret_store_get("telegram_bot_token")),
            "alerts_enabled": get_setting("alerts_enabled", "0") == "1",
            "notify_events": get_setting("notify_events", "1") == "1",
            "sample_interval": int(get_setting("sample_interval", "60") or 60),
            "auto_backup_enabled": get_setting("auto_backup_enabled", "0") == "1",
            "auto_backup_hours": int(get_setting("auto_backup_hours", "24") or 24),
            "auto_backup_keep": int(get_setting("auto_backup_keep", "7") or 7),
            "backup_encrypt": get_setting("backup_encrypt", "0") == "1"}


@router.put("/api/v1/settings")
def write_settings(body: SettingsIn, request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "settings.manage")
    changed = []
    if body.public_host is not None:
        if body.public_host and not re.fullmatch(r"[A-Za-z0-9.\-]+", body.public_host):
            raise HTTPException(status_code=422, detail="Invalid public host.")
        set_setting("public_host", body.public_host.strip())
        changed.append("public_host")
    if body.telegram_chat_id is not None:
        set_setting("telegram_chat_id", body.telegram_chat_id.strip())
        changed.append("telegram_chat_id")
    if body.telegram_bot_token:
        secret_store_put("telegram_bot_token", body.telegram_bot_token.strip())
        changed.append("telegram_bot_token")
    if body.alerts_enabled is not None:
        set_setting("alerts_enabled", "1" if body.alerts_enabled else "0")
        changed.append("alerts_enabled")
    if body.notify_events is not None:
        set_setting("notify_events", "1" if body.notify_events else "0")
        changed.append("notify_events")
    if body.sample_interval is not None:
        set_setting("sample_interval", str(max(15, min(body.sample_interval, 3600))))
        changed.append("sample_interval")
    if body.auto_backup_enabled is not None:
        set_setting("auto_backup_enabled", "1" if body.auto_backup_enabled else "0")
        changed.append("auto_backup_enabled")
    if body.auto_backup_hours is not None:
        set_setting("auto_backup_hours", str(max(1, min(body.auto_backup_hours, 720))))
        changed.append("auto_backup_hours")
    if body.auto_backup_keep is not None:
        set_setting("auto_backup_keep", str(max(1, min(body.auto_backup_keep, 60))))
        changed.append("auto_backup_keep")
    if body.backup_encrypt is not None:
        set_setting("backup_encrypt", "1" if body.backup_encrypt else "0")
        changed.append("backup_encrypt")
    applied = None
    if body.proxy_tag is not None:
        if body.proxy_tag and not re.fullmatch(r"[0-9a-fA-F]{32}", body.proxy_tag):
            raise HTTPException(status_code=422, detail="TAG must be the 32-hex value issued by @MTProxyBot.")
        set_setting("proxy_tag", body.proxy_tag.strip())
        changed.append("proxy_tag")
        applied = apply_proxy_config("sponsored TAG updated")
    audit(username, "settings.update", ",".join(changed), "ok", _ip(request))
    return {"ok": True, "changed": changed, "apply": applied}


@router.post("/api/v1/notifications/test")
def notification_test(request: Request, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "settings.manage")
    result = notify.send_telegram("✅ MTProxy: test notification.")
    audit(username, "notification.test", "", "sent" if result["sent"] else "failed", _ip(request))
    return result


@router.get("/api/v1/notifications/bot")
def notification_bot(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "settings.manage")
    """Verify the stored bot token against Telegram (getMe)."""
    require_perm(username, "settings.manage")
    r = notify._tg_api("getMe")
    if r.get("ok"):
        u = r.get("result") or {}
        return {"ok": True, "username": u.get("username"), "name": u.get("first_name")}
    return {"ok": False,
            "detail": str(r.get("description") or r.get("detail") or "Telegram API error.")[:200]}


@router.post("/api/v1/notifications/detect-chat")
def notification_detect_chat(username: str = Depends(require_auth)) -> dict[str, Any]:
    """Find chats that have talked to the bot (getUpdates), so the admin
    can pick a chat ID instead of hunting for it manually."""
    require_perm(username, "settings.manage")
    r = notify._tg_api("getUpdates", {"limit": 100,
                               "allowed_updates": ["message", "edited_message",
                                                   "channel_post", "my_chat_member"]})
    if not r.get("ok"):
        return {"ok": False,
                "detail": str(r.get("description") or r.get("detail") or "Telegram API error.")[:200],
                "chats": []}
    chats: dict[str, dict[str, Any]] = {}
    for upd in r.get("result") or []:
        chat = None
        for key in ("message", "edited_message", "channel_post"):
            if isinstance(upd.get(key), dict):
                chat = upd[key].get("chat")
                if chat:
                    break
        if not chat and isinstance(upd.get("my_chat_member"), dict):
            chat = upd["my_chat_member"].get("chat")
        if chat and chat.get("id") is not None:
            title = (chat.get("title")
                     or " ".join(x for x in [chat.get("first_name"), chat.get("last_name")] if x)
                     or (("@" + chat["username"]) if chat.get("username") else ""))
            chats[str(chat["id"])] = {"id": str(chat["id"]),
                                      "type": chat.get("type", ""), "title": title}
    _last_id = get_setting("bot_last_chat_id", "")
    if _last_id and _last_id not in chats:
        chats[_last_id] = {"id": _last_id, "type": "private",
                           "title": get_setting("bot_last_chat_name", "") or "Telegram chat"}
    return {"ok": True, "chats": list(chats.values())}
