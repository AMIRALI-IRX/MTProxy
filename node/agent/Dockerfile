# mtproxy-agent — node agent image (alternative to the systemd install).
# The agent drives the host Docker daemon through the mounted socket and
# reads host metrics from /proc, so run it with:
#   docker run -d --name mtproxy-agent --restart unless-stopped \
#     --network host \
#     -e CENTRAL_URL=https://panel.example.com \
#     -e REGISTRATION_TOKEN=... \
#     -v /var/run/docker.sock:/var/run/docker.sock \
#     -v mtproxy-agent-state:/var/lib/mtproxy-agent \
#     mtproxy-agent:0.0.1
# Note: access to docker.sock is root-equivalent on the host; that is
# inherent to managing proxy containers. The systemd install
# (../../scripts/install-agent.sh) is the recommended route on a VPS.
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mtproxy-agent ./cmd/agent

FROM alpine:3.20
RUN apk add --no-cache docker-cli ca-certificates \
 && addgroup -S mtproxy-agent \
 && adduser -S -G mtproxy-agent -H -s /sbin/nologin mtproxy-agent \
 && mkdir -p /var/lib/mtproxy-agent \
 && chown mtproxy-agent:mtproxy-agent /var/lib/mtproxy-agent \
 && chmod 700 /var/lib/mtproxy-agent
COPY --from=build /out/mtproxy-agent /usr/local/bin/mtproxy-agent
# The container user needs write access to the mounted docker.sock; its
# group id varies by host, so either run as root (default below is the
# agent user) or pass --group-add <docker-gid>. See README.md.
USER mtproxy-agent
VOLUME ["/var/lib/mtproxy-agent"]
ENTRYPOINT ["/usr/local/bin/mtproxy-agent"]
