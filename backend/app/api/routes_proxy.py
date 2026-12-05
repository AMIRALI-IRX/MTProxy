from __future__ import annotations

import json
import time
from fastapi import APIRouter, Depends, Request
from fastapi.responses import StreamingResponse
from fastapi import HTTPException
from ..security import require_perm, require_role
from ..utils import redact, utc_now
from typing import Any
from .. import config, engines
from ..db import audit
from ..monitoring import _sysinfo, _traffic_view, build_proxy_links, host_metrics
from ..schemas import ActionResult
from ..security import require_auth

router = APIRouter()


@router.get("/api/v1/proxy/status")
def proxy_status(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.view")
    started = time.monotonic()
    docker_info = engines.run_docker(["info", "--format", "{{.ServerVersion}}"], 5)
    inspect = engines.run_docker(["inspect", "--format", "{{json .State}}", config.CONTAINER], 5)
    state: dict[str, Any] = {}
    if inspect["ok"]:
        try:
            state = json.loads(inspect.get("stdout", "{}"))
        except json.JSONDecodeError:
            pass
    stats = engines.run_docker(["stats", "--no-stream", "--format", "{{json .}}", config.CONTAINER], 5) if state.get("Running") else {"ok": False}
    stats_data: dict[str, Any] = {}
    if stats.get("ok"):
        try:
            stats_data = json.loads(stats.get("stdout", "{}"))
        except json.JSONDecodeError:
            pass
    return {
        "ok": bool(docker_info.get("ok") and inspect.get("ok")),
        "timestamp": utc_now(),
        "duration_ms": round((time.monotonic() - started) * 1000),
        "docker": {"available": bool(docker_info.get("ok")), "version": docker_info.get("stdout", "").strip() or None, "error": docker_info.get("error") or docker_info.get("stderr") or None},
        "container": {"name": config.CONTAINER, "found": bool(inspect.get("ok")), "status": state.get("Status", "not_found"), "running": bool(state.get("Running")), "started_at": state.get("StartedAt"), "finished_at": state.get("FinishedAt"), "exit_code": state.get("ExitCode"), "error": inspect.get("stderr") or inspect.get("error") or None},
        "stats": {"cpu": stats_data.get("CPUPerc"), "memory": stats_data.get("MemUsage"), "memory_percent": stats_data.get("MemPerc"), "network_io": stats_data.get("NetIO"), "block_io": stats_data.get("BlockIO")},
        "traffic": _traffic_view(stats_data),
        "host": host_metrics(),
    }



_host_cpu_prev: dict[str, float] | None = None
_sysinfo_cache: dict[str, Any] | None = None


@router.get("/api/v1/proxy/link")
def proxy_link(username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "proxies.view")
    return {**build_proxy_links(), "timestamp": utc_now()}


@router.get("/api/v1/proxy/logs")
def proxy_logs(lines: int = 100, username: str = Depends(require_auth)) -> dict[str, Any]:
    require_perm(username, "monitoring.view")
    if not 1 <= lines <= 500:
        raise HTTPException(status_code=422, detail="lines must be between 1 and 500.")
    result = engines.run_docker(["logs", "--timestamps", "--tail", str(lines), config.CONTAINER], 10)
    return {"ok": result.get("ok", False), "timestamp": utc_now(), "output": redact((result.get("stdout", "") + "\n" + result.get("stderr", "")).strip()), "error": result.get("error")}


def _logs_text(args: list) -> str:
    result = engines.run_docker(args, 10)
    return redact((result.get("stdout", "") + "\n" + result.get("stderr", "")).strip())


@router.get("/api/v1/proxy/logs/stream")
def proxy_logs_stream(username: str = Depends(require_auth)):
    require_perm(username, "monitoring.view")
    """Server-sent events: an initial tail snapshot, then new log lines as
    they appear (polled from docker with a --since cursor, redacted)."""

    def gen():
        text = _logs_text(["logs", "--timestamps", "--tail", "100", config.CONTAINER])
        lines = [ln for ln in text.split("\n") if ln.strip()]
        last = lines[-1] if lines else ""
        cursor = last.split(" ", 1)[0] if last else ""
        yield "data: " + json.dumps({"output": text}) + "\n\n"
        deadline = time.time() + 600
        beats = 0
        while time.time() < deadline:
            time.sleep(1.5)
            beats += 1
            new: list[str] = []
            if cursor:
                chunk = _logs_text(["logs", "--timestamps", "--since", cursor, config.CONTAINER])
                new = [ln for ln in chunk.split("\n") if ln.strip()] if chunk else []
                if new and new[0] == last:
                    new = new[1:]
            if new:
                last = new[-1]
                cursor = last.split(" ", 1)[0]
                yield "data: " + json.dumps({"output": "\n".join(new)}) + "\n\n"
            elif beats % 10 == 0:
                yield ": hb\n\n"

    return StreamingResponse(gen(), media_type="text/event-stream",
                             headers={"Cache-Control": "no-cache", "X-Accel-Buffering": "no"})


def perform_action(action: str, _: str) -> ActionResult:
    allowed = {"start": ("start", 20), "stop": ("stop", 20), "restart": ("restart", 25)}
    if action not in allowed:
        raise HTTPException(status_code=404, detail="Action is not supported.")
    docker_action, timeout = allowed[action]
    started = time.monotonic()
    result = engines.run_docker([docker_action, config.CONTAINER], timeout)
    duration = round((time.monotonic() - started) * 1000)
    ok = bool(result.get("ok"))
    output = "\n".join(x for x in (result.get("stdout"), result.get("stderr"), result.get("error")) if x).strip()
    return ActionResult(ok=ok, action=action, message=("Action completed successfully." if ok else "Action failed. Review the command output."), timestamp=utc_now(), duration_ms=duration, output=redact(output))


@router.post("/api/v1/proxy/{action}", response_model=ActionResult)
def proxy_action(action: str, request: Request, username: str = Depends(require_auth)) -> ActionResult:
    require_perm(username, "proxies.manage")
    result = perform_action(action, username)
    audit(username, f"proxy.{action}", config.CONTAINER, "ok" if result.ok else "failed", request.client.host if request.client else "")
    return result



# ---------------------------------------------------------------------------
# v3.1 API: admins/RBAC, subscriptions, sponsored TAG, traffic, ports,
# settings, notifications, backups, audit, QR.
# ---------------------------------------------------------------------------
from fastapi.responses import PlainTextResponse, FileResponse, Response
