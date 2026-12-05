from __future__ import annotations

import json
import os
import re
import shutil
import threading
import time
from datetime import datetime, timedelta, timezone
from typing import Any
from . import backups, config, engines
from .db import db, get_setting
from .db import audit, public_host, set_setting
from .engines import active_groups, apply_proxy_config, container_for, parse_size, telemt_name
from .notify import send_telegram
from .notify import _expiry_alerts, _notify
from .utils import utc_now


def sample_once() -> None:
    inspect = engines.run_docker(["inspect", "--format", "{{json .State}}", config.CONTAINER], 5)
    state: dict[str, Any] = {}
    if inspect.get("ok"):
        try:
            state = json.loads(inspect.get("stdout", "{}"))
        except json.JSONDecodeError:
            pass
    running = bool(state.get("Running"))
    cpu = mem = ""
    net_in = net_out = 0.0
    if running:
        stats = engines.run_docker(["stats", "--no-stream", "--format", "{{json .}}", config.CONTAINER], 5)
        if stats.get("ok"):
            try:
                sd = json.loads(stats.get("stdout", "{}"))
                cpu, mem = sd.get("CPUPerc", ""), sd.get("MemUsage", "")
                parts = [x.strip() for x in sd.get("NetIO", "").split("/")]
                if len(parts) == 2:
                    net_in, net_out = parse_size(parts[0]), parse_size(parts[1])
            except json.JSONDecodeError:
                pass
    try:
        hm = host_metrics()
    except Exception:
        hm = {}
    try:
        with db() as conn:
            conn.execute("INSERT INTO samples(ts, running, cpu, mem, net_in, net_out, host_cpu, host_mem) VALUES(?,?,?,?,?,?,?,?)",
                         (utc_now(), 1 if running else 0, cpu, mem, net_in, net_out,
                          hm.get("cpu_percent"), hm.get("mem_percent")))
            conn.execute("DELETE FROM samples WHERE id NOT IN (SELECT id FROM samples ORDER BY id DESC LIMIT 10080)")
    except Exception:
        pass
    # Per-port traffic: one stats call covering every running container.
    try:
        _groups = active_groups()
        if _groups:
            _stats = engines.run_docker(["stats", "--no-stream", "--format", "{{.Name}}|{{.NetIO}}"], 8)
            _by_name: dict[str, tuple[float, float]] = {}
            if _stats.get("ok"):
                for _line in str(_stats.get("stdout", "")).splitlines():
                    _nm, _sep, _netio = _line.partition("|")
                    _parts = [x.strip() for x in _netio.split("/")]
                    if _sep and len(_parts) == 2:
                        _by_name[_nm.strip()] = (parse_size(_parts[0]), parse_size(_parts[1]))
            _rows = []
            for (_port, _engine) in _groups:
                _cname = telemt_name(_port) if _engine == "telemt" else container_for(_port)
                if _cname in _by_name:
                    _rows.append((utc_now(), int(_port), _by_name[_cname][0], _by_name[_cname][1]))
            if _rows:
                with db() as conn:
                    conn.executemany("INSERT INTO port_samples(ts, port, net_in, net_out) VALUES(?,?,?,?)", _rows)
                    conn.execute("DELETE FROM port_samples WHERE ts < ?",
                                 ((datetime.now(timezone.utc) - timedelta(days=7)).isoformat(),))
    except Exception:
        pass
    # Expiry enforcement: an expired subscription loses its secret on the proxy.
    try:
        with db() as conn:
            rows = conn.execute("SELECT id FROM subscriptions WHERE status='active' AND expires_at!='' AND expires_at<?", (utc_now(),)).fetchall()
            if rows:
                conn.execute("UPDATE subscriptions SET status='expired' WHERE status='active' AND expires_at!='' AND expires_at<?", (utc_now(),))
        if rows:
            apply_proxy_config("subscription expired")
            audit("system", "subscription.expire", str(len(rows)), "applied")
    except Exception:
        pass
    # Scheduled automatic backups with retention.
    if get_setting("auto_backup_enabled", "0") == "1":
        try:
            _b_hours = int(get_setting("auto_backup_hours", "24") or 24)
        except ValueError:
            _b_hours = 24
        try:
            _b_last = float(get_setting("last_auto_backup_ts", "0") or 0)
        except ValueError:
            _b_last = 0
        if time.time() - _b_last >= max(1, _b_hours) * 3600:
            try:
                backups._make_backup("system", auto=True)
                set_setting("last_auto_backup_ts", str(time.time()))
                _notify("💾 بکاپ خودکار ساخته شد")
                _keep = int(get_setting("auto_backup_keep", "7") or 7)
                _names = sorted(f for f in os.listdir(backups._backup_dir()) if f.startswith("mtproxy-backup-auto-") and (f.endswith(".zip") or f.endswith(".zip.enc")))
                for _old in _names[: max(0, len(_names) - max(1, _keep))]:
                    os.remove(os.path.join(backups._backup_dir(), _old))
            except Exception:
                pass
    try:
        with db() as conn:
            _active_n = conn.execute(
                "SELECT COUNT(*) AS c FROM subscriptions WHERE status='active'").fetchone()["c"]
    except Exception:
        _active_n = 0
    # "container down" only matters when something should be running: with
    # zero active subscriptions the proxy is idle BY DESIGN, not broken.
    if not running and _active_n > 0 and get_setting("alerts_enabled", "0") == "1":
        last = float(get_setting("last_down_alert", "0") or 0)
        if time.time() - last > 3600:
            send_telegram("⚠️ MTProxy: the proxy container is NOT running.")
            set_setting("last_down_alert", str(time.time()))
    try:
        _expiry_alerts()
    except Exception:
        pass


def _sampler_loop() -> None:
    while True:
        try:
            interval = int(get_setting("sample_interval", "60") or 60)
        except ValueError:
            interval = 60
        time.sleep(max(15, min(interval, 3600)))
        sample_once()


_host_cpu_prev: dict[str, float] | None = None
_sysinfo_cache: dict[str, Any] | None = None




def _sysinfo() -> dict[str, Any]:
    global _sysinfo_cache
    if _sysinfo_cache is not None:
        return _sysinfo_cache
    info: dict[str, Any] = {"kernel": None, "cpu_model": None}
    try:
        with open("/proc/sys/kernel/osrelease") as fh:
            info["kernel"] = fh.read().strip() or None
    except Exception:
        pass
    try:
        with open("/proc/cpuinfo") as fh:
            for line in fh:
                if line.lower().startswith("model name"):
                    info["cpu_model"] = line.partition(":")[2].strip() or None
                    break
    except Exception:
        pass
    _sysinfo_cache = info
    return info


def _traffic_view(stats_data: dict[str, Any]) -> dict[str, Any]:
    """Download/upload for the proxy container: cumulative totals from the
    live docker stats NetIO, plus current rates from the last two samples."""
    out: dict[str, Any] = {"down_bytes": None, "up_bytes": None,
                           "down_rate": None, "up_rate": None}
    parts = [x.strip() for x in str(stats_data.get("NetIO") or "").split("/")]
    if len(parts) == 2:
        try:
            out["down_bytes"] = int(parse_size(parts[0]))
            out["up_bytes"] = int(parse_size(parts[1]))
        except Exception:
            pass
    try:
        with db() as conn:
            rows = conn.execute("SELECT ts, net_in, net_out FROM samples ORDER BY id DESC LIMIT 2").fetchall()
        if len(rows) == 2:
            dt = (datetime.fromisoformat(rows[0]["ts"]) - datetime.fromisoformat(rows[1]["ts"])).total_seconds()
            if dt > 0:
                out["down_rate"] = round(max(0.0, (rows[0]["net_in"] - rows[1]["net_in"]) / dt), 1)
                out["up_rate"] = round(max(0.0, (rows[0]["net_out"] - rows[1]["net_out"]) / dt), 1)
    except Exception:
        pass
    return out


def host_metrics() -> dict[str, Any]:
    """Real HOST (server) metrics, read from /proc and statvfs — inside the
    panel container these describe the host itself: /proc/stat and
    /proc/meminfo are the host's, /proc/uptime is the host's, and the data
    volume sits on the host disk. CPU percent is computed between calls."""
    global _host_cpu_prev
    out: dict[str, Any] = {"cpu_percent": None, "cores": os.cpu_count(),
                           **_sysinfo(),
                           "mem_total": None, "mem_used": None, "mem_percent": None,
                           "disk_total": None, "disk_used": None, "disk_percent": None,
                           "uptime_seconds": None}
    try:
        with open("/proc/stat") as fh:
            vals = [int(x) for x in fh.readline().split()[1:]]
        total = sum(vals)
        idle = vals[3] + (vals[4] if len(vals) > 4 else 0)
        if _host_cpu_prev is None:
            # First call ever: take a quick second sample so the very first
            # paint already has a real CPU value instead of a dash.
            time.sleep(0.15)
            with open("/proc/stat") as fh:
                vals2 = [int(x) for x in fh.readline().split()[1:]]
            total2 = sum(vals2)
            idle2 = vals2[3] + (vals2[4] if len(vals2) > 4 else 0)
            dt, di = total2 - total, idle2 - idle
            if dt > 0:
                out["cpu_percent"] = round(100.0 * (1 - di / dt), 1)
            total, idle = total2, idle2
        else:
            dt = total - _host_cpu_prev["total"]
            di = idle - _host_cpu_prev["idle"]
            if dt > 0:
                out["cpu_percent"] = round(100.0 * (1 - di / dt), 1)
        _host_cpu_prev = {"total": total, "idle": idle}
    except Exception:
        pass
    try:
        info: dict[str, int] = {}
        with open("/proc/meminfo") as fh:
            for line in fh:
                key, _, rest = line.partition(":")
                if key in ("MemTotal", "MemAvailable"):
                    info[key] = int(rest.split()[0]) * 1024
        if info.get("MemTotal"):
            used = info["MemTotal"] - info.get("MemAvailable", 0)
            out["mem_total"] = info["MemTotal"]
            out["mem_used"] = used
            out["mem_percent"] = round(100.0 * used / info["MemTotal"], 1)
    except Exception:
        pass
    try:
        base = os.path.dirname(config.DB_PATH) or "/"
        if not os.path.isdir(base):
            base = "/"
        st = os.statvfs(base)
        dtotal = st.f_blocks * st.f_frsize
        dused = dtotal - st.f_bavail * st.f_frsize
        out["disk_total"] = dtotal
        out["disk_used"] = dused
        out["disk_percent"] = round(100.0 * dused / dtotal, 1) if dtotal else None
    except Exception:
        pass
    try:
        with open("/proc/uptime") as fh:
            out["uptime_seconds"] = int(float(fh.read().split()[0]))
    except Exception:
        pass
    return out


def main_port_secrets() -> list[str]:
    """Secrets the main (default-port, official) proxy actually serves right
    now — the active subscriptions on that port, in creation order."""
    try:
        rows = active_groups().get((int(config.PROXY_PORT), "official"), [])
        return [r["secret"] for r in rows]
    except Exception:
        return []


def build_proxy_links() -> dict[str, Any]:
    host = public_host().strip()
    secrets = main_port_secrets()
    links = []
    for idx, secret in enumerate(secrets, start=1):
        base = f"server={host}&port={config.PROXY_PORT}"
        links.append({
            "index": idx,
            "classic": f"https://t.me/proxy?{base}&secret={secret}",
            "secure": f"https://t.me/proxy?{base}&secret=dd{secret}",
            "recommended": "secure",
        })
    return {
        "ok": bool(host and links),
        "host": host or None,
        "host_configured": bool(host),
        "port": config.PROXY_PORT,
        "secret_count": len(secrets),
        "links": links,
        "note": "Links are built from the active subscriptions on the main port — exactly the secrets the running proxy serves. Secure (dd) links enable randomized padding.",
    }
