# syntax=docker/dockerfile:1
# MTProxy panel backend (Go) — multi-stage build, minimal alpine runtime.
# Build context: project root (see ../../docker-compose.yml), because the
# image also bundles the node-agent binary + installer for SSH auto-install
# of remote nodes. The backend itself has no Docker access.

FROM golang:1.23-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates git
COPY panel/backend/go.mod panel/backend/go.sum* ./panel/backend/
RUN --mount=type=cache,target=/go/pkg/mod cd panel/backend && go mod download
COPY panel/backend ./panel/backend
COPY node/agent ./node/agent
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    cd panel/backend && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mtproxy-panel ./cmd/server
RUN --mount=type=cache,target=/root/.cache/go-build \
    cd node/agent && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mtproxy-agent ./cmd/agent

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -S panel && adduser -S -G panel -h /home/panel panel \
 && mkdir -p /backups /app && chown panel:panel /backups
COPY --from=build /out/mtproxy-panel /usr/local/bin/mtproxy-panel
COPY --from=build /out/mtproxy-agent /app/mtproxy-agent
COPY scripts/install-agent.sh /app/install-agent.sh
USER panel
ENV LISTEN_ADDR=:8080 \
    BACKUP_DIR=/backups \
    AGENT_BINARY_PATH=/app/mtproxy-agent \
    AGENT_INSTALL_SCRIPT=/app/install-agent.sh
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=4 \
  CMD wget -qO- "http://127.0.0.1:${LISTEN_ADDR##*:}/api/v1/health" >/dev/null 2>&1 || exit 1
ENTRYPOINT ["/usr/local/bin/mtproxy-panel"]
