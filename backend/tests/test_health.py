import sys

import pytest
from fastapi.testclient import TestClient

from app import config, engines, main, notify

client = TestClient(main.app)


def auth():
    return ("testadmin", "test-password-123")


def test_health_is_public_and_versioned():
    response = client.get("/health")
    assert response.status_code == 200
    assert response.json()["ok"] is True
    assert response.json()["version"] == main.APP_VERSION


def test_dashboard_shows_login_page_and_accepts_session(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.get("/")
    assert response.status_code == 200
    assert "Sign in securely" in response.text
    response = client.post("/login", data={"username": "testadmin", "password": "test-password-123"})
    assert response.status_code == 200
    assert "Secure proxy operations console" in response.text
    assert client.get("/logout").status_code == 200


def test_invalid_login_is_rejected(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.post("/login", data={"username": "testadmin", "password": "wrong-password", "lang": "en"})
    assert response.status_code == 401
    assert "Invalid username or password" in response.text
    fa = client.post("/login", data={"username": "testadmin", "password": "wrong-password"})
    assert fa.status_code == 401
    assert "نام کاربری یا رمز عبور اشتباه است" in fa.text


def test_wrong_password_rejected(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    assert client.post("/login", data={"username": "testadmin", "password": "wrong-password"}).status_code == 401


def test_status_requires_auth(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    assert client.get("/api/v1/proxy/status").status_code == 401


def test_logs_lines_validation(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.get("/api/v1/proxy/logs?lines=999", auth=auth())
    assert response.status_code == 422


def test_action_uses_fixed_docker_command(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    calls = []
    monkeypatch.setattr(engines, "run_docker", lambda args, timeout=12: calls.append(args) or {"ok": True, "stdout": "started", "stderr": ""})
    response = client.post("/api/v1/proxy/restart", auth=auth())
    assert response.status_code == 200
    assert response.json()["ok"] is True
    assert calls == [["restart", main.CONTAINER]]


def test_unsupported_action_is_rejected(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.post("/api/v1/proxy/arbitrary-command", auth=auth())
    assert response.status_code == 404


def test_secret_redaction(monkeypatch):
    monkeypatch.setattr(config, "PANEL_PASSWORD", "very-secret-password")
    assert "very-secret-password" not in main.redact("failed with very-secret-password")


def test_link_requires_auth(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    assert client.get("/api/v1/proxy/link").status_code == 401


def test_link_built_from_active_subscriptions(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    monkeypatch.setattr(config, "PUBLIC_HOST", "203.0.113.10")
    monkeypatch.setattr(config, "PROXY_PORT", "8443")
    monkeypatch.setattr(config, "PROXY_SECRET", "e" * 32)  # legacy env secret must NOT leak into links
    data = client.get("/api/v1/proxy/link", auth=auth()).json()
    assert data["secret_count"] == 0 and data["links"] == [] and data["ok"] is False
    a = client.post("/api/v1/subscriptions", json={"name": "link-a"}, auth=auth())
    b = client.post("/api/v1/subscriptions", json={"name": "link-b"}, auth=auth())
    assert a.status_code == 200 and b.status_code == 200
    sec_a = a.json()["subscription"]["link_classic"].split("secret=")[1]
    sec_b = b.json()["subscription"]["link_classic"].split("secret=")[1]
    data = client.get("/api/v1/proxy/link", auth=auth()).json()
    assert data["ok"] is True and data["secret_count"] == 2
    assert data["links"][0]["secure"].endswith("secret=dd" + sec_a)
    assert data["links"][0]["classic"].endswith("secret=" + sec_a)
    assert data["links"][1]["secure"].endswith("secret=dd" + sec_b)
    assert "server=203.0.113.10" in data["links"][0]["secure"]
    assert "port=8443" in data["links"][0]["secure"]
    # The sponsored hint points at the same live secret, not the legacy env one.
    info = client.get("/api/v1/sponsored", auth=auth()).json()
    assert info["first_secret_hint"] == sec_a[:6] + "…"
    # Suspending one subscription removes its secret from the links.
    sid_a = a.json()["subscription"]["id"]
    client.post(f"/api/v1/subscriptions/{sid_a}/suspend", auth=auth())
    data = client.get("/api/v1/proxy/link", auth=auth()).json()
    assert data["secret_count"] == 1
    assert data["links"][0]["classic"].endswith("secret=" + sec_b)


def test_link_reports_missing_public_host(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    monkeypatch.setattr(config, "PROXY_SECRET", "a" * 32)
    monkeypatch.setattr(config, "PUBLIC_HOST", "")
    response = client.get("/api/v1/proxy/link", auth=auth())
    assert response.status_code == 200
    assert response.json()["ok"] is False
    assert response.json()["host_configured"] is False


def test_redaction_covers_every_secret_in_list(monkeypatch):
    monkeypatch.setattr(config, "PANEL_PASSWORD", "pw-not-in-output")
    monkeypatch.setattr(config, "PROXY_SECRET", "a" * 32 + "," + "b" * 32)
    out = main.redact("leaked " + "a" * 32 + " and " + "b" * 32)
    assert "a" * 32 not in out and "b" * 32 not in out


# ---------------- v3.1 platform features ----------------

def _fresh_db(main, monkeypatch, tmp_path):
    monkeypatch.setattr(config, "DB_PATH", str(tmp_path / "panel.db"))
    main.init_db()
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")


def _capture_docker(main, monkeypatch, ps_line=None):
    calls = []
    def fake(args, timeout=12):
        calls.append(args)
        if args and args[0] == "ps" and ps_line:
            return {"ok": True, "stdout": ps_line, "stderr": ""}
        return {"ok": True, "stdout": "", "stderr": ""}
    monkeypatch.setattr(engines, "run_docker", fake)
    return calls


def test_rbac_read_only_cannot_act(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    r = client.post("/api/v1/admins", json={"username": "viewer1", "password": "viewer-pass-123", "role": "read_only"}, auth=auth())
    assert r.status_code == 200
    assert client.get("/api/v1/proxy/status", auth=("viewer1", "viewer-pass-123")).status_code == 200
    assert client.post("/api/v1/proxy/start", auth=("viewer1", "viewer-pass-123")).status_code == 403
    assert client.get("/api/v1/admins", auth=("viewer1", "viewer-pass-123")).status_code == 403


def test_db_admin_can_login_via_form(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    client.post("/api/v1/admins", json={"username": "boss1", "password": "boss-pass-1234", "role": "admin"}, auth=auth())
    r = client.post("/login", data={"username": "boss1", "password": "boss-pass-1234"})
    assert r.status_code == 200
    assert "Secure proxy operations console" in r.text


def test_subscription_create_and_suspend_apply_real_secrets(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch)
    monkeypatch.setattr(config, "PUBLIC_HOST", "203.0.113.10")
    a = client.post("/api/v1/subscriptions", json={"name": "customer-a", "days": 30}, auth=auth())
    b = client.post("/api/v1/subscriptions", json={"name": "customer-b"}, auth=auth())
    assert a.status_code == 200 and a.json()["apply"]["applied"] is True
    secret_a = a.json()["subscription"]["link_classic"].split("secret=")[1]
    secret_b = b.json()["subscription"]["link_classic"].split("secret=")[1]
    run_args = [c for c in calls if c and c[0] == "run"][-1]
    assert f"SECRET={secret_a},{secret_b}" in run_args
    sid_a = a.json()["subscription"]["id"]
    s = client.post(f"/api/v1/subscriptions/{sid_a}/suspend", auth=auth())
    assert s.json()["apply"]["applied"] is True
    run_args = [c for c in calls if c and c[0] == "run"][-1]
    assert f"SECRET={secret_b}" in run_args and secret_a not in ",".join(run_args)


def test_sponsored_tag_applied_and_validated(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch)
    client.post("/api/v1/subscriptions", json={"name": "taguser"}, auth=auth())
    tag = "ab" * 16
    r = client.put("/api/v1/settings", json={"proxy_tag": tag}, auth=auth())
    assert r.status_code == 200 and r.json()["apply"]["applied"] is True
    run_args = [c for c in calls if c and c[0] == "run"][-1]
    assert f"TAG={tag}" in run_args
    assert client.put("/api/v1/settings", json={"proxy_tag": "not-a-tag"}, auth=auth()).status_code == 422
    info = client.get("/api/v1/sponsored", auth=auth())
    assert info.status_code == 200 and info.json()["tag_configured"] is True


def test_settings_public_host_override_used_in_links(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    client.put("/api/v1/settings", json={"public_host": "198.51.100.7"}, auth=auth())
    client.post("/api/v1/subscriptions", json={"name": "hostcheck"}, auth=auth())
    lst = client.get("/api/v1/subscriptions", auth=auth()).json()
    assert "server=198.51.100.7" in lst["subscriptions"][0]["link_secure"]


def test_traffic_export_and_ports_conflict(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    ps = '{"Names":"mtproxy-pro","Ports":"0.0.0.0:8443->443/tcp","Status":"Up 1h"}'
    _capture_docker(main, monkeypatch, ps_line=ps)
    main.sample_once()
    csv_r = client.get("/api/v1/traffic/export.csv", auth=auth())
    assert csv_r.status_code == 200 and "net_in_bytes" in csv_r.text
    ports = client.get("/api/v1/ports?check=8443", auth=auth()).json()
    assert ports["check"]["conflict"] is True
    ports2 = client.get("/api/v1/ports?check=9999", auth=auth()).json()
    assert ports2["check"]["conflict"] is False


def test_backup_create_list_download(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    r = client.post("/api/v1/backups", auth=auth())
    assert r.status_code == 200 and len(r.json()["sha256"]) == 64
    name = r.json()["name"]
    lst = client.get("/api/v1/backups", auth=auth()).json()
    assert any(b["name"] == name for b in lst["backups"])
    assert client.get(f"/api/v1/backups/{name}/download", auth=auth()).status_code == 200
    d = client.delete(f"/api/v1/backups/{name}", auth=auth())
    assert d.status_code == 200 and d.json()["ok"] is True
    lst2 = client.get("/api/v1/backups", auth=auth()).json()
    assert not any(b["name"] == name for b in lst2["backups"])
    assert client.delete(f"/api/v1/backups/{name}", auth=auth()).status_code == 404
    assert client.delete("/api/v1/backups/..%2Fpanel.db", auth=auth()).status_code in (404, 422)


def test_qr_removed(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    a = client.post("/api/v1/subscriptions", json={"name": "noqr"}, auth=auth())
    sid = a.json()["subscription"]["id"]
    assert client.get(f"/api/v1/proxy/qr/{sid}", auth=auth()).status_code == 404


def test_plan_fields_and_multiuser(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "planuser", "days": 60, "port_name": "port-1", "volume_gb": 50,
        "users": 2, "ip_limit": 2, "coefficient": 1.5})
    assert r.status_code == 200, r.text
    subs = r.json()["subscriptions"]
    assert len(subs) == 2
    assert subs[0]["link_secure"] != subs[1]["link_secure"]
    for v in subs:
        assert v["port_name"] == "port-1" and v["volume_gb"] == 50
        assert v["user_count"] == 2 and v["ip_limit"] == 2 and v["coefficient"] == 1.5
        assert v["expires_at"] and v["group_id"] == subs[0]["id"]
    listed = client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"]
    assert len([x for x in listed if x["name"].startswith("planuser")]) == 2
    bad = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "badcoef", "coefficient": 0})
    assert bad.status_code == 422


def test_domain_host_used_in_links(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.put("/api/v1/settings", json={"public_host": "proxy.example.com"}, auth=auth())
    assert r.status_code == 200
    a = client.post("/api/v1/subscriptions", json={"name": "domainuser"}, auth=auth())
    assert "server=proxy.example.com" in a.json()["subscription"]["link_secure"]
    info = client.get("/api/v1/sponsored", auth=auth()).json()
    assert info["registration_server"] == "proxy.example.com"
    assert any("Domain instead of IP" in step for step in info["steps"])


def test_login_page_i18n_script_and_font_are_consistent():
    response = client.get("/")
    assert response.status_code == 200
    # Vazirmatn is embedded so Persian renders with a real bold font everywhere
    assert "@font-face" in response.text and "Vazirmatn" in response.text
    # the login dictionary is named LI; applyLang must read LI (an I18N reference crashes the script)
    assert "if(LI[l]" in response.text
    assert "I18N" not in response.text


def test_dashboard_menu_contains_logout_and_pages(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.post("/login", data={"username": "testadmin", "password": "test-password-123"})
    assert response.status_code == 200
    text = response.text
    assert "@font-face" in text and "Vazirmatn" in text
    menu = text.split('id="drawer"', 1)[1].split("</nav>", 1)[0]
    assert 'href="/logout"' in menu  # logout lives inside the hamburger menu
    assert text.count('href="/logout"') == 1  # and nowhere else (not in the header)
    for page in ("home", "subs", "sponsored", "traffic", "admins", "settings", "backups", "audit", "ports"):
        assert f'data-page="{page}"' in text
        assert f'data-nav="{page}"' in text
    assert "function showView" in text and "VIEW_LOADERS" in text


def test_dashboard_defines_admin_label_tables(monkeypatch):
    # Regression (broken 0.5.2-0.6.0, fixed 0.6.1): a line-replacement edit
    # silently dropped the ROLE_LABELS / PERM_LABELS consts and the ADM /
    # AF_EDIT declarations from dashboard.js; the Admins section then showed
    # "خطا: ROLE_LABELS is not defined" even though the API was healthy.
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    response = client.post("/login", data={"username": "testadmin", "password": "test-password-123"})
    assert response.status_code == 200
    text = response.text
    assert "const ROLE_LABELS=" in text
    assert "const PERM_LABELS=" in text
    assert "let ADM=" in text and "let AF_EDIT=" in text


def test_theme_system_and_svg_drawer(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    login = client.get("/")
    assert "body.light{color-scheme:light" in login.text  # login page is theme-aware too
    response = client.post("/login", data={"username": "testadmin", "password": "test-password-123"})
    text = response.text
    # real dual-theme variable system (the old [data-theme=light] selector never matched anything)
    assert "body.light{color-scheme:light" in text
    assert "data-theme" not in text
    assert "background:var(--card)" in text
    # slide-in drawer navigation with backdrop, SVG icons only (no emoji)
    assert 'id="drawer"' in text and 'id="backdrop"' in text
    assert text.count("<svg") >= 12
    for emoji in ("🏠", "👥", "📣", "📊", "⚙", "💾", "📜", "🔌", "🌐", "🚪"):
        assert emoji not in text


def test_project_name_is_mtproxy(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    assert client.get("/health").json()["service"] == "MTProxy"
    client.get("/logout")
    login = client.get("/")
    assert "<title>Sign in — MTProxy</title>" in login.text
    assert "MTProxy Pro" not in login.text
    dash = client.post("/login", data={"username": "testadmin", "password": "test-password-123"})
    assert "<title>MTProxy — Operations Console</title>" in dash.text
    assert "MTProxy Pro" not in dash.text


def test_sponsored_steps_are_bilingual(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    fa = client.get("/api/v1/sponsored?lang=fa", auth=auth())
    assert fa.status_code == 200
    assert "تلگرام را باز کنید" in fa.json()["steps"][0]
    en = client.get("/api/v1/sponsored", auth=auth())
    assert "Open Telegram" in en.json()["steps"][0]


def test_subscription_accepts_persian_customer_name(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    r = client.post("/api/v1/subscriptions", json={"name": "مشتری آزمایشی", "days": 30}, auth=auth())
    assert r.status_code == 200
    names = [row["name"] for row in client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"]]
    assert "مشتری آزمایشی" in names


def test_create_proxy_modal_markup(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert 'id="subModalBack"' in text and 'id="subDoneView"' in text
    assert 'onclick="openSubModal()"' in text
    assert "alert(" not in text  # professional toasts instead of browser alerts
    assert "function toast" in text


def test_monitoring_pack_markup(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert 'data-i18n="mon_title"' in text
    assert 'id="hcpuBar"' in text and 'id="hmemBar"' in text and 'id="hdiskBar"' in text
    assert 'id="hup"' in text
    assert "function tickUptime" in text


def test_header_has_no_clock_pill(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert 'id="fresh"' not in text
    assert "show('fresh'" not in text


def test_monitoring_header_only_on_home(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert ".mon-head.active{display:flex}" in text
    assert ".mon-head{display:flex" not in text


def test_uniform_card_system(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert ".grid .card{height:100%" not in text  # cards size to content (v3.19.0, no dead space)
    # Compact passes (v3.16.2, v3.19.0): one card padding (15px), no
    # forced min-heights or stretched equal rows.
    assert "border-radius:var(--r-lg);padding:15px" in text
    assert "min-height:138px" not in text


def test_plan_fields_in_modal(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for fid in ('id="subVol"', 'id="subUsers"', 'id="subIps"', 'id="subCoef"', 'id="doneLinks"'):
        assert fid in text, fid
    assert "doneQr" not in text and "/api/v1/proxy/qr" not in text and "qrbox" not in text


def test_no_extra_note_texts(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for key in ("subsNote", "domainNote", "d_controls_note", "d_links_note", "d_bak_note", "d_spon_note", "d_warn", "d_bind"):
        assert f'data-i18n="{key}"' not in text, key


def test_edit_subscription_group(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "editme", "days": 30, "users": 2, "volume_gb": 10, "coefficient": 1})
    first = r.json()["subscriptions"][0]
    put = client.put(f"/api/v1/subscriptions/{first['id']}", auth=auth(), json={
        "name": "edited", "days": 45, "users": 3, "volume_gb": 80, "ip_limit": 5,
        "coefficient": 2.5, "port_name": "p9"})
    assert put.status_code == 200, put.text
    subs = put.json()["subscriptions"]
    assert len(subs) == 3 and all(v["volume_gb"] == 80 and v["user_count"] == 3 for v in subs)
    assert [v["name"] for v in subs] == ["edited - 1", "edited - 2", "edited - 3"]
    down = client.put(f"/api/v1/subscriptions/{first['id']}", auth=auth(), json={
        "name": "edited", "users": 1, "volume_gb": 80})
    assert len(down.json()["subscriptions"]) == 1
    assert down.json()["subscriptions"][0]["name"] == "edited"
    listed = client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"]
    assert len([v for v in listed if v["name"].startswith("edited")]) == 1


def test_edit_button_replaces_renew(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert "openEdit(" in text and 'id="editModalBack"' in text
    # Subscription ROWS carry no renew button (Edit replaced it in v3.10.0);
    # quick renew lives only in the home attention card (v3.16.0).
    i = text.index("function renderSubs(){")
    row_fn = text[i:text.index("function copyLink(", i)]
    assert "renewSub(" not in row_fn and "openEdit(" in row_fn


def test_zwnj_names_and_strict_grid(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "نام‌دار", "users": 1})
    assert r.status_code == 200, r.text
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert "grid-template-columns:repeat(2,minmax(0,1fr))" in text and "repeat(4,minmax(0,1fr))" in text


def test_active_switch_create_and_edit(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "offuser", "active": False})
    assert r.status_code == 200 and r.json()["subscription"]["status"] == "suspended"
    sid = r.json()["subscription"]["id"]
    put = client.put(f"/api/v1/subscriptions/{sid}", auth=auth(), json={"name": "offuser", "active": True})
    assert put.json()["subscriptions"][0]["status"] == "active"
    put2 = client.put(f"/api/v1/subscriptions/{sid}", auth=auth(), json={"name": "offuser", "active": False})
    assert put2.json()["subscriptions"][0]["status"] == "suspended"


def test_switch_markup_and_no_row_suspend(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert 'id="subActive"' in text and 'id="edActive"' in text and 'class="switch"' in text
    i = text.index("function renderSubs(){")
    line = text[i:text.index("function copyLink(", i)]
    assert "subOp('+x.id+',\'suspend" not in line and "reactivate" not in line and "openEdit(" in line


def test_edit_modal_i18n_position_and_single_name(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert text.index('id="editModalBack"') < text.index("const I18N")
    assert 'id="subPort"' not in text and 'id="edPort"' not in text


def test_port_selection_per_port_container(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "porty", "port": 9443})
    assert r.status_code == 200, r.text
    v = r.json()["subscription"]
    assert v["port"] == 9443 and "port=9443" in v["link_secure"]
    runs = [c for c in calls if c and c[0] == "run"]
    assert any("mtproxy-pro-p9443" in c and "9443:443" in c for c in runs), runs
    bad = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "badport", "port": 80})
    assert bad.status_code == 422
    put = client.put(f"/api/v1/subscriptions/{v['id']}", auth=auth(), json={"name": "porty", "port": 9555})
    assert put.json()["subscriptions"][0]["port"] == 9555
    runs2 = [c for c in calls if c and c[0] == "run"]
    assert any("mtproxy-pro-p9555" in c for c in runs2)


def test_cleanup_never_touches_panel_container(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch,
                            ps_line="mtproxy-pro-panel\nmtproxy-pro\nmtproxy-pro-p9999\n")
    r = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "guarded"})
    assert r.status_code == 200 and r.json()["apply"]["applied"] is True
    removed = [c[2] for c in calls if c[:2] == ["rm", "-f"]]
    assert "mtproxy-pro-p9999" in removed
    assert "mtproxy-pro-panel" not in removed


def test_header_only_hamburger(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    header = text[text.index("<header>"):text.index("</header>")]
    assert 'id="menuBtn"' in header and "<h1>" not in header and 'class="brand"' not in header
    assert 'id="drawer"' in text and "menu-title" in text


def test_telemt_engine_links_and_container(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch)
    monkeypatch.setattr(config, "TELEMT_HOST_DIR", str(tmp_path / "telemt"))
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "tlsuser", "engine": "telemt", "port": 9443})
    assert r.status_code == 200, r.text
    v = r.json()["subscription"]
    assert v["engine"] == "telemt" and v["tls_domain"] in main.TLS_DOMAIN_POOL
    assert v["link_secure"].split("secret=")[1].startswith("ee")
    assert v["link_secure"].split("secret=")[1].endswith(v["tls_domain"].encode().hex())
    runs = [c for c in calls if c and c[0] == "run"]
    assert any(any("telemt-p9443" in a for a in c) and any("9443:9443" in a for a in c) for c in runs), runs
    cfg = (tmp_path / "telemt" / "9443" / "config.toml").read_text()
    assert "tls = true" in cfg and 'tls_domain = "' + v["tls_domain"] + '"' in cfg
    bad = client.post("/api/v1/subscriptions", auth=auth(), json={"name": "badeng", "engine": "nope"})
    assert bad.status_code == 422


# ---------------- v3.13.x features ----------------

def test_health_checks(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    assert TestClient(main.app).get("/api/v1/health-checks").status_code == 401
    r = client.get("/api/v1/health-checks", auth=auth())
    assert r.status_code == 200
    keys = {c["key"] for c in r.json()["checks"]}
    assert keys == {"database", "docker", "container", "port", "instances", "disk", "backup"}
    assert r.json()["overall"] in ("ok", "warn", "fail")
    # /api/v1/admins/me returned in v3.20.0 as the My-account endpoint (not 2FA):
    me = client.get("/api/v1/admins/me", auth=auth())
    assert me.status_code == 200 and me.json()["username"] == auth()[0]


def test_auto_backup_settings_roundtrip(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.put("/api/v1/settings", json={"auto_backup_enabled": True, "auto_backup_hours": 12,
                                             "auto_backup_keep": 5}, auth=auth())
    assert r.status_code == 200
    st = client.get("/api/v1/settings", auth=auth()).json()
    assert st["auto_backup_enabled"] is True and st["auto_backup_hours"] == 12
    assert st["auto_backup_keep"] == 5
    b = client.post("/api/v1/backups", auth=auth())
    assert b.status_code == 200 and b.json()["name"].endswith(".zip")


def test_free_distribution_removed(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    assert client.get("/free").status_code == 404
    assert client.get("/free.json").status_code == 404
    assert client.get("/free.txt").status_code == 404
    assert client.get("/api/v1/free-pool", auth=auth()).status_code == 404
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert 'data-nav="free"' not in text
    assert 'data-nav="health"' in text


def test_two_factor_fully_removed(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    fresh = TestClient(main.app)
    # The login page no longer asks for a 2FA code.
    page = fresh.get("/login")
    assert page.status_code == 200
    assert 'name="totp"' not in page.text and "l_totp" not in page.text
    # The TOTP endpoints are gone.
    assert fresh.post("/api/v1/admins/me/totp/setup", auth=auth()).status_code == 404
    assert fresh.post("/api/v1/admins/me/totp/enable", json={"code": "123456"}, auth=auth()).status_code == 404
    assert fresh.post("/api/v1/admins/me/totp/disable", json={"code": "123456"}, auth=auth()).status_code == 404
    # The admins API exposes no 2FA state.
    client.post("/api/v1/admins", json={"username": "plain1", "password": "plain-pass-123", "role": "admin"}, auth=auth())
    lst = client.get("/api/v1/admins", auth=auth()).json()
    assert all("totp_enabled" not in a for a in lst["admins"])
    # A DB admin logs in with username + password only; the dashboard carries no 2FA UI.
    r = fresh.post("/login", data={"username": "plain1", "password": "plain-pass-123"})
    assert r.status_code == 200
    assert "Secure proxy operations console" in r.text
    assert "totp" not in r.text.lower()


@pytest.mark.skipif(sys.platform == "win32", reason="host metrics are read from /proc (Linux only)")
def test_status_includes_real_host_metrics(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r1 = client.get("/api/v1/proxy/status", auth=auth())
    assert r1.status_code == 200
    host = r1.json()["host"]
    assert host["cores"] >= 1
    assert host["mem_total"] > 0 and 0 <= host["mem_percent"] <= 100
    assert host["disk_total"] > 0 and 0 <= host["disk_percent"] <= 100
    assert host["uptime_seconds"] > 0
    r2 = client.get("/api/v1/proxy/status", auth=auth())
    assert r2.json()["host"]["cpu_percent"] is not None
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for el in ('id="hcpu"', 'id="hmem"', 'id="hdisk"', 'id="hup"', 'data-i18n="mon_cpu"', 'data-i18n="mon_disk"'):
        assert el in text


@pytest.mark.skipif(sys.platform == "win32", reason="host sampling reads /proc (Linux only)")
def test_host_history_and_sysinfo(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    client.get("/api/v1/proxy/status", auth=auth())  # primes the CPU sampler
    main.sample_once()
    hist = client.get("/api/v1/host/history", auth=auth())
    assert hist.status_code == 200
    pts = hist.json()["samples"]
    assert len(pts) >= 1 and pts[-1]["host_mem"] is not None
    st = client.get("/api/v1/proxy/status", auth=auth()).json()
    assert st["host"]["kernel"]  # real kernel string on Linux
    assert "cpu_model" in st["host"]
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for marker in ('id="hostChart"', 'data-i18n="mon_chart"', 'id="outputJson"',
                   'data-i18n="tech_details"', 'id="sysLine"', 'drawHostChart'):
        assert marker in text


def test_status_traffic_and_home_cards(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    st = client.get("/api/v1/proxy/status", auth=auth()).json()
    assert "traffic" in st
    for k in ("down_bytes", "up_bytes", "down_rate", "up_rate"):
        assert k in st["traffic"]
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for marker in ('id="tdown"', 'id="tup"', 'data-i18n="mon_down"', 'data-i18n="mon_up"'):
        assert marker in text


def test_android_button_sizing_css(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for marker in (".btn{display:inline-flex", "min-height:44px",
                   ".toolbar .actions{display:grid",
                   "grid-template-columns:repeat(2,minmax(0,1fr))",
                   ".chips{display:grid", ".modal-actions .btn{flex:1",
                   ".toolbar>.btn{width:100%;min-height:48px}"):
        assert marker in text
    assert ".actions button{flex:1}" not in text


def test_logging_system_layout(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    # Service logs no longer live on the home page; they are in the logging view.
    home_chunks = [c for c in text.split('<section') if 'data-page="home"' in c[:120]]
    assert not any('id="logs"' in c for c in home_chunks)
    for marker in ('data-i18n="log_tab_service"', 'data-i18n="log_tab_audit"',
                   'id="logLines"', 'id="logAuto"', 'id="logPaneSvc"', 'id="logPaneAud"',
                   "audit:'loadLogging'", 'function logTab('):
        assert marker in text
    assert "لاگ رویدادها" in text


def test_professional_overview_ui(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    for marker in ('id="ovTotal"', 'id="ovActive"', 'id="ovSoon"', 'id="ovAttn"',
                   'id="attnCard"', 'id="attnList"', 'data-i18n="ov_title"',
                   'id="subSearch"', 'id="subFilter"', 'function renderSubs(',
                   'function renderOverview(', 'function renewSub(', 'function copyLink(',
                   'loadOverview();'):
        assert marker in text


def test_monitoring_cards_two_per_row(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert ".grid.mongrid{grid-template-columns:repeat(2,minmax(0,1fr))" in text


def test_overview_on_subs_page_and_compact_cards(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    chunks = text.split("<section")
    ov = [c for c in chunks if 'id="ovTotal"' in c]
    assert ov and 'data-page="subs"' in ov[0][:160]
    home = [c for c in chunks if 'data-page="home"' in c[:160]]
    assert not any("ovsec" in c for c in home)
    attn = [c for c in chunks if 'id="attnCard"' in c]
    assert attn and 'data-page="home"' in attn[0][:160]
    assert "min-height:138px" not in text  # no forced stat-card heights


def test_stat_card_header_layout(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    text = client.post("/login", data={"username": "testadmin", "password": "test-password-123"}).text
    assert text.count('class="stat-head"') == 6
    assert 'class="stat-main"' not in text
    assert ".stat-head{display:flex;align-items:center" in text


def test_login_theme_variables(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    # Check the login template directly (immune to earlier tests' session).
    text = main.LOGIN_HTML
    assert "background:var(--bg)" in text  # flat page background (v3.17.0)
    assert "background:var(--card)" in text  # flat card
    assert "#0d1015,#08090c" not in text and "#171b23,#11141a" not in text
    assert "--cardshadow" in text


def test_all_ui_handlers_defined(monkeypatch, tmp_path):
    """Every onclick/onchange handler named in the dashboard markup must be
    defined in the script — v3.16.0 lost swState/engSync this way and the
    Create/Edit proxy buttons silently died."""
    import re as _re
    _fresh_db(main, monkeypatch, tmp_path)
    text = main.DASHBOARD_HTML
    names = set(_re.findall(r'on(?:click|change|input)="([A-Za-z_]\w*)\(', text)) - {"if"}
    missing = [n for n in sorted(names)
               if ("function " + n + "(") not in text
               and ("window." + n + " =") not in text
               and (n + " = function") not in text]
    assert missing == [], f"undefined handlers: {missing}"
    assert "function swState(" in text and "function engSync(" in text


def test_v317_design_and_subs_page(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    text = main.DASHBOARD_HTML
    assert "linear-gradient(145deg" not in text
    assert "radial-gradient(1100px" not in text
    # Morphing Glass 2.0 (0.3.0): the owner reversed the old no-glass order
    # himself — frosted surfaces and the bigger radius scale are the design now.
    assert "backdrop-filter:blur(14px)" in text
    assert "--r-lg:18px" in text
    assert 'class="badge ' in text and ".badge.ok{" in text
    assert 'class="empty"' in text
    assert ".modal-actions{position:sticky" in text


def test_audit_filters(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    main.audit("alice", "subscription.create", "cust-a", "ok", "1.1.1.1")
    main.audit("bob", "login.failed", "", "denied", "2.2.2.2")
    main.audit("alice", "backup.create", "b1", "ok", "1.1.1.1")
    allr = client.get("/api/v1/audit", auth=auth()).json()["entries"]
    assert len(allr) == 3
    byq = client.get("/api/v1/audit", params={"q": "alice"}, auth=auth()).json()["entries"]
    assert len(byq) == 2 and all(e["actor"] == "alice" for e in byq)
    byres = client.get("/api/v1/audit", params={"result": "denied"}, auth=auth()).json()["entries"]
    assert len(byres) == 1 and byres[0]["actor"] == "bob"
    both = client.get("/api/v1/audit", params={"q": "backup", "result": "ok"}, auth=auth()).json()["entries"]
    assert len(both) == 1 and both[0]["action"] == "backup.create"
    text = main.DASHBOARD_HTML
    assert 'id="logQ"' in text and 'id="audQ"' in text and "function renderLogs(" in text


def test_delete_last_subscription_stops_proxy(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch, ps_line="mtproxy-pro\nmtproxy-pro-panel\n")
    created = client.post("/api/v1/subscriptions", json={"name": "only-one", "users": 1}, auth=auth())
    assert created.status_code == 200
    sub_id = created.json()["subscription"]["id"]
    calls.clear()
    deleted = client.post(f"/api/v1/subscriptions/{sub_id}/delete", auth=auth())
    assert deleted.status_code == 200
    assert deleted.json()["apply"]["applied"] is True
    rm_calls = [c for c in calls if c[:2] == ["rm", "-f"]]
    assert ["rm", "-f", "mtproxy-pro"] in rm_calls
    assert ["rm", "-f", "mtproxy-pro-panel"] not in rm_calls
    assert client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"] == []


def test_v319_compact_spacing(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    text = main.DASHBOARD_HTML
    assert "grid-auto-rows:auto" in text and "grid-auto-rows:1fr" not in text
    assert "border-radius:var(--r-lg);padding:15px" in text
    assert "th,td{padding:8px 10px" in text

def test_v3200_aligned_cards_no_dead_space():
    # monitoring rows stretch (aligned edges) while the stat sub-line is
    # pinned to the card's bottom, so no empty pit remains under it
    text = main.DASHBOARD_HTML
    assert "align-items:stretch" in text
    # v0.0.2: free space spreads evenly between the card's rows
    assert "justify-content:space-between" in text
    # an already-open tab self-updates after a deploy (version polled via /health)
    assert "window._bv" in text and "location.reload()" in text

def test_v3200_change_own_username_and_password(monkeypatch, tmp_path):
    client.cookies.clear()  # shared TestClient may carry an earlier form-login cookie; session auth would shadow basic auth
    _fresh_db(main, monkeypatch, tmp_path)
    client.post("/api/v1/admins", json={"username": "boss2", "password": "boss-pass-1234", "role": "admin"}, auth=auth())
    me = ("boss2", "boss-pass-1234")
    assert client.get("/api/v1/admins/me", auth=me).json()["username"] == "boss2"
    # wrong current password is rejected for both changes
    assert client.put("/api/v1/admins/me/password", json={"current_password": "nope-nope-nope", "new_password": "new-pass-12345"}, auth=me).status_code == 403
    assert client.put("/api/v1/admins/me/username", json={"username": "boss3", "current_password": "nope-nope-nope"}, auth=me).status_code == 403
    # too-short new password rejected
    assert client.put("/api/v1/admins/me/password", json={"current_password": "boss-pass-1234", "new_password": "short"}, auth=me).status_code == 422
    # change password: old stops working, new works
    r = client.put("/api/v1/admins/me/password", json={"current_password": "boss-pass-1234", "new_password": "new-pass-12345"}, auth=me)
    assert r.status_code == 200
    assert client.get("/api/v1/admins/me", auth=me).status_code == 401
    me = ("boss2", "new-pass-12345")
    assert client.get("/api/v1/admins/me", auth=me).status_code == 200
    # change username: old name stops working, new name works
    r = client.put("/api/v1/admins/me/username", json={"username": "boss3", "current_password": "new-pass-12345"}, auth=me)
    assert r.status_code == 200 and r.json()["relogin"] is True
    assert client.get("/api/v1/admins/me", auth=me).status_code == 401
    assert client.get("/api/v1/admins/me", auth=("boss3", "new-pass-12345")).json()["username"] == "boss3"

def test_v3200_myaccount_i18n_in_both_dicts():
    text = main.DASHBOARD_HTML
    assert 'admins:"ادمین‌های پنل و نقش‌ها",myacc:"حساب کاربری من"' in text
    assert 'admins:"Panel admins & roles",myacc:"My account"' in text

def test_v3201_myaccount_professional_layout():
    text = main.DASHBOARD_HTML
    assert 'class="megrid"' in text and 'class="meava" id="meAva"' in text
    assert 'id="meRole"' in text and 'data-i18n="l_newuser"' in text
    assert 'data-i18n="h_passmin"' in text and 'id="meNote"' in text
    # new label keys landed in BOTH dicts (after each dict's myacc entry)
    assert 'myacc:"حساب کاربری من",l_newuser:"نام کاربری جدید"' in text
    assert 'myacc:"My account",l_newuser:"New username"' in text

def test_v3210_seed_runs_once_only(monkeypatch, tmp_path):
    monkeypatch.setattr(config, "PROXY_SECRET", "ab" * 16)
    _fresh_db(main, monkeypatch, tmp_path)
    with main.db() as conn:
        rows = conn.execute("SELECT name FROM subscriptions").fetchall()
    assert [r["name"] for r in rows] == ["user-1"]  # first-boot migration still works
    with main.db() as conn:
        conn.execute("DELETE FROM subscriptions")
    main.init_db()  # panel restart with an emptied table must NOT resurrect it
    with main.db() as conn:
        assert conn.execute("SELECT COUNT(*) AS c FROM subscriptions").fetchone()["c"] == 0


def test_v3210_event_notifications(monkeypatch, tmp_path):
    client.cookies.clear()
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.put("/api/v1/settings", json={"telegram_bot_token": "123456:FAKE-TEST-TOKEN",
                                             "telegram_chat_id": "424242", "notify_events": True}, auth=auth())
    assert r.status_code == 200
    st = client.get("/api/v1/settings", auth=auth()).json()
    assert st["telegram_token_configured"] is True and st["notify_events"] is True
    sent = []
    monkeypatch.setattr(notify, "send_telegram", lambda text: sent.append(text) or {"sent": True, "detail": "ok"})
    a = client.post("/api/v1/subscriptions", json={"name": "notify-customer", "days": 30}, auth=auth())
    assert a.status_code == 200 and any("notify-customer" in t for t in sent), sent
    sid = a.json()["subscription"]["id"]
    sent.clear()
    assert client.post(f"/api/v1/subscriptions/{sid}/delete", auth=auth()).status_code == 200
    assert any("notify-customer" in t for t in sent), sent
    client.put("/api/v1/settings", json={"notify_events": False}, auth=auth())
    sent.clear()
    b = client.post("/api/v1/subscriptions", json={"name": "quiet-customer"}, auth=auth())
    assert b.status_code == 200 and sent == []


def test_v3210_tg_endpoints(monkeypatch, tmp_path):
    client.cookies.clear()
    _fresh_db(main, monkeypatch, tmp_path)
    client.put("/api/v1/settings", json={"telegram_bot_token": "123456:FAKE"}, auth=auth())

    def fake_api(method, payload=None):
        if method == "getMe":
            return {"ok": True, "result": {"username": "MyTestBot", "first_name": "My Bot"}}
        if method == "getUpdates":
            return {"ok": True, "result": [
                {"message": {"chat": {"id": 111, "type": "private", "first_name": "Lima"}}},
                {"message": {"chat": {"id": -222, "type": "group", "title": "Sales"}}},
                {"message": {"chat": {"id": 111, "type": "private", "first_name": "Lima"}}}]}
        return {"ok": False}
    monkeypatch.setattr(notify, "_tg_api", fake_api)
    r = client.get("/api/v1/notifications/bot", auth=auth())
    assert r.status_code == 200 and r.json()["username"] == "MyTestBot"
    r = client.post("/api/v1/notifications/detect-chat", auth=auth())
    chats = {c["id"]: c for c in r.json()["chats"]}
    assert set(chats) == {"111", "-222"} and chats["-222"]["title"] == "Sales"


def test_v3210_health_idle_warns_not_fails(monkeypatch, tmp_path):
    # v3.21.1: idle-by-design reads as healthy, in the panel's language
    client.cookies.clear()
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    import os as _os
    _bd = _os.path.join(str(tmp_path), "backups")
    _os.makedirs(_bd, exist_ok=True)
    open(_os.path.join(_bd, "mtproxy-backup-20990101-000000.zip"), "wb").close()  # fresh backup -> that check is ok too
    r = client.get("/api/v1/health-checks?lang=fa", auth=auth())
    checks = {c["key"]: c for c in r.json()["checks"]}
    assert checks["container"]["status"] == "ok"  # zero subscriptions -> idle, not broken
    assert checks["port"]["status"] == "ok"
    assert "بیکار" in checks["container"]["detail"]
    assert r.json()["overall"] == "ok"
    # but with an ACTIVE subscription and the proxy down, it must FAIL
    with main.db() as conn:
        conn.execute("INSERT INTO subscriptions(name, secret, created_at, status) VALUES('hc', 'cd' * 16, '2026-01-01', 'active')")
    r = client.get("/api/v1/health-checks", auth=auth())
    checks = {c["key"]: c["status"] for c in r.json()["checks"]}
    assert checks["container"] == "fail" and checks["port"] == "fail"


def test_v3210_settings_panel_and_i18n():
    text = main.DASHBOARD_HTML
    assert 'id="botStatus"' in text and 'onclick="detectChat()"' in text and 'id="setEvents"' in text
    assert 'd_test_notif:"تست اعلان",n_tg_title:"اعلان‌های تلگرام"' in text
    assert 'd_test_notif:"Test notification",n_tg_title:"Telegram notifications"' in text

def test_v3211_subpanel_buttons_not_stuck():
    text = main.DASHBOARD_HTML
    assert ".mesp{flex:1;min-height:14px}" in text
    assert ".mesub .btn{width:100%}" in text
    assert text.count('class="mesp"') == 4  # a spacer above each sub-panel action button (username, password, sessions, API tokens)

def test_v3211_health_markup():
    text = main.DASHBOARD_HTML
    assert "health-checks?lang=" in text  # details follow the panel language
    assert 'id="healthOverall"' in text

def test_v002_header_rounded_like_cards():
    text = main.DASHBOARD_HTML
    assert "border-radius:16px" in text  # the bar behind the menu button is rounded, not sharp


# ---- v0.1.0: users registry, session control, encrypted backups ----

def _mk_user(name="کاربر تست ۰٫۱"):
    r = client.post("/api/v1/users", auth=auth(), json={
        "display_name": name, "telegram_id": "123456789",
        "tg_username": "test_user_010", "contact": "t@example.com", "notes": "n"})
    assert r.status_code == 200, r.text
    return r.json()["user"]


def test_v010_users_module_removed():
    # Owner's order: one concept only — proxies. No users registry anywhere.
    assert client.get("/api/v1/users", auth=auth()).status_code in (404, 405)
    text = main.DASHBOARD_HTML
    assert 'id="users"' not in text and 'id="subUser"' not in text
    assert "function loadUsers(" not in text and "function loadPeople(" not in text
    assert "پروکسی‌ها" in text  # the single page is "Proxies"


def test_v010_lockout_is_persistent():
    for _ in range(5):
        main.login_failed("lockme", "10.0.0.9")
    assert main.login_locked("lockme", "10.0.0.9")
    with main.db() as conn:
        n = conn.execute("SELECT COUNT(*) AS c FROM login_fails WHERE username='lockme'").fetchone()["c"]
    assert n >= 5  # rows live in SQLite, not process memory
    main.login_succeeded("lockme", "10.0.0.9")
    assert not main.login_locked("lockme", "10.0.0.9")


def test_v010_session_revoke(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    client.cookies.clear()
    r = client.post("/login", data={"username": "testadmin", "password": "test-password-123"},
                    follow_redirects=False)
    assert r.status_code in (200, 303)
    me = client.get("/api/v1/admins/me")
    assert me.status_code == 200, me.text
    rv = client.post("/api/v1/admins/me/revoke-sessions")
    assert rv.status_code == 200
    me2 = client.get("/api/v1/admins/me")
    assert me2.status_code == 401  # the pre-revoke token is dead
    client.cookies.clear()


@pytest.mark.skipif(sys.platform == "win32", reason="Windows cannot replace the open SQLite file during restore")
def test_v010_backup_encryption_roundtrip(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    client.put("/api/v1/settings", auth=auth(), json={"backup_encrypt": True})
    r = client.post("/api/v1/backups", auth=auth())
    assert r.status_code == 200 and r.json()["encrypted"] is True
    name = r.json()["name"]
    assert name.endswith(".zip.enc")
    lst = client.get("/api/v1/backups", auth=auth()).json()["backups"]
    assert any(b["name"] == name and b["encrypted"] for b in lst)
    rs = client.post(f"/api/v1/backups/{name}/restore", auth=auth())
    assert rs.status_code == 200 and rs.json()["ok"] is True
    client.put("/api/v1/settings", auth=auth(), json={"backup_encrypt": False})


def test_v010_auto_backup_names_and_manual_kept():
    auto = main._make_backup("test", auto=True)
    manual = main._make_backup("test")
    try:
        assert auto["name"].startswith("mtproxy-backup-auto-")
        assert not manual["name"].startswith("mtproxy-backup-auto-")
    finally:
        import os as _os
        for res in (auto, manual):
            p = _os.path.join(main._backup_dir(), res["name"])
            if _os.path.exists(p):
                _os.remove(p)


def test_v010_frontend_wiring():
    text = main.DASHBOARD_HTML
    assert 'data-page="users"' not in text
    assert "subs:'loadSubs'" in text
    assert 'id="bulkBar"' in text and 'id="qsTotal"' in text and 'id="setBackupEnc"' in text
    for fn in ("bulkOp", "bulkBar", "bulkAll", "revokeMine",
               "revokeAdmin", "loadQuick", "loadTokens", "createToken", "revokeToken",
               "openTraf", "closeTraf", "drawTraf", "toggleLogLive", "stopLogLive",
               "testSub", "randomName", "rowMenu", "hideMenus"):
        assert f"function {fn}(" in text or f"async function {fn}(" in text, fn
    assert "async function createSub" in text  # its awaits die without it (a patch anchor once stripped it)
    _drop = text[text.index('class="adrop"'):text.index('class="adrop"') + 900]
    assert "openTraf" not in _drop  # traffic lives on the card now, not in the row menu
    assert "execCommand('copy')" in text and "کپی نشد" in text  # copy works over plain HTTP too, and never fakes success



def test_api_tokens_lifecycle(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "envonly-x")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "env-only-pass-123")
    # the environment bootstrap account has no DB row -> tokens refused honestly
    r = client.post("/api/v1/admins/me/tokens", auth=("envonly-x", "env-only-pass-123"), json={"name": "x"})
    assert r.status_code == 409, r.text
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    client.post("/api/v1/admins", auth=auth(), json={"username": "tokadmin", "password": "tok-admin-pass-1", "role": "operator"})
    me = ("tokadmin", "tok-admin-pass-1")
    r = client.post("/api/v1/admins/me/tokens", auth=me, json={"name": "automation"})
    assert r.status_code == 200, r.text
    value = r.json()["token"]
    assert value.startswith("mtp_") and len(value) > 20
    tid = r.json()["id"]
    lst = client.get("/api/v1/admins/me/tokens", auth=me).json()["tokens"]
    assert lst[0]["name"] == "automation" and "token" not in lst[0] and "token_hash" not in lst[0]
    hdr = {"Authorization": "Bearer " + value}
    assert client.get("/api/v1/subscriptions", headers=hdr).status_code == 200
    # role limits still apply to token callers (operator may not manage admins)
    assert client.post("/api/v1/admins", headers=hdr, json={"username": "zz9", "password": "zzzzzzzzzz9", "role": "admin"}).status_code == 403
    assert client.get("/api/v1/subscriptions", headers={"Authorization": "Bearer mtp_deadbeef"}).status_code == 401
    assert client.delete("/api/v1/admins/me/tokens/" + str(tid), auth=me).status_code == 200
    assert client.get("/api/v1/subscriptions", headers=hdr).status_code == 401
    # the stored row holds only a hash
    with main.db() as conn:
        row = conn.execute("SELECT token_hash FROM api_tokens WHERE id=?", (tid,)).fetchone()
    assert row and value not in row["token_hash"] and len(row["token_hash"]) == 64


def test_per_port_traffic_sampling_and_endpoint(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")

    def fake_docker(args, timeout=12):
        if args[0] == "inspect":
            return {"ok": True, "stdout": '{"Running": true, "StartedAt": "2026-01-01T00:00:00Z"}', "stderr": ""}
        if args[0] == "stats" and "{{json .}}" in " ".join(args):
            return {"ok": True, "stdout": '{"CPUPerc": "1.0%", "MemUsage": "10MiB / 1GiB", "NetIO": "1 kB / 2 kB"}', "stderr": ""}
        if args[0] == "stats":
            return {"ok": True, "stdout": config.CONTAINER + "-p8443|1.5 MB / 2.5 MB", "stderr": ""}
        return {"ok": True, "stdout": "", "stderr": ""}

    monkeypatch.setattr(engines, "run_docker", fake_docker)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "traffic-probe", "users": 1, "days": 30, "active": True, "port": 8443})
    assert r.status_code in (200, 201), r.text
    sid = r.json().get("id") or client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"][-1]["id"]
    main.sample_once()
    with main.db() as conn:
        n = conn.execute("SELECT COUNT(*) AS c FROM port_samples WHERE port=8443").fetchone()["c"]
        last = conn.execute("SELECT net_in FROM port_samples WHERE port=8443 ORDER BY id DESC LIMIT 1").fetchone()
        conn.execute("INSERT INTO port_samples(ts, port, net_in, net_out) VALUES(?, 8443, ?, ?)",
                     (main.utc_now(), float(last["net_in"]) + 3000.0, 9000.0))
    assert n >= 1
    out = client.get("/api/v1/subscriptions/" + str(sid) + "/traffic", auth=auth())
    assert out.status_code == 200, out.text
    body = out.json()
    assert body["port"] == 8443 and len(body["points"]) >= 2
    assert body["total_in"] >= 3000
    listed = client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"]
    mine = [v for v in listed if v["id"] == sid][0]
    assert mine["traffic_in"] >= 3000  # the list itself carries the 24h totals
    assert client.get("/api/v1/subscriptions/999999/traffic", auth=auth()).status_code == 404
    # a default-port proxy (port stored as 0) resolves to the main port
    r0 = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "traffic-default-port", "users": 1, "days": 30, "active": True})
    sid0 = r0.json().get("id") or client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"][-1]["id"]
    main.sample_once()
    out0 = client.get("/api/v1/subscriptions/" + str(sid0) + "/traffic", auth=auth())
    assert out0.status_code == 200 and out0.json()["port"] == int(config.PROXY_PORT), out0.text
    client.post("/api/v1/subscriptions/" + str(sid0) + "/delete", auth=auth())
    client.post("/api/v1/subscriptions/" + str(sid) + "/delete", auth=auth())


def test_log_stream_first_event(monkeypatch):
    # NOTE: an HTTP-level read of an infinite SSE stream deadlocks the
    # TestClient portal, so the suite pulls the first chunk from the
    # response body iterator directly; the live stream is verified over
    # real HTTP against the running server instead.
    import anyio

    from app.api import routes_proxy
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    assert client.get("/api/v1/proxy/logs/stream").status_code == 401
    resp = routes_proxy.proxy_logs_stream("testadmin")
    assert resp.media_type == "text/event-stream"

    async def _first():
        async for chunk in resp.body_iterator:
            return chunk
        return ""

    chunk = anyio.run(_first)
    assert chunk.startswith("data:")


def test_bot_reply_logic():
    from app import notify
    # /start from a stranger teaches them their chat ID (that is setup)
    r = notify.bot_reply_for("/start", "555", "7423948841")
    assert r and "555" in r
    # /status is owner-only; strangers are told this is not the panel chat
    rs = notify.bot_reply_for("/status", "555", "7423948841")
    assert rs and "وضعیت پنل" not in rs
    ro = notify.bot_reply_for("/status", "7423948841", "7423948841")
    assert ro and "MTProxy" in ro and "وضعیت پنل" in ro
    # /id answers anyone; plain chatter from strangers is ignored
    assert "555" in (notify.bot_reply_for("/id", "555", "") or "")
    assert notify.bot_reply_for("سلام", "555", "7423948841") is None
    # the update handler remembers the chat for detect-chat
    from app.db import get_setting
    notify._handle_bot_update({"message": {"chat": {"id": 555, "type": "private",
                                                     "first_name": "Tester"},
                                            "text": "سلام"}})
    assert get_setting("bot_last_chat_id", "") == "555"


def test_bot_console_flows(monkeypatch):
    from app import engines, notify
    from app.db import set_setting
    calls = []

    def fake_api(method, payload=None, timeout=10):
        calls.append((method, payload or {}))
        return {"ok": True, "result": []}

    monkeypatch.setattr(notify, "_tg_api", fake_api)
    monkeypatch.setattr(engines, "run_docker",
                        lambda args, timeout=12: {"ok": True, "stdout": "", "stderr": ""})
    monkeypatch.setattr(engines, "test_proxy_connection",
                        lambda row: {"ok": True, "code": "works", "latency_ms": 42, "detail": ""})
    set_setting("telegram_chat_id", "424242")

    def upd_msg(text, chat=424242):
        return {"message": {"chat": {"id": chat, "type": "private", "first_name": "Owner"},
                            "text": text}}

    def upd_cb(data, chat=424242):
        return {"callback_query": {"id": "q1", "data": data,
                                   "message": {"message_id": 7,
                                               "chat": {"id": chat, "type": "private"}}}}

    def sent():
        return [p for m, p in calls if m == "sendMessage"]

    def sent_texts():
        return [p.get("text", "") for p in sent()]

    # /start hands the owner the inline menu
    calls.clear()
    notify._handle_bot_update(upd_msg("/start"))
    assert sent() and "inline_keyboard" in (sent()[-1].get("reply_markup") or {})
    # create wizard: menu -> name -> days -> proxy exists + link delivered
    calls.clear()
    notify._handle_bot_update(upd_cb("m:new"))
    notify._handle_bot_update(upd_msg("مشتری ربات"))
    assert any("مدت اعتبار" in x for x in sent_texts())
    calls.clear()
    notify._handle_bot_update(upd_cb("w:days:30"))
    with main.db() as conn:
        row = conn.execute("SELECT * FROM subscriptions WHERE name='مشتری ربات'").fetchone()
    assert row is not None
    sid = int(row["id"])
    assert any("t.me/proxy" in x for x in sent_texts())
    # card actions really change state
    notify._handle_bot_update(upd_cb(f"p:susp:{sid}"))
    with main.db() as conn:
        assert conn.execute("SELECT status FROM subscriptions WHERE id=?", (sid,)).fetchone()["status"] == "suspended"
    notify._handle_bot_update(upd_cb(f"p:act:{sid}"))
    with main.db() as conn:
        assert conn.execute("SELECT status FROM subscriptions WHERE id=?", (sid,)).fetchone()["status"] == "active"
    # a stranger's management callback changes nothing and lists nothing
    calls.clear()
    notify._handle_bot_update(upd_cb("m:list", chat=999))
    assert not any("پروکسی‌ها" in x for x in sent_texts())
    # delete needs the confirm tap, then the row is gone
    notify._handle_bot_update(upd_cb(f"p:del:{sid}"))
    with main.db() as conn:
        assert conn.execute("SELECT COUNT(*) AS c FROM subscriptions WHERE id=?", (sid,)).fetchone()["c"] == 1
    notify._handle_bot_update(upd_cb(f"p:delyes:{sid}"))
    with main.db() as conn:
        assert conn.execute("SELECT COUNT(*) AS c FROM subscriptions WHERE id=?", (sid,)).fetchone()["c"] == 0
    set_setting("telegram_chat_id", "")


def test_port_conflict_guard(monkeypatch):
    from app import engines
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    monkeypatch.setattr(engines, "_panel_image_cache", "panel-image:latest")

    def busy_docker(args, timeout=12):
        if args[:1] == ["run"] and "--network" in args:
            return {"ok": False, "stdout": "", "stderr": "address already in use"}
        return {"ok": True, "stdout": "", "stderr": ""}

    monkeypatch.setattr(engines, "run_docker", busy_docker)
    # 8080 stands in for a foreign service's port (443 is this suite's
    # default proxy port, so it is exempt by design)
    assert engines.port_conflict(8080) is not None
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "conflict-port", "users": 1, "days": 30, "active": True, "port": 8080})
    assert r.status_code == 422, r.text
    assert "8080" in r.json()["detail"]

    def free_docker(args, timeout=12):
        return {"ok": True, "stdout": "", "stderr": ""}

    monkeypatch.setattr(engines, "run_docker", free_docker)
    assert engines.port_conflict(9999) is None
    # the default port and 0 never conflict
    assert engines.port_conflict(0) is None
    assert engines.port_conflict(int(config.PROXY_PORT)) is None


def test_apply_reports_failed_ports(monkeypatch):
    from app import engines
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    monkeypatch.setattr(engines, "run_docker",
                        lambda args, timeout=12: {"ok": True, "stdout": "", "stderr": ""})
    ids = []
    for nm, prt in (("apply-a", 9101), ("apply-b", 9102)):
        r = client.post("/api/v1/subscriptions", auth=auth(), json={
            "name": nm, "users": 1, "days": 30, "active": True, "port": prt})
        assert r.status_code in (200, 201), r.text
        ids.append(r.json()["subscription"]["id"])

    def flaky(args, timeout=12):
        if args[:1] == ["run"] and any("9101:443" in str(a) for a in args):
            return {"ok": False, "stdout": "", "stderr": "bind failed"}
        return {"ok": True, "stdout": "", "stderr": ""}

    monkeypatch.setattr(engines, "run_docker", flaky)
    res = engines.apply_proxy_config("test")
    assert res["applied"] is False and res["failed_ports"] == [9101], res
    for sid in ids:
        client.post("/api/v1/subscriptions/" + str(sid) + "/delete", auth=auth())


def test_mtproxy_header_matches_reference_vector():
    # Cross-validated vector (gotd/td obfuscated2 + OpenSSL + FIPS-197 AES):
    # fixed init bytes 00..3f, the seriyps example secret, dd tag, DC 2.
    from app import engines
    secret = bytes.fromhex("d0d6e111bada5511fcce9584deadbeef")
    init = bytes(range(64))
    wire, _enc, _dec = engines._mtproxy_header(secret, init, dc=2)
    assert wire[:56] == init[:56]
    assert wire[56:].hex() == "a982cfef0baba908"
    # a wrong secret must NOT recover the same tail
    wire2, _e2, _d2 = engines._mtproxy_header(bytes.fromhex("00" * 16), init, dc=2)
    assert wire2[56:] != wire[56:]


def test_subscription_test_endpoint_dead_port(monkeypatch):
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    monkeypatch.setattr(config, "PUBLIC_HOST", "127.0.0.1")
    monkeypatch.setattr(engines, "run_docker",
                        lambda args, timeout=12: {"ok": True, "stdout": "", "stderr": ""})
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "probe-dead", "users": 1, "days": 30, "active": True, "port": 8999})
    assert r.status_code in (200, 201), r.text
    sid = r.json().get("id") or client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"][-1]["id"]
    out = client.post("/api/v1/subscriptions/" + str(sid) + "/test", auth=auth())
    assert out.status_code == 200, out.text
    body = out.json()
    assert body["ok"] is False and body["code"] == "tcp_fail"
    assert client.post("/api/v1/subscriptions/999999/test", auth=auth()).status_code == 404
    client.post("/api/v1/subscriptions/" + str(sid) + "/delete", auth=auth())


def test_subscription_test_default_port_dials_main_port(monkeypatch):
    # Regression (owner report, 0.1.5): a default-port subscription stores
    # port=0, and the probe dialed port 0 — an instant refusal the owner
    # read as "the test button does nothing". It must dial the main port.
    monkeypatch.setattr(config, "PANEL_USER", "testadmin")
    monkeypatch.setattr(config, "PANEL_PASSWORD", "test-password-123")
    monkeypatch.setattr(config, "PUBLIC_HOST", "127.0.0.1")
    monkeypatch.setattr(engines, "run_docker",
                        lambda args, timeout=12: {"ok": True, "stdout": "", "stderr": ""})
    dialed = {}

    def _refuse(addr, timeout=0):
        dialed["addr"] = addr
        raise ConnectionRefusedError("refused")

    monkeypatch.setattr(engines.socket, "create_connection", _refuse)
    r = client.post("/api/v1/subscriptions", auth=auth(), json={
        "name": "probe-default-port", "users": 1, "days": 30, "active": True})
    assert r.status_code in (200, 201), r.text
    sid = r.json().get("id") or client.get("/api/v1/subscriptions", auth=auth()).json()["subscriptions"][-1]["id"]
    out = client.post("/api/v1/subscriptions/" + str(sid) + "/test", auth=auth())
    assert out.status_code == 200, out.text
    assert out.json()["code"] == "tcp_fail"
    assert dialed["addr"][1] == int(config.PROXY_PORT), dialed
    client.post("/api/v1/subscriptions/" + str(sid) + "/delete", auth=auth())


def test_edge_publish_mapping_and_reserved_ports(monkeypatch):
    from app import engines
    monkeypatch.setattr(config, "EDGE_ENABLED", True)
    monkeypatch.setattr(config, "EDGE_OFFICIAL_PORT", 18443)
    monkeypatch.setattr(config, "EDGE_TELEMT_PORT", 18444)
    # default-port groups bind internally in edge mode; links stay public
    assert engines.publish_port(int(config.PROXY_PORT), "official") == 18443
    assert engines.publish_port(int(config.PROXY_PORT), "telemt") == 18444
    # custom ports still bind themselves
    assert engines.publish_port(9999, "official") == 9999
    assert engines.publish_port(9999, "telemt") == 9999
    # the internal ports are reserved — a custom sub may not grab them
    assert engines.port_conflict(18443) is not None
    assert engines.port_conflict(18444) is not None
    monkeypatch.setattr(config, "EDGE_ENABLED", False)
    assert engines.publish_port(int(config.PROXY_PORT), "official") == int(config.PROXY_PORT)


def test_edge_default_group_binds_internal_port(monkeypatch, tmp_path):
    _fresh_db(main, monkeypatch, tmp_path)
    calls = _capture_docker(main, monkeypatch)
    monkeypatch.setattr(config, "PUBLIC_HOST", "203.0.113.10")
    monkeypatch.setattr(config, "EDGE_ENABLED", True)
    monkeypatch.setattr(config, "EDGE_OFFICIAL_PORT", 18443)
    r = client.post("/api/v1/subscriptions", json={"name": "edge-default"}, auth=auth())
    assert r.status_code == 200 and r.json()["apply"]["applied"] is True
    # the customer-facing link still advertises the public default port
    assert f"port={int(config.PROXY_PORT)}" in r.json()["subscription"]["link_secure"]
    run_args = [c for c in calls if c and c[0] == "run"][-1]
    assert "18443:443" in run_args
    assert f"{int(config.PROXY_PORT)}:443" not in run_args


def test_admin_permissions_quota_and_disable(monkeypatch, tmp_path):
    client.cookies.clear()
    _fresh_db(main, monkeypatch, tmp_path)
    _capture_docker(main, monkeypatch)
    r = client.post("/api/v1/admins", json={"username": "seller1", "password": "seller-pass-123",
                    "role": "admin", "quota_gb": 10,
                    "permissions": ["proxies.view", "proxies.manage"]}, auth=auth())
    assert r.status_code == 200, r.text
    body = r.json()["admin"]
    assert body["quota_gb"] == 10 and body["allocated_gb"] == 0
    assert set(body["permissions"]) == {"proxies.view", "proxies.manage"}
    me = ("seller1", "seller-pass-123")
    mine = client.get("/api/v1/admins/me", auth=me).json()
    assert mine["quota_gb"] == 10 and "backups.manage" not in mine["permissions"]
    assert client.get("/api/v1/backups", auth=me).status_code == 403
    assert client.get("/api/v1/settings", auth=me).status_code == 403
    assert client.get("/api/v1/admins", auth=me).status_code == 403
    assert client.get("/api/v1/subscriptions", auth=me).status_code == 200
    ok = client.post("/api/v1/subscriptions", json={"name": "cust-a", "volume_gb": 8}, auth=me)
    assert ok.status_code == 200, ok.text
    assert client.post("/api/v1/subscriptions", json={"name": "cust-b", "volume_gb": 5}, auth=me).status_code == 422
    assert client.post("/api/v1/subscriptions", json={"name": "cust-c", "volume_gb": 0}, auth=me).status_code == 422
    lst = client.get("/api/v1/admins", auth=auth()).json()
    card = [a for a in lst["admins"] if a["username"] == "seller1"][0]
    assert card["allocated_gb"] == 8 and card["proxies"] == 1
    sub_id = ok.json()["subscription"]["id"]
    assert client.post(f"/api/v1/subscriptions/{sub_id}/delete", auth=me).status_code == 200
    ok2 = client.post("/api/v1/subscriptions", json={"name": "cust-b", "volume_gb": 5}, auth=me)
    assert ok2.status_code == 200, ok2.text
    up = client.put("/api/v1/admins/seller1", json={"quota_gb": 100,
                    "permissions": ["proxies.view", "proxies.manage", "backups.manage"]}, auth=auth())
    assert up.status_code == 200, up.text
    assert client.get("/api/v1/backups", auth=me).status_code == 200
    assert client.put("/api/v1/admins/seller1", json={"disabled": True}, auth=auth()).status_code == 200
    assert client.get("/api/v1/admins/me", auth=me).status_code == 401
    assert client.put("/api/v1/admins/seller1", json={"disabled": False}, auth=auth()).status_code == 200
    assert client.get("/api/v1/admins/me", auth=me).status_code == 200


def test_admin_ceilings_and_self_protection(monkeypatch, tmp_path):
    client.cookies.clear()
    _fresh_db(main, monkeypatch, tmp_path)
    r = client.post("/api/v1/admins", json={"username": "manager1", "password": "manager-pass-123",
                    "role": "admin", "permissions": ["admins.manage", "proxies.view"]}, auth=auth())
    assert r.status_code == 200, r.text
    mgr = ("manager1", "manager-pass-123")
    assert client.post("/api/v1/admins", json={"username": "evil1", "password": "evil-pass-1234",
                       "role": "super_admin"}, auth=mgr).status_code == 403
    assert client.post("/api/v1/admins", json={"username": "evil2", "password": "evil-pass-1234",
                       "role": "admin", "permissions": ["settings.manage"]}, auth=mgr).status_code == 403
    assert client.put("/api/v1/admins/manager1", json={"quota_gb": 5}, auth=mgr).status_code == 422
    ok = client.post("/api/v1/admins", json={"username": "clerk1", "password": "clerk-pass-123",
                     "role": "read_only"}, auth=mgr)
    assert ok.status_code == 200, ok.text
