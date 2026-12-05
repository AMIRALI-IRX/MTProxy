from __future__ import annotations

import hashlib
import json
import os
import secrets as _secrets
import socket
import ssl
import re
import shutil
import subprocess
import time
from typing import Any
from . import config
from .db import db, get_setting, public_host
from .utils import utc_now
from .utils import redact


def run_docker(args: list[str], timeout: int = 12) -> dict[str, Any]:
    """Run only fixed, allow-listed Docker CLI arguments supplied by this application."""
    if not shutil.which("docker"):
        return {"ok": False, "error": "Docker CLI is not available inside the panel container.", "stdout": "", "stderr": ""}
    try:
        result = subprocess.run(
            ["docker", *args], capture_output=True, text=True, timeout=timeout,
            check=False, env={**os.environ, "LC_ALL": "C", "LANG": "C"},
        )
        return {
            "ok": result.returncode == 0,
            "returncode": result.returncode,
            "stdout": redact(result.stdout[-12000:]),
            "stderr": redact(result.stderr[-4000:]),
        }
    except subprocess.TimeoutExpired:
        return {"ok": False, "error": f"Operation timed out after {timeout} seconds.", "stdout": "", "stderr": ""}
    except OSError as exc:
        return {"ok": False, "error": redact(str(exc)), "stdout": "", "stderr": ""}



# ---------------------------------------------------------------------------
# v3.1 platform layer: SQLite storage, panel admins with roles,
# audit log, subscriptions (named proxy secrets with expiry and real
# revocation), traffic sampling, settings, notifications, backups.


def active_secrets() -> list[str]:
    now = utc_now()
    out: list[str] = []
    try:
        with db() as conn:
            rows = conn.execute("SELECT * FROM subscriptions ORDER BY id").fetchall()
        for r in rows:
            if r["status"] != "active":
                continue
            if r["expires_at"] and r["expires_at"] < now:
                continue
            out.append(r["secret"])
    except Exception:
        out = proxy_secrets()
    return out


def current_tag() -> str:
    return get_setting("proxy_tag", "") or config.PROXY_TAG


def sub_port(r) -> int:
    try:
        return int(r["port"] or 0)
    except Exception:
        return 0


def container_for(port: int) -> str:
    return config.CONTAINER if port == int(config.PROXY_PORT) else f"{config.CONTAINER}-p{port}"


def publish_port(port: int, engine: str) -> int:
    """Host port a group's container actually binds. In edge mode the
    default-port groups bind internal ports and the SNI router on
    PROXY_PORT forwards to them; every other group binds its own."""
    if config.EDGE_ENABLED and int(port) == int(config.PROXY_PORT):
        return int(config.EDGE_TELEMT_PORT if engine == "telemt" else config.EDGE_OFFICIAL_PORT)
    return int(port)


def telemt_name(port: int) -> str:
    return f"{config.CONTAINER}-telemt-p{port}"


def sub_engine(r) -> str:
    try:
        return r["engine"] or "official"
    except Exception:
        return "official"


def sub_tls_domain(r) -> str:
    try:
        return r["tls_domain"] or ""
    except Exception:
        return ""


def active_groups() -> dict[tuple[int, str], list]:
    now = utc_now()
    groups: dict[tuple[int, str], list] = {}
    try:
        with db() as conn:
            rows = conn.execute("SELECT * FROM subscriptions ORDER BY id").fetchall()
        for r in rows:
            if r["status"] != "active":
                continue
            if r["expires_at"] and r["expires_at"] < now:
                continue
            port = sub_port(r) or int(config.PROXY_PORT)
            groups.setdefault((port, sub_engine(r)), []).append(r)
    except Exception:
        groups = {(int(config.PROXY_PORT), "official"): []}
    return groups


def telemt_config(rows, port: int) -> str:
    users = "\n".join(f'u{i + 1} = "{r["secret"]}"' for i, r in enumerate(rows))
    domain = sub_tls_domain(rows[0]) or "google.com"
    return ("[general]\nuse_middle_proxy = true\n\n[general.modes]\nclassic = false\nsecure = true\ntls = true\n\n"
            f"[server]\nport = {port}\n\n[censorship]\ntls_domain = \"{domain}\"\nmask = true\n\n"
            f"[access.users]\n{users}\n")


def _write_telemt_dir(port: int, rows) -> None:
    """Stage a host directory the telemt container can mount as /app: the image's
    own binary (extracted once per host dir) plus this port's config.toml."""
    import os as _os
    base = _os.path.join(config.TELEMT_HOST_DIR, str(port))
    _os.makedirs(base, exist_ok=True)
    binpath = _os.path.join(base, "telemt")
    if not _os.path.exists(binpath):
        cid = run_docker(["create", config.TELEMT_IMAGE], 30).get("stdout", "").strip().splitlines()
        cid = cid[0].strip() if cid else ""
        if cid:
            run_docker(["cp", f"{cid}:/app/telemt", binpath], 60)
            run_docker(["rm", "-f", cid], 15)
            try:
                _os.chmod(binpath, 0o755)
            except Exception:
                pass
    with open(_os.path.join(base, "config.toml"), "w") as fh:
        fh.write(telemt_config(rows, port))
    try:
        _os.chmod(_os.path.join(base, "config.toml"), 0o644)
    except Exception:
        pass


def apply_proxy_config(reason: str = "") -> dict[str, Any]:
    """Recreate the proxy container(s) — one per (port, engine) — with the
    currently active secrets. Official ports run Telegram's image; FakeTLS
    (telemt) ports run telemt with a generated config. This is what makes
    revocation, expiry, port and engine changes real — not panel-only."""
    groups = active_groups()
    real = {k: v for k, v in groups.items() if v}
    if not real:
        # No active subscriptions: the correct end state is no proxy at all.
        ps = run_docker(["ps", "-a", "--format", "{{.Names}}"], 10)
        pat = re.compile(re.escape(config.CONTAINER) + r"(-p\d+|-telemt-p\d+)?$")
        removed: list[str] = []
        for name in (ps.get("stdout") or "").splitlines():
            name = name.strip()
            if name and pat.fullmatch(name):
                run_docker(["rm", "-f", name], 15)
                removed.append(name)
        return {"applied": True, "failed_ports": [], "detail": "no active subscriptions; proxy stopped"
                + (f" (removed: {', '.join(removed)})" if removed else ""), "reason": reason}
    tag = current_tag()
    oks: list[bool] = []
    failed_ports: list[int] = []
    details: list[str] = []
    desired: set[str] = set()
    for (port, engine) in sorted(real):
        rows = real[(port, engine)]
        secs = [r["secret"] for r in rows]
        if engine == "telemt":
            name = telemt_name(port)
            desired.add(name)
            try:
                _write_telemt_dir(port, rows)
            except Exception as exc:
                oks.append(False)
                failed_ports.append(port)
                details.append(f"port {port} telemt config: {exc}"[:160])
                continue
            run_docker(["rm", "-f", name], 15)
            result = run_docker(["run", "-d", "--name", name, "--restart", "unless-stopped",
                                 "-p", f"{publish_port(port, 'telemt')}:{port}", "-v", f"{config.TELEMT_HOST_DIR}/{port}:/app",
                                 config.TELEMT_IMAGE], 60)
        else:
            name = container_for(port)
            desired.add(name)
            args = ["run", "-d", "--name", name, "--restart", "unless-stopped",
                    "-p", f"{publish_port(port, 'official')}:443", "-e", "SECRET=" + ",".join(secs)]
            if tag:
                args += ["-e", f"TAG={tag}"]
            args.append("telegrammessenger/proxy:latest")
            run_docker(["rm", "-f", name], 15)
            result = run_docker(args, 30)
        oks.append(bool(result.get("ok")))
        if not result.get("ok"):
            failed_ports.append(port)
            details.append(f"port {port}: " + redact((result.get("stderr") or result.get("error") or "run failed"))[:160])
    ps = run_docker(["ps", "-a", "--format", "{{.Names}}"], 10)
    pat = re.compile(re.escape(config.CONTAINER) + r"(-p\d+|-telemt-p\d+)?$")
    for name in (ps.get("stdout") or "").splitlines():
        name = name.strip()
        if name and pat.fullmatch(name) and name not in desired:
            run_docker(["rm", "-f", name], 15)
    return {"applied": all(oks), "failed_ports": sorted(set(failed_ports)),
            "detail": ("; ".join(details) if details else "container(s) recreated"), "reason": reason}


def subscription_view(r) -> dict[str, Any]:
    host = public_host()
    base = f"server={host}&port={sub_port(r) or int(config.PROXY_PORT)}"
    engine = sub_engine(r)
    tls_domain = sub_tls_domain(r)
    expired = bool(r["expires_at"] and r["expires_at"] < utc_now())
    status = "expired" if (expired and r["status"] == "active") else r["status"]
    return {"id": r["id"], "name": r["name"], "secret_hint": r["secret"][:6] + "…",
            "created_at": r["created_at"], "expires_at": r["expires_at"] or None,
            "status": status, "note": r["note"],
            "port_name": r["port_name"] or "", "volume_gb": r["volume_gb"] or 0,
            "user_count": r["user_count"] or 1, "ip_limit": r["ip_limit"] or 0,
            "coefficient": r["coefficient"] or 1, "group_id": r["group_id"] or 0, "port": sub_port(r), "engine": engine, "tls_domain": tls_domain,
            "link_secure": ("https://t.me/proxy?" + base + "&secret=ee" + r["secret"] + tls_domain.encode().hex()
                            if engine == "telemt" else f"https://t.me/proxy?{base}&secret=dd{r['secret']}"),
            "link_classic": f"https://t.me/proxy?{base}&secret={r['secret']}"}


def parse_size(text: str) -> float:
    m = re.match(r"([\d.]+)\s*([KMGT]?B)", text.strip(), re.I)
    if not m:
        return 0.0
    mult = {"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[m.group(2).upper()]
    return float(m.group(1)) * mult


def proxy_secrets() -> list[str]:
    """All configured secrets. The official image accepts up to 16 comma-separated secrets."""
    return [part.strip() for part in config.PROXY_SECRET.split(",") if re.fullmatch(r"[0-9a-f]{32}", part.strip())]


# ---------------------------------------------------------------------------
# Connection probe: does this proxy actually work, end to end?
# ---------------------------------------------------------------------------

def _fresh_init() -> bytes:
    """64 random bytes for the obfuscation header, with the spec's
    rejection rules (never look like another protocol's first bytes)."""
    while True:
        init = _secrets.token_bytes(64)
        if init[0] == 0xEF:
            continue
        first = int.from_bytes(init[0:4], "little")
        if first in (0x44414548, 0x54534F50, 0x20544547, 0x4954504F,
                     0x02010316, 0xDDDDDDDD, 0xEEEEEEEE):
            continue
        if int.from_bytes(init[4:8], "little") == 0:
            continue
        return init


def _mtproxy_header(secret: bytes, init: bytes, dc: int = 2):
    """The 64-byte obfuscated2 client header for a dd-secret MTProxy.
    Keys come from the random block, each SHA256-mixed with the secret;
    the tag (0xdddddddd) + DC go at bytes 56..62 of the working copy and
    only the last 8 bytes go on the wire encrypted — with the CTR stream
    already advanced over all 64 bytes, ready for the first frame.
    Returns (wire_header, encryptor, decryptor)."""
    from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
    enc_key = hashlib.sha256(init[8:40] + secret).digest()
    rev = init[8:56][::-1]
    dec_key = hashlib.sha256(rev[:32] + secret).digest()
    enc = Cipher(algorithms.AES(enc_key), modes.CTR(init[40:56])).encryptor()
    dec = Cipher(algorithms.AES(dec_key), modes.CTR(rev[32:48])).decryptor()
    block = bytearray(init)
    block[56:60] = b"\xdd\xdd\xdd\xdd"
    block[60:62] = int(dc).to_bytes(2, "little", signed=True)
    encrypted = enc.update(bytes(block))
    return bytes(block[:56]) + encrypted[56:64], enc, dec


def _recv_exact(sock: socket.socket, n: int) -> bytes:
    buf = b""
    while len(buf) < n:
        chunk = sock.recv(n - len(buf))
        if not chunk:
            raise ConnectionError("connection closed")
        buf += chunk
    return buf


_panel_image_cache: str | None = None


def _panel_image() -> str:
    global _panel_image_cache
    if _panel_image_cache:
        return _panel_image_cache
    host = os.environ.get("HOSTNAME", "")
    if host:
        r = run_docker(["inspect", "-f", "{{.Config.Image}}", host], 10)
        img = (r.get("stdout") or "").strip()
        if r.get("ok") and img:
            _panel_image_cache = img
    return _panel_image_cache or ""


def port_conflict(port: int) -> str | None:
    """Why this custom port cannot be used, or None when it can. A port is
    fine when it is the default port, already belongs to a subscription
    group (a group shares one container), or nothing on the host listens
    on it. The listen check binds the port from a throwaway host-network
    container running the panel's own image — the only view of the host's
    sockets the panel has. When that check itself is unavailable the
    creation is not blocked (the apply step still reports honestly)."""
    try:
        port = int(port)
    except Exception:
        return "invalid port"
    if not port or port == int(config.PROXY_PORT):
        return None
    if config.EDGE_ENABLED and port in (int(config.EDGE_OFFICIAL_PORT), int(config.EDGE_TELEMT_PORT)):
        return f"port {port} is reserved for this server's edge routing"
    with db() as conn:
        rows = conn.execute("SELECT DISTINCT port FROM subscriptions").fetchall()
    if port in {int(r["port"] or 0) for r in rows}:
        return None
    image = _panel_image()
    if not image:
        return None
    r = run_docker(["run", "--rm", "--network", "host", "--entrypoint", "python3",
                    image, "-c",
                    f"import socket; s=socket.socket(); s.bind(('0.0.0.0', {port}))"], 25)
    if r.get("ok"):
        return None
    return f"port {port} is already in use on this server"


def test_proxy_connection(row) -> dict[str, Any]:
    """Probe one subscription row's proxy for real. Verdict codes:
    works (resPQ nonce proof) · tls_ok (TLS answered, telemt) ·
    tcp_fail (nothing listens) · no_reply (connected, no valid DC reply) ·
    bad_secret (row's secret is not 16-byte hex)."""
    engine = sub_engine(row)
    port = sub_port(row) or int(config.PROXY_PORT)
    host = public_host()
    started = time.monotonic()

    def done(ok: bool, level: str, code: str, detail: str) -> dict[str, Any]:
        return {"ok": ok, "level": level, "code": code,
                "latency_ms": int((time.monotonic() - started) * 1000),
                "detail": detail}

    if engine == "telemt":
        try:
            raw = socket.create_connection((host, port), timeout=4)
        except OSError as exc:
            return done(False, "tcp", "tcp_fail", f"TCP connect failed: {exc}")
        try:
            ctx = ssl._create_unverified_context()
            with ctx.wrap_socket(raw, server_hostname=sub_tls_domain(row) or "google.com") as tls:
                return done(True, "tls", "tls_ok", f"TLS handshake answered ({tls.version()})")
        except (ssl.SSLError, OSError) as exc:
            return done(False, "tls", "no_reply", f"TLS handshake failed: {exc}")

    try:
        secret = bytes.fromhex(str(row["secret"] or ""))
        if len(secret) != 16:
            raise ValueError("length")
    except (ValueError, TypeError):
        return done(False, "protocol", "bad_secret", "The stored secret is not a 16-byte hex secret.")
    wire, enc, dec = _mtproxy_header(secret, _fresh_init(), dc=2)
    nonce = _secrets.token_bytes(16)
    msg_id = int(time.time()) << 32
    payload = (b"\x00" * 8 + msg_id.to_bytes(8, "little") + (20).to_bytes(4, "little")
               + bytes.fromhex("f18e7ebe") + nonce)  # req_pq_multi
    padding = _secrets.token_bytes(8)
    # Padded-intermediate framing: the length counts payload + padding,
    # NOT the 4 length bytes themselves (verified against the live proxy;
    # the including-itself variant is silently waited out by the server).
    frame = enc.update((len(payload) + len(padding)).to_bytes(4, "little") + payload + padding)
    try:
        sock = socket.create_connection((host, port), timeout=4)
    except OSError as exc:
        return done(False, "tcp", "tcp_fail", f"TCP connect failed: {exc}")
    try:
        with sock:
            sock.settimeout(6)
            sock.sendall(wire + frame)
            head = dec.update(_recv_exact(sock, 4))
            total = int.from_bytes(head, "little")
            if total < 40 or total > 65536:
                return done(False, "protocol", "no_reply", f"Unexpected first frame length: {total}")
            body = dec.update(_recv_exact(sock, total))
    except (OSError, ConnectionError) as exc:
        return done(False, "protocol", "no_reply", f"No valid Telegram reply: {exc}")
    if body[0:8] != b"\x00" * 8:
        return done(False, "protocol", "no_reply", "Reply is not an unencrypted MTProto message.")
    if int.from_bytes(body[20:24], "little") != 0x05162463:
        return done(False, "protocol", "no_reply", "Reply is not resPQ.")
    if body[24:40] != nonce:
        return done(False, "protocol", "no_reply", "resPQ nonce does not match the probe nonce.")
    return done(True, "protocol", "works", "Telegram answered resPQ with the probe nonce — the proxy and its secret work end to end.")
