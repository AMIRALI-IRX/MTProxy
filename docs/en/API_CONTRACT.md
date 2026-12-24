# API Contract — MTProxy Go v0.0.1 (backend ⇄ frontend)

Base: `/api/v1`. JSON. Errors: `{ "error": { "code": string, "message": string } }`
with proper HTTP status. Auth: HttpOnly session cookie `mtproxy_session`
(Redis-backed) + `X-CSRF-Token` header required on mutating requests
(token returned by login/me). API tokens: `Authorization: Bearer <token>`
(no CSRF needed). Login rate-limited + lockout 5 fails/15min per user+IP.

## Types
User: `{id, username, role, permissions[], quota_gb, disabled, created_at, last_login, env_managed}`
Subscription: `{id, name, secret_hint, created_at, expires_at, status, note,
port_name, volume_gb, user_count, ip_limit, coefficient, group_id, port,
created_by, link_secure, link_classic, link_ip, link_domain, server_ip, public_domain}`
(link_ip/link_domain are dd links or null; link_secure = domain||ip variant)

## Endpoints
- GET  /health → {ok, version}            GET /ready → {ok, db, redis}
- POST /auth/login {username,password} → {user, csrf_token}
- POST /auth/logout → {ok}                GET /auth/me → {user, csrf_token}
- GET  /admins → {admins:[User+{quota_used_gb, proxy_count}]}
- POST /admins {username,password,role,quota_gb,permissions?} → {admin}
- PUT  /admins/{username} {role?,password?,quota_gb?,permissions?,disabled?}
- DELETE /admins/{username}
- POST /admins/{username}/revoke-sessions
- PUT  /admins/me/username {username,current_password}
- PUT  /admins/me/password {current_password,new_password}
- POST /admins/me/revoke-sessions
- GET  /admins/me/tokens → {tokens:[{id,name,created_at,last_used_at,revoked}]}
- POST /admins/me/tokens {name} → {token (once), id, name}
- DELETE /admins/me/tokens/{id}
- GET  /subscriptions → {subscriptions:[Subscription]}
- POST /subscriptions {name? (proxy title, optional — auto-generated when empty),days?,note?,port_name?,volume_gb,users,ip_limit,
  coefficient,active,port} → {subscription, subscriptions[], apply:{applied,failed_ports,detail}}
- PUT  /subscriptions/{id} (same body) → {subscriptions[], apply}
- POST /subscriptions/{id}/{suspend|reactivate|renew|delete} → {ok, apply}
- POST /subscriptions/bulk {ids[], op} → {ok, apply}
- POST /subscriptions/{id}/test → {ok, level, code, latency_ms, detail}
- GET  /subscriptions/{id}/traffic?hours=24 → {points:[{ts,in,out}], totals:{in,out}}
- GET  /proxy/status → {running, container, cpu, mem, net_in, net_out,
  host:{cpu_percent,mem_percent,mem_used,mem_total,disk_percent,disk_used,
  disk_total,uptime_seconds,cpu_model,kernel,cores}, active_proxies,
  total_proxies, attention:[{id,name,status,expires_at}], version, timestamp}
- POST /proxy/{start|restart|stop} → {ok, action, message, output, duration_ms}
- GET  /proxy/links → {ok, host, server_ip, public_domain, port, secret_count,
  links:[{index, secure, classic, secure_ip, secure_domain}]}
- GET  /proxy/logs?lines=200 → {lines: string}
- GET  /sponsored?lang=fa|en → {tag_configured, server, port, steps[],
  registration_server, registration_port, first_secret_hint}
- GET  /public/branding → {github_url, version} (public; owner GitHub
  profile link shown in the sidebar footer, login page and About)
- GET  /settings → {public_host, public_domain, server_ip, server_ip_detected,
  proxy_tag_configured, sample_interval, auto_backup_enabled, auto_backup_hours,
  auto_backup_keep, backup_encrypt, master_as_proxy_node,
  master_node_active_proxies, github_url}
- PUT  /settings {public_domain?, server_ip?, proxy_tag?, sample_interval?,
  auto_backup_enabled?, auto_backup_hours?, auto_backup_keep?, backup_encrypt?,
  master_as_proxy_node?, github_url?} → {ok, changed[], apply, warning?}
  (github_url must be an https://github.com/... address; empty hides it)
- GET  /ports?check= → {published:[{container,ports,status}], used_ports[], proxy_port, check}
- GET  /health-checks?lang= → {overall, checks:[{key,status,detail}], version}
- GET  /audit?q=&result=&limit= → {entries:[{id,ts,actor,action,target,result,ip}]}
- GET  /traffic/history?limit= → {samples:[{ts,running,cpu,mem,net_in,net_out,host_cpu,host_mem}]}
- GET  /traffic/export.csv
- GET  /host/history?limit= → {samples:[{ts,host_cpu,host_mem}]}
- POST /backups → {ok,name,size,sha256,encrypted}
- GET  /backups → {backups:[{name,size,encrypted,sha256,created_at}]}
- GET  /backups/{name}/download (file)
- POST /backups/{name}/restore → {ok, detail}
- DELETE /backups/{name} → {ok}

## WebSocket
- GET /ws/monitoring (cookie auth): every 5s push {type:"status", data:<proxy/status>}
- GET /ws/logs (cookie auth): push {type:"log", line} lines from docker logs -f
  (fallback message when Docker unavailable)

## Permissions (server-enforced per route)
proxies.view, proxies.manage, traffic.view, monitoring.view, sponsored.manage,
settings.manage, backups.manage, audit.view, admins.manage.
Role presets: super_admin=all; admin=all-admins.manage;
operator=proxies.view/manage+traffic.view+monitoring.view;
read_only=proxies.view+traffic.view+monitoring.view.


## Multi-node (1.1.0)

- `GET /nodes` → `{nodes, summary}`; `POST /nodes` → 201 `{node,
  registration_token, install_command}` (token shown once);
  `GET|PUT|DELETE /nodes/:id`; `POST /nodes/:id/action`
  (`enable|disable|maintenance|sync|restart|stop|revoke-credential|rotate-token`).
- `POST /nodes/ssh/test` `{host,ssh_port,username,password?|private_key?}`
  → `{ok,fingerprint,os,arch,docker_available,is_root}`.
  `POST /nodes/ssh/install` (node fields + SSH fields +
  `host_key_fingerprint`) → 202 `{node, job_id}`;
  `GET /nodes/install-jobs/:id` → staged progress + sanitized log.
  SSH credentials are never stored or returned.
- `POST /subscriptions` requires explicit `node_id` or `auto_select:true`
  (409 `node_unavailable` otherwise); `POST /subscriptions/:id/move`.
- Settings include `master_as_proxy_node`; turning it off may return a
  `warning` with the active local proxy count.
- Agent protocol (signed Ed25519): `POST /agent/register`,
  `POST /agent/heartbeat`, `GET /agent/commands`,
  `POST /agent/commands/:id/result`, `POST /agent/rotate-credential`.
  See docs/fa/NODES.md.
