# mtproxy-agent — MTProxy node agent (v0.0.1)

Small Go agent (stdlib only, no external dependencies) that turns a VPS
into a node of the MTProxy panel. It registers once with a one-time token,
then heartbeats with real host metrics and proxy status, and polls the
central panel for commands.

The agent executes **only** three allow-listed commands — `apply_config`,
`restart_proxy`, `stop_proxy`. There is no free-form shell and no arbitrary
command execution path from the central panel.

## How it works

1. **Registration** — `POST {CENTRAL_URL}/api/v1/agent/register` with
   `{registration_token, agent_version, os, hostname, public_key}`.
   The agent generates an Ed25519 keypair on first start and keeps the
   private key in `state.json` (mode 600). The token is one-time, is never
   written to state, and is dropped from memory after registration.
   If registration is rejected (used/invalid token) the agent logs a clear
   error and retries with exponential backoff — it never crash-loops.
   A missing token on an unregistered agent is a fatal config error
   (environment cannot change without a restart). Signed timestamps use
   the central clock learned from `server_time`, so a node with a skewed
   clock still authenticates. Redirects are never followed (a 307 would
   resend the token/body to the redirect target).
2. **Signed requests** — every later request carries `X-Node-ID`,
   `X-Node-Timestamp`, `X-Node-Nonce` (16 random bytes, hex) and
   `X-Node-Signature` (base64 Ed25519 over
   `METHOD\nPATH\nTIMESTAMP\nNONCE\nhex(sha256(body))`, PATH without query).
3. **Heartbeat** — every `HEARTBEAT_SECONDS` (default 15, or the interval
   returned at registration): real metrics from `/proc` + `statfs`
   (CPU, RAM, disk, network totals, uptime, load) and proxy status
   (docker availability, containers, per-port traffic from `docker stats`,
   and `logs_tail`: the last ≤100 lines of the running proxy container's
   log with secrets redacted; empty string when Docker/container is absent).
4. **Commands** — polled every 5s, and immediately when a heartbeat reports
   `commands_pending > 0`. Applied in order; every command's result is
   reported (`applied`/`failed` + detail + applied config version).
   - `apply_config` with `{"ports":{"443":["<32-hex secret>",...]},"tag":"..."}`
     reconciles one `telegrammessenger/proxy:latest` container per port,
     named `<MTPROXY_CONTAINER>-<port>`, labelled `mtproxy.agent=managed`,
     with exactly the given secret set (max 16/port) and `TAG` when set;
     stale containers of ours are removed. Secrets are passed via a
     mode-600 env file, never argv; container logs are size-bounded.
     Only containers with a canonical name AND our label or the official
     image are ever removed/restarted — a foreign container squatting on
     the name fails that port honestly instead of being deleted. The
     image is pulled before any existing container is touched, and a
     container must prove it stays running before `applied` is reported.
     Payloads are validated strictly (port 443 or 1024–65535, max 256
     ports, secrets/tag 32 hex, no trailing data); invalid configs are
     rejected and reported `failed`. Re-applying an identical config is
     idempotent only when the live containers actually match it —
     otherwise they are rebuilt. When several commands were queued
     offline, a newer `apply_config` supersedes earlier apply/stop/
     restart commands in the same batch, so revoked secrets are never
     briefly revived.
   - `restart_proxy` restarts the existing proxy containers.
   - `stop_proxy` removes them (a later `apply_config` rebuilds).
   - Without Docker, results are `failed` with the real error — success is
     never faked.
5. **Key rotation** — every 24h the agent generates a new keypair, stores
   it as a pending key in `state.json`, then calls
   `POST /api/v1/agent/rotate-credential` signed with the old key. If the
   response is lost or the process dies after central swapped keys, the
   next poll authenticates with the pending key and promotes it; if
   central never accepted it, the pending key is discarded. Either way
   the node cannot lock itself out. Heartbeats run concurrently with
   command execution, so a long apply never marks the node offline.

Reconnects use exponential backoff with jitter. `SIGTERM`/`SIGINT` shut
down gracefully. Logs are structured JSON on stdout and never contain
tokens, keys, or proxy secrets.

## Configuration (environment)

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `CENTRAL_URL` | yes | — | Central panel base URL. `https` required (see below). |
| `REGISTRATION_TOKEN` | first start | — | One-time token from the central panel. Not needed once registered. |
| `STATE_DIR` | no | `/var/lib/mtproxy-agent` | Holds `state.json` (mode 600). |
| `MTPROXY_CONTAINER` | no | `mtproxy-official` | Container name base; containers are `<base>-<port>`. |
| `HEARTBEAT_SECONDS` | no | `15` | Heartbeat interval (5–3600). Registration response can override. |
| `ALLOW_INSECURE_HTTP` | no | `false` | Allow `http://` **only** for localhost / private-IP / internal service-name hosts. Public hosts always require https. |

## Install on a VPS (recommended)

Build the binary, copy it next to the installer (or serve it over https),
then on the node:

```bash
# build (any machine with Go 1.23+)
cd node/agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
  -o mtproxy-agent-linux-amd64 ./cmd/agent
sha256sum mtproxy-agent-linux-amd64

# on the node (Ubuntu/Debian, as root)
sudo CENTRAL_URL=https://panel.example.com \
     REGISTRATION_TOKEN=<one-time token from the panel> \
     AGENT_BINARY_URL=https://example.com/mtproxy-agent-linux-amd64 \
     AGENT_BINARY_SHA256=<sha256 from above> \
     ./scripts/install-agent.sh
```

Or place `mtproxy-agent` / `mtproxy-agent-linux-<arch>` next to
`install-agent.sh` (or pass `--binary PATH`) instead of `AGENT_BINARY_URL`.

The installer: checks root/OS/architecture, installs Docker if missing,
verifies the binary sha256 when given, creates the `mtproxy-agent` system
user (in the `docker` group), creates the state dir (700), writes
`/etc/mtproxy-agent/agent.env` (600, token never printed), installs a
hardened systemd unit (`NoNewPrivileges`, `ProtectSystem=strict` with only
the state dir and docker socket writable), enables and starts the service,
and prints status + log commands. It verifies the binary runs on the
host architecture (`mtproxy-agent --version`), replaces it atomically
(safe while the service is running), waits briefly for first
registration, and then removes the one-time token from `agent.env`.
It is idempotent: re-running keeps the state/key (a registered node
stays registered) and drops the one-time token from `agent.env`.

Check it:

```bash
systemctl status mtproxy-agent
journalctl -u mtproxy-agent -f
docker ps
```

## Run with Docker instead

```bash
docker build -t mtproxy-agent:0.0.1 node/agent/
docker run -d --name mtproxy-agent --restart unless-stopped \
  --network host \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  -e CENTRAL_URL=https://panel.example.com \
  -e REGISTRATION_TOKEN=<one-time token> \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v mtproxy-agent-state:/var/lib/mtproxy-agent \
  mtproxy-agent:0.0.1
```

`--group-add` gives the non-root agent user access to the host docker
socket (its group id varies by host). Note that docker.sock access is
root-equivalent on the host — inherent to managing proxy containers; the
systemd install is preferred on a VPS.

## Develop

```bash
cd node/agent
go vet ./...
go test ./...
go build -o mtproxy-agent ./cmd/agent
```

Layout: `cmd/agent` (main loop), `internal/state` (identity + applied
config persistence), `internal/client` (signed central API),
`internal/metrics` (`/proc` metrics), `internal/docker` (container
reconciliation, payload validation, redaction, log tail).
