package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/config"
	"mtproxy/internal/middleware"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

type Handlers struct {
	Cfg      *config.Config
	DB       *repositories.DB
	Sessions services.SessionStore
	Backups  *services.BackupService
	Auth     *middleware.Authenticator
	Log      *slog.Logger
	// AgentInstallScriptPath optionally points at scripts/install-agent.sh
	// served at /agent/install-agent.sh (no secrets in the script).
	AgentInstallScriptPath string
	AgentBinaryPath        string
}

func errJSON(c *gin.Context, status int, code, message string) {
	middleware.Error(c, status, code, message)
}

func badRequest(c *gin.Context, message string) {
	errJSON(c, http.StatusBadRequest, "bad_request", message)
}

func actorName(c *gin.Context) string {
	if u := middleware.CurrentUser(c); u != nil {
		return u.Username
	}
	return ""
}

func (h *Handlers) audit(c *gin.Context, action, target, result string) {
	actor := ""
	if u := middleware.CurrentUser(c); u != nil {
		actor = u.Username
	}
	h.DB.Audit(c.Request.Context(), actor, action, target, result, c.ClientIP())
}

// withMutationLock serializes desired-state mutations and the deployments
// they queue (see repositories.MutationLockKey). Handlers that already hold
// it must not call another locking handler.
func (h *Handlers) withMutationLock(c *gin.Context, fn func()) {
	h.lockMutation(c, fn, true)
}

// withMutationLockQuiet is for best-effort work after the main operation
// already succeeded (agent registration): a lock failure must not turn the
// successful response into an error the caller would retry destructively.
func (h *Handlers) withMutationLockQuiet(c *gin.Context, fn func()) {
	h.lockMutation(c, fn, false)
}

func (h *Handlers) lockMutation(c *gin.Context, fn func(), writeErr bool) {
	err := h.DB.WithAdvisoryLock(c.Request.Context(), repositories.MutationLockKey, func() error {
		fn()
		return nil
	})
	if err != nil && writeErr && !c.Writer.Written() {
		errJSON(c, http.StatusInternalServerError, "db_error", "could not acquire mutation lock: "+err.Error())
	}
}

func (h *Handlers) settings(ctx context.Context) models.Settings {
	return services.LoadSettings(ctx, h.DB, h.Cfg)
}

// applyNodes queues a versioned deployment to each affected node (or every
// node when nodeIDs is empty). The central panel never touches Docker or
// proxy traffic itself; node agents apply the desired secret set.
func (h *Handlers) applyNodes(ctx context.Context, nodeIDs ...int64) services.ApplyResult {
	if len(nodeIDs) == 0 {
		nodes, err := h.DB.ListNodes(ctx)
		if err != nil {
			return services.ApplyResult{Applied: false, FailedPorts: []int{}, Detail: "load nodes: " + err.Error()}
		}
		for _, n := range nodes {
			nodeIDs = append(nodeIDs, n.ID)
		}
	}
	return services.ReconcileNodes(ctx, h.DB, h.settings(ctx), nodeIDs)
}

// decorate fills secret_hint and dual IP/domain links from the assigned
// node's public endpoint (never the central server for remote nodes).
func (h *Handlers) decorate(ctx context.Context, s *models.Subscription, settings models.Settings, nodesByID map[int64]*models.Node) {
	s.SecretHint = utils.SecretHint(s.Secret)
	ip, domain := settings.ServerIP, settings.PublicDomain
	if node, ok := nodesByID[s.NodeID]; ok && node != nil {
		s.NodeName = node.Name
		ip, domain = services.NodeEndpoint(node, settings)
	}
	s.ServerIP = ip
	s.PublicDomain = domain
	links := utils.BuildLinks(ip, domain, s.Port, s.Secret)
	s.LinkSecure = links.Secure
	s.LinkClassic = links.Classic
	s.LinkIP = links.IP
	s.LinkDomain = links.Domain
}

func (h *Handlers) decorateAll(ctx context.Context, subs []models.Subscription, settings models.Settings) []models.Subscription {
	nodes, _ := h.DB.ListNodes(ctx)
	byID := map[int64]*models.Node{}
	for i := range nodes {
		byID[nodes[i].ID] = &nodes[i]
	}
	for i := range subs {
		h.decorate(ctx, &subs[i], settings, byID)
	}
	if subs == nil {
		return []models.Subscription{}
	}
	return subs
}

func parseID(c *gin.Context, param string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(param), 10, 64)
	if err != nil || id <= 0 {
		badRequest(c, "invalid id")
		return 0, false
	}
	return id, true
}

func queryInt(c *gin.Context, key string, def int) int {
	if v := c.Query(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// Register mounts all routes. Note on paths: gin's router cannot have a static
// segment (/admins/me, /subscriptions/bulk) beside a param (/admins/:username)
// at the same level, so those are dispatched inside the param handlers while
// keeping the exact public URLs from the API contract.
func (h *Handlers) Register(r *gin.Engine) {
	r.GET("/health", h.Health)
	r.GET("/ready", h.Ready)
	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true, "service": "mtproxy-panel", "version": config.Version})
	})

	api := r.Group("/api/v1")
	api.GET("/health", h.Health)
	api.GET("/ready", h.Ready)
	api.GET("/public/branding", h.PublicBranding)

	loginLimiter := middleware.NewRateLimiter(20, time.Minute)
	api.POST("/auth/login", loginLimiter.Middleware(), h.Login)

	perm := middleware.RequirePermission
	g := api.Group("", h.Auth.Auth(), middleware.CSRF())

	g.POST("/auth/logout", h.Logout)
	g.GET("/auth/me", h.Me)

	// Admins & account
	g.GET("/admins", perm("admins.manage"), h.ListAdmins)
	g.POST("/admins", perm("admins.manage"), h.CreateAdmin)
	g.PUT("/admins/:username", h.UpdateAdmin) // permission checked inside (me vs others)
	g.DELETE("/admins/:username", perm("admins.manage"), h.DeleteAdmin)
	g.POST("/admins/:username/revoke-sessions", h.RevokeSessions)
	g.PUT("/admins/:username/username", middleware.RequireSession(), h.ChangeMyUsername) // :username must be "me"
	g.PUT("/admins/:username/password", middleware.RequireSession(), h.ChangeMyPassword)
	g.GET("/admins/:username/tokens", h.ListTokens)
	g.POST("/admins/:username/tokens", middleware.RequireSession(), h.CreateToken)
	g.DELETE("/admins/:username/tokens/:id", middleware.RequireSession(), h.DeleteToken)

	// Subscriptions
	g.GET("/subscriptions", perm("proxies.view"), h.ListSubscriptions)
	g.POST("/subscriptions", perm("proxies.manage"), h.CreateSubscription)
	g.PUT("/subscriptions/:id", perm("proxies.manage"), h.UpdateSubscription)
	g.POST("/subscriptions/:id", h.SubscriptionBulk)           // id segment == "bulk"
	g.POST("/subscriptions/:id/:action", h.SubscriptionAction) // suspend|reactivate|renew|delete|test, id=bulk
	g.GET("/subscriptions/:id/traffic", perm("traffic.view"), h.SubscriptionTraffic)
	g.POST("/subscriptions/:id/move", perm("proxies.manage"), h.MoveSubscription)

	// Nodes (multi-node management)
	g.GET("/nodes", perm("nodes.view"), h.ListNodes)
	g.POST("/nodes", perm("nodes.manage"), h.CreateNode)
	g.GET("/nodes/:id", perm("nodes.view"), h.GetNode)
	g.PUT("/nodes/:id", perm("nodes.manage"), h.UpdateNode)
	g.DELETE("/nodes/:id", perm("nodes.manage"), h.DeleteNode)
	// /nodes/ssh/test, /nodes/ssh/install and /nodes/install-jobs/:id share
	// the :id segment (gin cannot mix static and param siblings), so they
	// are dispatched inside these handlers keeping the public URLs exact.
	sshLimiter := middleware.NewRateLimiter(10, time.Minute)
	g.POST("/nodes/:id/:action", perm("nodes.manage"), sshLimiter.Middleware(), h.NodeActionDispatch)
	g.GET("/nodes/:id/:sub", perm("nodes.view"), h.NodeSubDispatch)

	// Proxy / monitoring
	g.GET("/proxy/status", perm("monitoring.view"), h.ProxyStatus)
	g.POST("/proxy/:action", perm("proxies.manage"), h.ProxyAction) // start|restart|stop
	g.GET("/proxy/links", perm("proxies.view"), h.ProxyLinks)
	g.GET("/proxy/logs", perm("monitoring.view"), h.ProxyLogs)
	g.GET("/sponsored", perm("sponsored.manage"), h.Sponsored)
	g.PUT("/sponsored/tag", perm("sponsored.manage"), h.UpdateSponsoredTag)
	g.GET("/settings", perm("settings.manage"), h.GetSettings)
	g.PUT("/settings", perm("settings.manage"), h.UpdateSettings)
	g.GET("/ports", perm("monitoring.view"), h.Ports)
	g.GET("/health-checks", perm("monitoring.view"), h.HealthChecks)
	g.GET("/audit", perm("audit.view"), h.AuditLog)
	g.GET("/traffic/history", perm("traffic.view"), h.TrafficHistory)
	g.GET("/traffic/export.csv", perm("traffic.view"), h.TrafficExportCSV)
	g.GET("/host/history", perm("monitoring.view"), h.HostHistory)

	// Backups
	g.POST("/backups", perm("backups.manage"), h.CreateBackup)
	g.GET("/backups", perm("backups.manage"), h.ListBackups)
	g.GET("/backups/:name/download", perm("backups.manage"), h.DownloadBackup)
	g.POST("/backups/:name/restore", perm("backups.manage"), h.RestoreBackup)
	g.DELETE("/backups/:name", perm("backups.manage"), h.DeleteBackup)

	// Node agent protocol (signed requests; no panel session)
	agentLimiter := middleware.NewRateLimiter(600, time.Minute)
	api.POST("/agent/register", agentLimiter.Middleware(), h.AgentRegister)
	api.POST("/agent/heartbeat", agentLimiter.Middleware(), h.AgentHeartbeat)
	api.GET("/agent/commands", agentLimiter.Middleware(), h.AgentCommands)
	api.POST("/agent/commands/:id/result", agentLimiter.Middleware(), h.AgentCommandResult)
	api.POST("/agent/rotate-credential", agentLimiter.Middleware(), h.AgentRotateCredential)
	r.GET("/agent/install-agent.sh", h.AgentInstallScript)

	// WebSocket (cookie auth; checked inside)
	r.GET("/ws/monitoring", h.Auth.Auth(), h.WSMonitoring)
	r.GET("/ws/logs", h.Auth.Auth(), h.WSLogs)
}

func (h *Handlers) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ok": true, "version": config.Version})
}

func (h *Handlers) Ready(c *gin.Context) {
	ctx := c.Request.Context()
	dbOK := h.DB.Ping(ctx) == nil
	redisOK := h.Sessions.Ping(ctx) == nil
	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable
	}
	c.JSON(status, gin.H{"ok": dbOK, "db": dbOK, "redis": redisOK})
}
