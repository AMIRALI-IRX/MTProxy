from __future__ import annotations

import json
import time
from urllib.parse import parse_qs
from .utils import redact
import urllib.error
import urllib.request
from datetime import datetime, timezone
from typing import Any
import secrets as _secrets
from . import config, engines
from .db import audit, db, get_setting, secret_store_get, set_setting
from .utils import utc_now


def _tg_api(method: str, payload: dict[str, Any] | None = None, timeout: int = 10) -> dict[str, Any]:
    """Call the Telegram Bot API with the stored bot token. Never raises;
    failures come back as {"ok": False, "description"/"detail": ...}."""
    token = secret_store_get("telegram_bot_token")
    if not token:
        return {"ok": False, "detail": "Bot token is not configured."}
    import urllib.request
    import urllib.error
    data = json.dumps(payload).encode() if payload is not None else None
    req = urllib.request.Request(f"https://api.telegram.org/bot{token}/{method}",
                                 data=data, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return json.loads(resp.read().decode() or "{}")
    except urllib.error.HTTPError as exc:
        try:
            return json.loads(exc.read().decode() or "{}")
        except Exception:
            return {"ok": False, "detail": f"HTTP {exc.code}"}
    except Exception as exc:
        return {"ok": False, "detail": redact(str(exc))[:200]}


def send_telegram(text: str) -> dict[str, Any]:
    chat_id = get_setting("telegram_chat_id", "")
    if not secret_store_get("telegram_bot_token") or not chat_id:
        return {"sent": False, "detail": "Telegram bot token / chat id are not configured."}
    r = _tg_api("sendMessage", {"chat_id": chat_id, "text": text})
    if r.get("ok"):
        return {"sent": True, "detail": "HTTP 200"}
    return {"sent": False,
            "detail": str(r.get("description") or r.get("detail") or "Telegram API error.")[:200]}


def _notify(text: str) -> None:
    """Fire a Telegram event notification when event notifications are on
    and a bot token + chat id are configured. Never raises."""
    try:
        if get_setting("notify_events", "1") != "1":
            return
        if not secret_store_get("telegram_bot_token") or not get_setting("telegram_chat_id", ""):
            return
        send_telegram(text)
    except Exception:
        pass


def _expiry_alerts() -> None:
    """Telegram warning when a subscription is 3 days / 1 day from expiry,
    and once when it has expired. Throttled to one scan per 6 hours; each
    (subscription, expiry, stage) is announced exactly once."""
    try:
        _last = float(get_setting("last_expiry_scan", "0") or 0)
    except ValueError:
        _last = 0
    if time.time() - _last < 6 * 3600:
        return
    set_setting("last_expiry_scan", str(time.time()))
    now = datetime.now(timezone.utc)
    with db() as conn:
        rows = conn.execute(
            "SELECT id, name, expires_at FROM subscriptions "
            "WHERE status='active' AND expires_at != ''").fetchall()
    for r in rows:
        try:
            exp = datetime.fromisoformat(r["expires_at"].replace("Z", "+00:00"))
        except Exception:
            continue
        days = (exp - now).total_seconds() / 86400
        if days < 0:
            stage, msg = "expired", f"⛔ اشتراک «{r['name']}» منقضی شد."
        elif days <= 1:
            stage, msg = "1d", f"⏳ اشتراک «{r['name']}» کمتر از یک روز دیگر منقضی می‌شود."
        elif days <= 3:
            stage, msg = "3d", f"⏳ اشتراک «{r['name']}» تا {int(days) + 1} روز دیگر منقضی می‌شود."
        else:
            continue
        key = f"exp_alert_{r['id']}"
        marker = f"{r['expires_at']}:{stage}"
        if get_setting(key, "") != marker:
            _notify(msg)
            set_setting(key, marker)


def _bot_status_text() -> str:
    now = datetime.now(timezone.utc)
    with db() as conn:
        total = conn.execute("SELECT COUNT(*) AS c FROM subscriptions").fetchone()["c"]
        active = conn.execute(
            "SELECT COUNT(*) AS c FROM subscriptions WHERE status='active'").fetchone()["c"]
        suspended = conn.execute(
            "SELECT COUNT(*) AS c FROM subscriptions WHERE status='suspended'").fetchone()["c"]
        rows = conn.execute(
            "SELECT expires_at FROM subscriptions WHERE status='active' AND expires_at != ''").fetchall()
    soon = 0
    for r in rows:
        try:
            exp = datetime.fromisoformat(r["expires_at"].replace("Z", "+00:00"))
        except Exception:
            continue
        if 0 <= (exp - now).total_seconds() <= 7 * 86400:
            soon += 1
    return (f"📊 وضعیت پنل MTProxy (نسخه {config.APP_VERSION})\n"
            f"🟢 فعال: {_fa_num(active)} · ⏸ تعلیق: {_fa_num(suspended)} · جمع: {_fa_num(total)}\n"
            f"⏰ نزدیک انقضا (۷ روز آینده): {_fa_num(soon)}\n"
            "ساخت و مدیریت پروکسی از خود پنل یا همین‌جا با دکمه‌های منو انجام می‌شود.")


def _fa_num(n: Any) -> str:
    return str(n).translate(str.maketrans("0123456789", "۰۱۲۳۴۵۶۷۸۹"))


def _fmt_bytes(n: float) -> str:
    units = ["B", "KB", "MB", "GB", "TB"]
    v = float(n or 0)
    i = 0
    while v >= 1024 and i < 4:
        v /= 1024
        i += 1
    return f"{_fa_num(int(v) if v >= 100 else round(v, 1))} {units[i]}"


def bot_reply_for(text: str, chat_id: str, configured_chat_id: str) -> str | None:
    """What the bot answers to an incoming message (None = stay silent).
    /start and /id answer anyone — that is how the owner learns the chat
    ID to configure. /status is owner-only."""
    t = (text or "").strip()
    if not t:
        return None
    cmd = t.split()[0].split("@")[0].lower()
    owner = bool(configured_chat_id) and str(chat_id) == str(configured_chat_id)
    if cmd == "/id":
        return f"\U0001F194 شناسه‌ی این چت: {chat_id}"
    if cmd == "/start":
        if owner:
            return ("✅ ربات MTProxy فعال است و این چت، چت اطلاع‌رسانی پنل است.\n"
                    "دستورها:\n/status — وضعیت پنل\n/id — شناسه‌ی این چت")
        return ("👋 ربات اطلاع‌رسانی MTProxy\n"
                f"\U0001F194 شناسه‌ی این چت: {chat_id}\n"
                "این شناسه را در تنظیمات پنل، بخش اعلان‌های تلگرام، وارد کنید تا اعلان‌ها اینجا بیایند.")
    if cmd == "/status":
        if owner:
            return _bot_status_text()
        return ("⛔ این چت، چت اطلاع‌رسانی پنل نیست.\n"
                f"\U0001F194 شناسه‌ی این چت: {chat_id}")
    if owner:
        return "دستورها:\n/status — وضعیت پنل\n/id — شناسه‌ی این چت"
    return None


def _handle_bot_update(upd: dict[str, Any]) -> None:
    if upd.get("callback_query"):
        try:
            _handle_bot_callback(upd["callback_query"])
        except Exception:
            pass
        return
    msg = upd.get("message") or {}
    chat = msg.get("chat") or {}
    if chat.get("type") != "private":
        return
    chat_id = str(chat.get("id") or "")
    if not chat_id:
        return
    try:
        set_setting("bot_last_chat_id", chat_id)
        who = chat.get("first_name") or chat.get("username") or ""
        if who:
            set_setting("bot_last_chat_name", str(who)[:80])
    except Exception:
        pass
    text = str(msg.get("text") or "")
    configured = get_setting("telegram_chat_id", "")
    owner = bool(configured) and chat_id == str(configured)
    t = text.strip()
    cmd = t.split()[0].split("@")[0].lower() if t else ""
    if owner and _WIZ.get(chat_id, {}).get("step") == "name" and t and not t.startswith("/"):
        name = _random_name() if t == "تصادفی" else t
        if not (1 <= len(name) <= 48) or any(ord(c) < 32 for c in name):
            _send(chat_id, "⚠️ این اسم معتبر نیست؛ یک اسم دیگر بفرستید یا /cancel")
            return
        _WIZ[chat_id] = {"step": "days", "name": name}
        _send(chat_id, f"⏳ مدت اعتبار «{name}» چقدر باشد؟",
              _kb([[{"text": "۷ روز", "callback_data": "w:days:7"},
                    {"text": "۳۰ روز", "callback_data": "w:days:30"},
                    {"text": "۹۰ روز", "callback_data": "w:days:90"},
                    {"text": "♾ نامحدود", "callback_data": "w:days:0"}],
                   [{"text": "❌ لغو", "callback_data": "w:cancel"}]]))
        return
    if cmd == "/cancel":
        _WIZ.pop(chat_id, None)
        if owner:
            _send(chat_id, "لغو شد.", _main_kb())
        return
    if owner:
        if cmd == "/start":
            _send(chat_id, "✅ ربات MTProxy فعال است.\nاز منوی زیر پروکسی‌ها را مدیریت کنید:", _main_kb())
            return
        if cmd == "/status":
            _send(chat_id, _bot_status_text(), _main_kb())
            return
        if cmd in ("/proxies", "/list"):
            _lt, _lk = _list_view()
            _send(chat_id, _lt, _lk)
            return
        if cmd == "/new":
            _WIZ[chat_id] = {"step": "name"}
            _send(chat_id, "➕ ساخت پروکسی جدید\nاسم پروکسی یا مشتری را بفرستید — یا بنویسید «تصادفی».\nلغو: /cancel")
            return
        if cmd in ("/help", "/menu"):
            _send(chat_id, _HELP_TEXT, _main_kb())
            return
    reply = bot_reply_for(text, chat_id, configured)
    if reply:
        _send(chat_id, reply)


def _bot_responder_loop() -> None:
    """Long-poll getUpdates and answer /start, /status and /id. Runs only
    while a bot token is configured; pending updates from before the
    panel started are skipped once. Never raises."""
    offset: int | None = None
    booted = False
    while True:
        try:
            if not secret_store_get("telegram_bot_token"):
                offset, booted = None, False
                time.sleep(20)
                continue
            if not booted:
                _tg_api("deleteWebhook", {})
                r = _tg_api("getUpdates", {"timeout": 0, "limit": 1, "offset": -1})
                res = r.get("result") or []
                offset = (int(res[-1]["update_id"]) + 1) if res else 0
                booted = True
            r = _tg_api("getUpdates",
                        {"timeout": 15, "offset": offset, "allowed_updates": ["message", "callback_query"]},
                        timeout=25)
            if not r.get("ok"):
                time.sleep(5)
                continue
            for upd in r.get("result") or []:
                offset = int(upd["update_id"]) + 1
                try:
                    _handle_bot_update(upd)
                except Exception:
                    pass
        except Exception:
            time.sleep(5)


# ---- Telegram bot console: the owner runs the panel from Telegram ----

_WIZ: dict[str, dict[str, Any]] = {}

_HELP_TEXT = ("ℹ️ راهنمای ربات MTProxy\n"
              "با دکمه‌های منو پروکسی‌ها را ببینید، بسازید، تست کنید، تعلیق یا حذف کنید.\n"
              "دستورها: /start منو · /status وضعیت · /proxies فهرست · /new ساخت پروکسی · /id شناسه چت\n"
              "مدیریت فقط از چت اطلاع‌رسانی پنل ممکن است.")


def _kb(rows: list) -> dict[str, Any]:
    return {"inline_keyboard": rows}


def _main_kb() -> dict[str, Any]:
    return _kb([
        [{"text": "📊 وضعیت پنل", "callback_data": "m:status"},
         {"text": "📋 پروکسی‌ها", "callback_data": "m:list"}],
        [{"text": "➕ ساخت پروکسی", "callback_data": "m:new"},
         {"text": "ℹ️ راهنما", "callback_data": "m:help"}]])


def _send(chat_id: str, text: str, kb: dict[str, Any] | None = None) -> dict[str, Any]:
    payload: dict[str, Any] = {"chat_id": chat_id, "text": text}
    if kb:
        payload["reply_markup"] = kb
    return _tg_api("sendMessage", payload)


def _edit(chat_id: str, message_id: Any, text: str, kb: dict[str, Any] | None = None) -> None:
    payload: dict[str, Any] = {"chat_id": chat_id, "message_id": message_id, "text": text}
    if kb:
        payload["reply_markup"] = kb
    if not _tg_api("editMessageText", payload).get("ok"):
        _send(chat_id, text, kb)


def _answer_cb(cb_id: str, text: str = "") -> None:
    payload: dict[str, Any] = {"callback_query_id": cb_id}
    if text:
        payload["text"] = text
    _tg_api("answerCallbackQuery", payload)


def _random_name() -> str:
    ch = "abcdefghijklmnopqrstuvwxyz0123456789"
    return _secrets.choice(ch[:26]) + "".join(_secrets.choice(ch) for _ in range(9))


def _sub_row(sub_id: int):
    with db() as conn:
        return conn.execute("SELECT * FROM subscriptions WHERE id=?", (sub_id,)).fetchone()


def _port_traffic_24h(port: int) -> tuple[int, int]:
    from datetime import timedelta
    since = (datetime.now(timezone.utc) - timedelta(hours=24)).isoformat()
    ti = to = 0.0
    last: tuple[float, float] | None = None
    with db() as conn:
        rows = conn.execute(
            "SELECT net_in, net_out FROM port_samples WHERE port=? AND ts>=? ORDER BY id",
            (port, since)).fetchall()
    for r in rows:
        if last is not None:
            ti += max(0.0, float(r["net_in"]) - last[0])
            to += max(0.0, float(r["net_out"]) - last[1])
        last = (float(r["net_in"]), float(r["net_out"]))
    return int(ti), int(to)


_STATUS_FA = {"active": "🟢 فعال", "suspended": "⏸ تعلیق", "expired": "⛔ منقضی"}


def _card_text(row) -> str:
    port = engines.sub_port(row) or int(config.PROXY_PORT)
    ti, to = _port_traffic_24h(port)
    exp = (row["expires_at"] or "")[:10] or "نامحدود"
    return (f"🔌 «{row['name']}»\n"
            f"وضعیت: {_STATUS_FA.get(row['status'], row['status'])}\n"
            f"پورت: {_fa_num(port)} · انقضا: {exp}\n"
            f"ترافیک ۲۴ ساعت: ↓ {_fmt_bytes(ti)} · ↑ {_fmt_bytes(to)}")


def _card_kb(row) -> dict[str, Any]:
    sid = int(row["id"])
    rows = [[{"text": "🔗 دریافت لینک", "callback_data": f"p:link:{sid}"},
             {"text": "🩺 تست اتصال", "callback_data": f"p:test:{sid}"}]]
    toggle = ({"text": "⏸ تعلیق", "callback_data": f"p:susp:{sid}"}
              if row["status"] == "active" else
              {"text": "▶️ فعال‌سازی", "callback_data": f"p:act:{sid}"})
    rows.append([toggle, {"text": "🔄 تمدید ۳۰ روز", "callback_data": f"p:renew:{sid}"}])
    rows.append([{"text": "🗑 حذف", "callback_data": f"p:del:{sid}"},
                 {"text": "🔙 فهرست", "callback_data": "m:list"}])
    return _kb(rows)


def _list_view() -> tuple[str, dict[str, Any]]:
    with db() as conn:
        rows = conn.execute("SELECT * FROM subscriptions ORDER BY id").fetchall()
    if not rows:
        return ("📋 هنوز پروکسی‌ای ساخته نشده است.",
                _kb([[{"text": "➕ ساخت پروکسی", "callback_data": "m:new"}],
                     [{"text": "🏠 منوی اصلی", "callback_data": "m:menu"}]]))
    btns = []
    for r in rows[:12]:
        dot = "🟢" if r["status"] == "active" else ("⏸" if r["status"] == "suspended" else "⛔")
        btns.append([{"text": f"{dot} {r['name']}", "callback_data": f"p:open:{int(r['id'])}"}])
    btns.append([{"text": "➕ ساخت پروکسی", "callback_data": "m:new"},
                 {"text": "🏠 منوی اصلی", "callback_data": "m:menu"}])
    note = f"📋 پروکسی‌ها ({_fa_num(len(rows))})"
    if len(rows) > 12:
        note += " — فقط ۱۲ تای اول؛ بقیه در پنل"
    return note, _kb(btns)


def _bot_op(sub_id: int, op: str) -> bool:
    """The panel's subscription ops, mirrored for the bot."""
    row = _sub_row(sub_id)
    if not row:
        return False
    with db() as conn:
        if op == "suspend":
            conn.execute("UPDATE subscriptions SET status='suspended' WHERE id=?", (sub_id,))
        elif op == "reactivate":
            conn.execute("UPDATE subscriptions SET status='active' WHERE id=?", (sub_id,))
        elif op == "renew":
            from datetime import timedelta
            base = row["expires_at"] if (row["expires_at"] and row["expires_at"] > utc_now()) else utc_now()
            base_dt = datetime.fromisoformat(base.replace("Z", "+00:00")) if "T" in base else datetime.now(timezone.utc)
            conn.execute("UPDATE subscriptions SET status='active', expires_at=? WHERE id=?",
                         ((base_dt + timedelta(days=30)).isoformat(), sub_id))
        elif op == "delete":
            conn.execute("DELETE FROM subscriptions WHERE id=?", (sub_id,))
        else:
            return False
    applied = engines.apply_proxy_config(f"telegram {op}")
    audit("telegram", f"subscription.{op}", str(sub_id),
          "applied" if applied.get("applied") else "stored_only", "telegram")
    return True


def _bot_create(name: str, days: int):
    """The panel's create, mirrored for the bot (one user, official engine,
    default port — the bot is the quick path; details live in the panel)."""
    expires = ""
    if days:
        from datetime import timedelta
        expires = (datetime.now(timezone.utc) + timedelta(days=days)).isoformat()
    with db() as conn:
        cur = conn.execute(
            "INSERT INTO subscriptions(name, secret, created_at, expires_at, note, port_name, volume_gb, user_count, ip_limit, coefficient, group_id, status, port, engine, tls_domain) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
            (name, _secrets.token_hex(16), utc_now(), expires, "", "", 0.0, 1, 0, 1.0, 0,
             "active", 0, "official", ""))
        sid = int(cur.lastrowid)
        conn.execute("UPDATE subscriptions SET group_id=? WHERE id=?", (sid, sid))
    engines.apply_proxy_config("telegram create")
    audit("telegram", "subscription.create", name, "applied", "telegram")
    return _sub_row(sid)


_TEST_FA = {"tcp_fail": "پورت پاسخ نمی‌دهد — پروکسی در دسترس نیست",
            "no_reply": "اتصال برقرار شد ولی پاسخ معتبر تلگرام برنگشت",
            "bad_secret": "سکرت این پروکسی معتبر نیست"}


def _handle_bot_callback(cb: dict[str, Any]) -> None:
    cb_id = str(cb.get("id") or "")
    data = str(cb.get("data") or "")
    msg = cb.get("message") or {}
    chat = msg.get("chat") or {}
    chat_id = str(chat.get("id") or "")
    mid = msg.get("message_id")
    if not chat_id:
        return
    if chat_id != str(get_setting("telegram_chat_id", "")):
        _answer_cb(cb_id, "⛔ فقط چت اطلاع‌رسانی پنل اجازه مدیریت دارد.")
        return
    if data == "m:menu":
        _answer_cb(cb_id)
        _edit(chat_id, mid, "🏠 منوی اصلی ربات MTProxy", _main_kb())
    elif data == "m:status":
        _answer_cb(cb_id)
        _edit(chat_id, mid, _bot_status_text(), _main_kb())
    elif data == "m:help":
        _answer_cb(cb_id)
        _edit(chat_id, mid, _HELP_TEXT, _main_kb())
    elif data == "m:list":
        _answer_cb(cb_id)
        lt, lk = _list_view()
        _edit(chat_id, mid, lt, lk)
    elif data == "m:new":
        _WIZ[chat_id] = {"step": "name"}
        _answer_cb(cb_id)
        _send(chat_id, "➕ ساخت پروکسی جدید\nاسم پروکسی یا مشتری را بفرستید — یا بنویسید «تصادفی».\nلغو: /cancel")
    elif data == "w:cancel":
        _WIZ.pop(chat_id, None)
        _answer_cb(cb_id, "لغو شد")
        _send(chat_id, "لغو شد.", _main_kb())
    elif data.startswith("w:days:"):
        wiz = _WIZ.get(chat_id) or {}
        if wiz.get("step") != "days":
            _answer_cb(cb_id, "این ساخت تمام شده است؛ از منو دوباره شروع کنید.")
            return
        days = int(data.rsplit(":", 1)[1])
        row = _bot_create(str(wiz.get("name") or "proxy"), days)
        _WIZ.pop(chat_id, None)
        _answer_cb(cb_id, "ساخته شد ✅")
        if row:
            link = engines.subscription_view(row)["link_secure"]
            _send(chat_id, _card_text(row) + f"\n\n🔗 لینک اتصال:\n{link}", _card_kb(row))
    elif data.startswith("p:"):
        parts = data.split(":")
        if len(parts) != 3:
            _answer_cb(cb_id)
            return
        action, sid = parts[1], int(parts[2])
        row = _sub_row(sid)
        if not row and action != "delyes":
            _answer_cb(cb_id, "این پروکسی دیگر وجود ندارد.")
            return
        if action == "open":
            _answer_cb(cb_id)
            _edit(chat_id, mid, _card_text(row), _card_kb(row))
        elif action == "link":
            _answer_cb(cb_id)
            _send(chat_id, f"🔗 لینک اتصال «{row['name']}»:\n{engines.subscription_view(row)['link_secure']}")
        elif action == "test":
            _answer_cb(cb_id, "در حال تست…")
            r = engines.test_proxy_connection(row)
            if r.get("ok") and r.get("code") == "works":
                txt = f"✅ «{row['name']}» کار می‌کند — پاسخ واقعی تلگرام · {_fa_num(r.get('latency_ms', 0))} میلی‌ثانیه"
            elif r.get("ok"):
                txt = f"✅ «{row['name']}» در دسترس است — TLS پاسخ داد · {_fa_num(r.get('latency_ms', 0))} میلی‌ثانیه"
            else:
                txt = f"❌ تست «{row['name']}» ناموفق: {_TEST_FA.get(r.get('code', ''), r.get('detail', ''))}"
            _send(chat_id, txt)
        elif action in ("susp", "act", "renew"):
            op = {"susp": "suspend", "act": "reactivate", "renew": "renew"}[action]
            _bot_op(sid, op)
            _answer_cb(cb_id, "انجام شد ✅")
            fresh = _sub_row(sid)
            if fresh:
                _edit(chat_id, mid, _card_text(fresh), _card_kb(fresh))
        elif action == "del":
            _answer_cb(cb_id)
            _edit(chat_id, mid, f"🗑 «{row['name']}» حذف شود؟ سکرتش باطل می‌شود.",
                  _kb([[{"text": "✅ بله، حذف شود", "callback_data": f"p:delyes:{sid}"},
                        {"text": "❌ نه", "callback_data": f"p:open:{sid}"}]]))
        elif action == "delyes":
            name = row["name"] if row else ""
            _bot_op(sid, "delete")
            _answer_cb(cb_id, "حذف شد 🗑")
            lt, lk = _list_view()
            _edit(chat_id, mid, (f"🗑 «{name}» حذف شد.\n\n" + lt) if name else lt, lk)
        else:
            _answer_cb(cb_id)
