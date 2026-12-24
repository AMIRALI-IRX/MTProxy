package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"mtproxy/internal/middleware"
	"mtproxy/internal/utils"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	},
}

func (h *Handlers) requireMonitoringWS(c *gin.Context) bool {
	user := middleware.CurrentUser(c)
	if user == nil || !utils.Has(user.Permissions, "monitoring.view") {
		errJSON(c, http.StatusForbidden, "forbidden", "missing permission: monitoring.view")
		return false
	}
	return true
}

// wsStillAuthorized re-checks the credential that opened the socket:
// disabling an account, revoking its sessions/token or removing the
// monitoring permission must terminate live streams, not just new logins.
func (h *Handlers) wsStillAuthorized(c *gin.Context, ctx context.Context) bool {
	user := middleware.CurrentUser(c)
	if user == nil {
		return false
	}
	fresh, err := h.Auth.ResolveUser(ctx, user.Username)
	if err != nil || !utils.Has(fresh.Permissions, "monitoring.view") {
		return false
	}
	if c.GetBool(middleware.CtxViaToken) {
		authz := c.GetHeader("Authorization")
		if len(authz) <= 7 {
			return false
		}
		sum := sha256.Sum256([]byte(strings.TrimSpace(authz[7:])))
		rec, err := h.DB.GetTokenByHash(ctx, hex.EncodeToString(sum[:]))
		return err == nil && !rec.Revoked
	}
	token, err := c.Cookie(middleware.SessionCookie)
	if err != nil || token == "" {
		return false
	}
	_, err = h.Sessions.Get(ctx, token)
	return err == nil
}

// WSMonitoring pushes {type:"status", data:<proxy/status>} every 5 seconds.
func (h *Handlers) WSMonitoring(c *gin.Context) {
	if !h.requireMonitoringWS(c) {
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	go func() { // detect client disconnect
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	send := func() bool {
		if !h.wsStillAuthorized(c, ctx) {
			return false
		}
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(gin.H{"type": "status", "data": h.statusPayload(ctx)}) == nil
	}
	if !send() {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !send() {
				return
			}
		}
	}
}

// WSLogs streams node proxy log tails as agents report them in heartbeats
// (the central panel has no Docker access of its own).
func (h *Handlers) WSLogs(c *gin.Context) {
	if !h.requireMonitoringWS(c) {
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				cancel()
				return
			}
		}
	}()

	send := func(line string) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(gin.H{"type": "log", "line": line}) == nil
	}
	seen := map[int64]string{}
	push := func() bool {
		if !h.wsStillAuthorized(c, ctx) {
			return false
		}
		nodes, err := h.DB.ListNodes(ctx)
		if err != nil {
			return true
		}
		any := false
		for _, n := range nodes {
			if n.LogsTail == "" || seen[n.ID] == n.LogsTail {
				continue
			}
			any = true
			seen[n.ID] = n.LogsTail
			for _, line := range strings.Split(strings.TrimRight(n.LogsTail, "\n"), "\n") {
				if !send("[" + n.Name + "] " + line) {
					return false
				}
			}
		}
		if !any && len(seen) == 0 {
			if !send("waiting for node agents to report proxy logs (heartbeat carries the log tail)…") {
				return false
			}
			seen[-1] = "waiting"
		}
		return true
	}
	if !push() {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !push() {
				return
			}
		}
	}
}
