from __future__ import annotations

from pydantic import BaseModel


class ActionResult(BaseModel):
    ok: bool
    action: str
    message: str
    timestamp: str
    duration_ms: int
    output: str = ""


class TokenIn(BaseModel):
    name: str = ""


class AdminIn(BaseModel):
    username: str
    password: str
    role: str = "admin"
    quota_gb: float = 0
    permissions: list[str] | None = None


class AdminUpdateIn(BaseModel):
    role: str | None = None
    password: str = ""
    quota_gb: float | None = None
    permissions: list[str] | None = None
    disabled: bool | None = None


class SubscriptionIn(BaseModel):
    name: str
    days: int | None = None
    note: str = ""
    port_name: str = ""
    volume_gb: float = 0
    users: int = 1
    ip_limit: int = 0
    coefficient: float = 1
    active: bool = True
    port: int = 0
    engine: str = "official"
    tls_domain: str = ""


class SettingsIn(BaseModel):
    public_host: str | None = None
    proxy_tag: str | None = None
    telegram_chat_id: str | None = None
    telegram_bot_token: str | None = None
    alerts_enabled: bool | None = None
    notify_events: bool | None = None
    sample_interval: int | None = None
    auto_backup_enabled: bool | None = None
    auto_backup_hours: int | None = None
    auto_backup_keep: int | None = None
    backup_encrypt: bool | None = None


class MeUsernameIn(BaseModel):
    username: str
    current_password: str


class MePasswordIn(BaseModel):
    current_password: str
    new_password: str
