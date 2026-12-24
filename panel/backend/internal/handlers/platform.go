package handlers

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/config"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

// statusPayload builds the /proxy/status body (also pushed over WebSocket).
func (h *Handlers) statusPayload(ctx context.Context) gin.H {
	host := utils.ReadHostMetrics()
	subs, _ := h.DB.ListSubscriptions(ctx)
	active := 0
	attention := []gin.H{}
	soon := time.Now().AddDate(0, 0, 7)
	for _, s := range subs {
		if s.Status == "active" {
			active++
		}
		expiringSoon := s.ExpiresAt != nil && s.ExpiresAt.Before(soon)
		if s.Status != "active" || expiringSoon {
			if len(attention) < 20 {
				attention = append(attention, gin.H{
					"id": s.ID, "name": s.Name, "status": s.Status, "expires_at": s.ExpiresAt,
				})
			}
		}
	}
	// Proxy services run on nodes; the central panel only aggregates the
	// agents' reported metrics (it never relays proxy traffic).
	running := false
	container := ""
	var cpu, mem float64
	var netIn, netOut int64
	nodes, _ := h.DB.ListNodes(ctx)
	onlineNodes := 0
	for i := range nodes {
		services.DecorateNodeStatus(&nodes[i])
		if nodes[i].Status == "online" || nodes[i].Status == "degraded" {
			onlineNodes++
		}
		if nodes[i].Metrics != nil && nodes[i].Metrics.ProxyRunning &&
			(nodes[i].Status == "online" || nodes[i].Status == "degraded") {
			running = true
			container = nodes[i].Name
			cpu += nodes[i].Metrics.CPUPct
			mem += nodes[i].Metrics.RAMPct
			netIn += nodes[i].Metrics.NetIn
			netOut += nodes[i].Metrics.NetOut
		}
	}
	return gin.H{
		"running": running, "container": container,
		"cpu": cpu, "mem": mem, "net_in": netIn, "net_out": netOut,
		"host": gin.H{
			"cpu_percent": host.CPUPercent, "mem_percent": host.MemPercent,
			"mem_used": host.MemUsed, "mem_total": host.MemTotal,
			"disk_percent": host.DiskPercent, "disk_used": host.DiskUsed,
			"disk_total": host.DiskTotal, "uptime_seconds": host.UptimeSeconds,
			"cpu_model": host.CPUModel, "kernel": host.Kernel, "cores": host.Cores,
		},
		"active_proxies": active, "total_proxies": len(subs),
		"nodes_total": len(nodes), "nodes_online": onlineNodes,
		"attention": attention,
		"version":   config.Version,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}
}

func (h *Handlers) ProxyStatus(c *gin.Context) {
	c.JSON(http.StatusOK, h.statusPayload(c.Request.Context()))
}

func (h *Handlers) ProxyAction(c *gin.Context) {
	h.withMutationLock(c, func() { h.proxyAction(c) })
}

func (h *Handlers) proxyAction(c *gin.Context) {
	action := c.Param("action")
	ctx := c.Request.Context()
	start := time.Now()
	nodes, err := h.DB.ListNodes(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var ok bool
	var message string
	switch action {
	case "start", "restart", "stop":
		queued := 0
		for _, n := range nodes {
			if n.AssignedProxies == 0 && !n.IsLocal {
				continue
			}
			var qerr error
			switch action {
			case "start":
				payload, perr := desiredPayload(ctx, h, n.ID)
				if perr != nil {
					qerr = perr
				} else {
					_, qerr = h.DB.CreateDeployment(ctx, n.ID, payload)
				}
			case "restart":
				_, qerr = h.DB.QueueNodeCommand(ctx, n.ID, "restart_proxy")
			case "stop":
				_, qerr = h.DB.QueueNodeCommand(ctx, n.ID, "stop_proxy")
			}
			if qerr == nil {
				queued++
				h.DB.NodeActivity(ctx, n.ID, actorName(c), "proxy."+action, "")
			}
		}
		ok = queued > 0
		message = fmt.Sprintf("%s command queued to %d node agent(s); agents apply it within seconds", action, queued)
	default:
		errJSON(c, http.StatusNotFound, "not_found", "unknown action")
		return
	}
	h.audit(c, "proxy."+action, "", map[bool]string{true: "ok", false: "fail"}[ok])
	c.JSON(http.StatusOK, gin.H{
		"ok": ok, "action": action, "message": message,
		"output": utils.Redact(message), "duration_ms": time.Since(start).Milliseconds(),
	})
}

// desiredPayload builds the apply_config payload for a node. A database
// error must abort: queueing an empty desired state would delete every
// container on the node.
func desiredPayload(ctx context.Context, h *Handlers, nodeID int64) ([]byte, error) {
	desired, err := h.DB.ActiveSecretsByNodePort(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	ports := map[string][]string{}
	for port, secrets := range desired {
		ports[strconv.Itoa(port)] = secrets
	}
	return json.Marshal(map[string]any{"ports": ports, "tag": h.settings(ctx).ProxyTag})
}

func (h *Handlers) ProxyLinks(c *gin.Context) {
	ctx := c.Request.Context()
	settings := h.settings(ctx)
	subs, err := h.DB.ListSubscriptions(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	decorated := h.decorateAll(ctx, subs, settings)
	links := []gin.H{}
	idx := 0
	for _, sub := range decorated {
		if sub.Status != "active" ||
			(sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now())) {
			continue // expired secrets are not deployed; do not hand out links
		}
		idx++
		links = append(links, gin.H{
			"index": idx, "secure": sub.LinkSecure, "classic": sub.LinkClassic,
			"secure_ip": sub.LinkIP, "secure_domain": sub.LinkDomain,
			"node_id": sub.NodeID, "node_name": sub.NodeName, "port": sub.Port,
		})
	}
	host := settings.PublicDomain
	if host == "" {
		host = settings.ServerIP
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "host": host, "server_ip": settings.ServerIP,
		"public_domain": settings.PublicDomain, "port": h.Cfg.MTProxyPort,
		"secret_count": len(links), "links": links,
	})
}

func (h *Handlers) ProxyLogs(c *gin.Context) {
	ctx := c.Request.Context()
	nodeID := queryInt(c, "node_id", 0)
	nodes, err := h.DB.ListNodes(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var sb strings.Builder
	found := false
	for _, n := range nodes {
		if nodeID > 0 && n.ID != int64(nodeID) {
			continue
		}
		if strings.TrimSpace(n.LogsTail) == "" {
			continue
		}
		found = true
		sb.WriteString("=== " + n.Name + " ===\n")
		sb.WriteString(n.LogsTail)
		if !strings.HasSuffix(n.LogsTail, "\n") {
			sb.WriteString("\n")
		}
	}
	if !found {
		c.JSON(http.StatusOK, gin.H{"lines": "", "error": "no node agent has reported proxy logs yet (agent heartbeat carries the log tail)"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"lines": sb.String()})
}

// UpdateSponsoredTag lets sponsored.manage holders save the TAG without
// needing full settings access.
func (h *Handlers) UpdateSponsoredTag(c *gin.Context) {
	h.withMutationLock(c, func() { h.updateSponsoredTag(c) })
}

func (h *Handlers) updateSponsoredTag(c *gin.Context) {
	var req struct {
		ProxyTag string `json:"proxy_tag"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid request body")
		return
	}
	tag := strings.ToLower(strings.TrimSpace(req.ProxyTag))
	if tag != "" && !utils.ValidHex32(tag) {
		badRequest(c, "proxy_tag must be empty or 32 hex characters")
		return
	}
	ctx := c.Request.Context()
	if err := h.DB.SetSetting(ctx, "proxy_tag", tag); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	nodes, err := h.DB.ListNodes(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	ids := []int64{}
	for _, n := range nodes {
		if n.AssignedProxies > 0 || n.IsLocal {
			ids = append(ids, n.ID)
		}
	}
	// applyNodes with no ids means "every node"; only call it with an
	// explicit list here so a node-less panel does not redeploy blindly.
	apply := services.ApplyResult{Applied: true, FailedPorts: []int{}, Detail: "no node reapply needed"}
	if len(ids) > 0 {
		apply = h.applyNodes(ctx, ids...)
	}
	h.audit(c, "sponsored.tag", "", "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true, "tag_configured": tag != "", "apply": apply})
}

func (h *Handlers) Sponsored(c *gin.Context) {
	ctx := c.Request.Context()
	settings := h.settings(ctx)
	lang := c.Query("lang")
	server := settings.PublicDomain
	if server == "" {
		server = settings.ServerIP
	}
	firstHint := ""
	if subs, err := h.DB.ListSubscriptions(ctx); err == nil {
		for _, sub := range subs {
			if sub.Status == "active" &&
				(sub.ExpiresAt == nil || sub.ExpiresAt.After(time.Now())) {
				firstHint = utils.SecretHint(sub.Secret)
				break
			}
		}
	}
	var steps []string
	if lang == "en" {
		steps = []string{
			"Open @MTProxyBot in Telegram and send /newproxy.",
			fmt.Sprintf("Send the server address: %s", orPlaceholder(server, "your server IP/domain")),
			fmt.Sprintf("Send the port: %d", h.Cfg.MTProxyPort),
			"Send one active secret of this proxy when the bot asks for it.",
			"The bot replies with a 32-character hex TAG (sponsored proxy tag).",
			"Paste the TAG in Settings → Sponsored TAG and save; the container is recreated with it.",
			"Wait a few minutes, then check the sponsored channel appears for connected users.",
		}
	} else {
		steps = []string{
			"در تلگرام @MTProxyBot را باز کنید و دستور /newproxy را بفرستید.",
			fmt.Sprintf("آدرس سرور را بفرستید: %s", orPlaceholder(server, "آی‌پی یا دامنه سرور شما")),
			fmt.Sprintf("پورت را بفرستید: %d", h.Cfg.MTProxyPort),
			"وقتی ربات سکرت خواست، یکی از سکرت‌های فعال این پروکسی را بفرستید.",
			"ربات یک TAG سی‌ودو کاراکتری هگز (تگ پروکسی اسپانسری) برمی‌گرداند.",
			"TAG را در تنظیمات ← تگ اسپانسری وارد و ذخیره کنید؛ کانتینر با آن بازسازی می‌شود.",
			"چند دقیقه صبر کنید و نمایش کانال اسپانسری برای کاربران متصل را بررسی کنید.",
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"tag_configured":      settings.ProxyTag != "",
		"server":              server,
		"port":                h.Cfg.MTProxyPort,
		"steps":               steps,
		"registration_server": server,
		"registration_port":   h.Cfg.MTProxyPort,
		"first_secret_hint":   firstHint,
	})
}

func orPlaceholder(v, placeholder string) string {
	if v == "" {
		return placeholder
	}
	return v
}

func (h *Handlers) GetSettings(c *gin.Context) {
	settings := h.settings(c.Request.Context())
	publicHost := settings.PublicDomain
	if publicHost == "" {
		publicHost = settings.ServerIP
	}
	masterActive := 0
	if local, err := h.DB.LocalNode(c.Request.Context()); err == nil {
		masterActive = local.ActiveProxies
	}
	c.JSON(http.StatusOK, gin.H{
		"master_as_proxy_node":       settings.MasterAsProxyNode,
		"master_node_active_proxies": masterActive,
		"public_host":                publicHost,
		"public_domain":              settings.PublicDomain,
		"server_ip":                  settings.ServerIP,
		"server_ip_detected":         utils.DetectPublicIP(),
		"proxy_tag_configured":       settings.ProxyTag != "",
		"sample_interval":            settings.SampleInterval,
		"auto_backup_enabled":        settings.AutoBackupEnabled,
		"auto_backup_hours":          settings.AutoBackupHours,
		"auto_backup_keep":           settings.AutoBackupKeep,
		"backup_encrypt":             settings.BackupEncrypt,
		"github_url":                 settings.GithubURL,
	})
}

// PublicBranding exposes only the owner brand links and panel version so
// the login page and sidebar footer can render them before/without a
// settings permission. Nothing sensitive is included.
func (h *Handlers) PublicBranding(c *gin.Context) {
	settings := h.settings(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"github_url": settings.GithubURL,
		"version":    config.Version,
	})
}

type settingsRequest struct {
	PublicDomain      *string `json:"public_domain"`
	ServerIP          *string `json:"server_ip"`
	ProxyTag          *string `json:"proxy_tag"`
	SampleInterval    *int    `json:"sample_interval"`
	AutoBackupEnabled *bool   `json:"auto_backup_enabled"`
	AutoBackupHours   *int    `json:"auto_backup_hours"`
	AutoBackupKeep    *int    `json:"auto_backup_keep"`
	BackupEncrypt     *bool   `json:"backup_encrypt"`
	MasterAsProxyNode *bool   `json:"master_as_proxy_node"`
	GithubURL         *string `json:"github_url"`
}

func (h *Handlers) UpdateSettings(c *gin.Context) {
	h.withMutationLock(c, func() { h.updateSettings(c) })
}

func (h *Handlers) updateSettings(c *gin.Context) {
	var req settingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	ctx := c.Request.Context()
	changed := []string{}
	tagChanged := false
	// Validate everything first, then write: a rejected field must not
	// leave earlier fields already saved.
	pending := [][2]string{}
	set := func(key, value string) bool {
		pending = append(pending, [2]string{key, value})
		changed = append(changed, key)
		return true
	}
	flush := func() bool {
		if len(pending) == 0 {
			return true
		}
		if err := h.DB.SetSettings(ctx, pending); err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return false
		}
		pending = nil
		return true
	}
	if req.PublicDomain != nil {
		v := strings.ToLower(strings.TrimSpace(*req.PublicDomain))
		if v != "" && !utils.ValidDomain(v) {
			badRequest(c, "public_domain is not a valid domain")
			return
		}
		if !set("public_domain", v) {
			return
		}
	}
	if req.ServerIP != nil {
		v := strings.TrimSpace(*req.ServerIP)
		if v != "" && !utils.ValidPublicIPString(v) {
			badRequest(c, "server_ip must be a public IP address")
			return
		}
		if !set("server_ip", v) {
			return
		}
	}
	if req.ProxyTag != nil {
		v := strings.ToLower(strings.TrimSpace(*req.ProxyTag))
		if v != "" && !utils.ValidHex32(v) {
			badRequest(c, "proxy_tag must be 32 hex characters (from @MTProxyBot)")
			return
		}
		if !set("proxy_tag", v) {
			return
		}
		tagChanged = true
	}
	if req.SampleInterval != nil {
		if *req.SampleInterval < 15 || *req.SampleInterval > 3600 {
			badRequest(c, "sample_interval must be 15-3600 seconds")
			return
		}
		if !set("sample_interval", strconv.Itoa(*req.SampleInterval)) {
			return
		}
	}
	if req.AutoBackupEnabled != nil {
		if !set("auto_backup_enabled", strconv.FormatBool(*req.AutoBackupEnabled)) {
			return
		}
	}
	if req.AutoBackupHours != nil {
		if *req.AutoBackupHours < 1 || *req.AutoBackupHours > 720 {
			badRequest(c, "auto_backup_hours must be 1-720")
			return
		}
		if !set("auto_backup_hours", strconv.Itoa(*req.AutoBackupHours)) {
			return
		}
	}
	if req.AutoBackupKeep != nil {
		if *req.AutoBackupKeep < 1 || *req.AutoBackupKeep > 365 {
			badRequest(c, "auto_backup_keep must be 1-365")
			return
		}
		if !set("auto_backup_keep", strconv.Itoa(*req.AutoBackupKeep)) {
			return
		}
	}
	if req.BackupEncrypt != nil {
		if !set("backup_encrypt", strconv.FormatBool(*req.BackupEncrypt)) {
			return
		}
	}
	if req.GithubURL != nil {
		v, valid := utils.NormalizeBrandURL(*req.GithubURL, "github")
		if !valid {
			badRequest(c, "github_url must be an https://github.com/... address")
			return
		}
		if !set("github_url", v) {
			return
		}
	}
	if req.MasterAsProxyNode != nil {
		if !set("master_as_proxy_node", strconv.FormatBool(*req.MasterAsProxyNode)) {
			return
		}
	}
	if !flush() {
		return
	}
	warning := ""
	// Keep the local node row in sync with settings (endpoint + switch)
	// after the settings themselves are durably written.
	if local, err := h.DB.LocalNode(ctx); err == nil {
		settings := h.settings(ctx)
		local.PublicIP = settings.ServerIP
		local.PublicDomain = settings.PublicDomain
		local.Enabled = settings.MasterAsProxyNode
		local.Maintenance = !settings.MasterAsProxyNode
		if err := h.DB.UpdateNode(ctx, local); err != nil {
			warning = "settings saved, but syncing the local node failed: " + err.Error()
		}
		if req.MasterAsProxyNode != nil {
			h.DB.NodeActivity(ctx, local.ID, actorName(c), "node.master_switch",
				strconv.FormatBool(*req.MasterAsProxyNode))
			if !*req.MasterAsProxyNode && local.ActiveProxies > 0 {
				warning = fmt.Sprintf("%d active proxy(ies) still run on the master server; move them to another node from the Proxies list — nothing was deleted", local.ActiveProxies)
			}
		}
	}
	apply := services.ApplyResult{Applied: true, FailedPorts: []int{}, Detail: "no node reapply needed"}
	if tagChanged {
		apply = h.applyNodes(ctx) // TAG change redeploys every node
	}
	h.audit(c, "settings.update", strings.Join(changed, ","), "ok")
	resp := gin.H{"ok": true, "changed": changed, "apply": apply}
	if warning != "" {
		resp["warning"] = warning
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handlers) Ports(c *gin.Context) {
	ctx := c.Request.Context()
	// Published ports are reported per node by its agent; the central
	// panel itself publishes no proxy ports.
	nodes, _ := h.DB.ListNodes(ctx)
	type publishedPort struct {
		Container string `json:"container"`
		Ports     string `json:"ports"`
		Status    string `json:"status"`
		Node      string `json:"node"`
	}
	published := []publishedPort{}
	subs, _ := h.DB.ListSubscriptions(ctx)
	usedMap := map[int]bool{}
	seen := map[string]bool{}
	nodeName := map[int64]string{}
	for _, n := range nodes {
		nodeName[n.ID] = n.Name
	}
	for _, sub := range subs {
		usedMap[sub.Port] = true
		key := fmt.Sprintf("%d:%d", sub.NodeID, sub.Port)
		if sub.Status == "active" && !seen[key] {
			seen[key] = true
			published = append(published, publishedPort{
				Container: fmt.Sprintf("mtproxy-official-%d", sub.Port),
				Ports:     fmt.Sprintf("%d->443/tcp", sub.Port),
				Status:    sub.DeploymentStatus,
				Node:      nodeName[sub.NodeID],
			})
		}
	}
	used := []int{}
	for p := range usedMap {
		used = append(used, p)
	}
	sort.Ints(used)
	var check any
	if v := c.Query("check"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || !utils.ValidProxyPort(port) {
			check = gin.H{"port": port, "available": false, "detail": "port must be 443 or 1024-65535"}
		} else if usedMap[port] {
			check = gin.H{"port": port, "available": true, "detail": "port is used by this panel's proxies on their nodes"}
		} else if local, err := h.DB.LocalNode(ctx); err == nil && h.portConflict(c, local.ID, port) {
			check = gin.H{"port": port, "available": false, "detail": "port is already in use on the master host (remote nodes may still be free)"}
		} else {
			check = gin.H{"port": port, "available": true, "detail": "port appears free on the master host"}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"published": published, "used_ports": used,
		"proxy_port": h.Cfg.MTProxyPort, "check": check,
	})
}

func (h *Handlers) HealthChecks(c *gin.Context) {
	ctx := c.Request.Context()
	fa := c.Query("lang") != "en"
	msg := func(en, faText string) string {
		if fa {
			return faText
		}
		return en
	}
	type check struct {
		Key    string `json:"key"`
		Status string `json:"status"` // ok | warn | fail
		Detail string `json:"detail"`
	}
	checks := []check{}
	add := func(key, status, detail string) {
		checks = append(checks, check{key, status, detail})
	}

	if err := h.DB.Ping(ctx); err != nil {
		add("database", "fail", msg("PostgreSQL unreachable: ", "پایگاه‌داده در دسترس نیست: ")+err.Error())
	} else {
		add("database", "ok", msg("PostgreSQL connected", "اتصال به PostgreSQL برقرار است"))
	}
	if err := h.Sessions.Ping(ctx); err != nil {
		add("redis", "warn", msg("Redis unreachable; in-memory session fallback", "Redis در دسترس نیست؛ نشست‌ها موقت‌اند"))
	} else {
		add("redis", "ok", msg("Redis connected", "اتصال به Redis برقرار است"))
	}
	subs, _ := h.DB.ListSubscriptions(ctx)
	activeSecrets := 0
	portsByNode := map[int64]map[int]int{}
	for _, sub := range subs {
		if sub.Status == "active" {
			activeSecrets++
			if portsByNode[sub.NodeID] == nil {
				portsByNode[sub.NodeID] = map[int]int{}
			}
			portsByNode[sub.NodeID][sub.Port]++
		}
	}
	overLimit := false
	for _, ports := range portsByNode {
		for _, count := range ports {
			if count > 16 {
				overLimit = true
			}
		}
	}
	nodes, _ := h.DB.ListNodes(ctx)
	online, unhealthy := 0, []string{}
	for i := range nodes {
		services.DecorateNodeStatus(&nodes[i])
		switch nodes[i].Status {
		case "online", "degraded":
			online++
		case "unhealthy", "offline":
			if nodes[i].ActiveProxies > 0 {
				unhealthy = append(unhealthy, nodes[i].Name+" ("+nodes[i].Status+")")
			}
		}
	}
	if len(nodes) == 0 {
		add("nodes", "fail", msg("no nodes registered", "هیچ نودی ثبت نشده است"))
	} else if len(unhealthy) > 0 {
		add("nodes", "fail", msg("nodes with active proxies are not healthy: ", "نودهای دارای پروکسی فعال سالم نیستند: ")+strings.Join(unhealthy, ", "))
	} else {
		add("nodes", "ok", fmt.Sprintf(msg("%d/%d nodes online", "%d از %d نود آنلاین"), online, len(nodes)))
	}
	settings := h.settings(ctx)
	if !settings.MasterAsProxyNode {
		if local, err := h.DB.LocalNode(ctx); err == nil && local.ActiveProxies > 0 {
			add("master_node", "warn", fmt.Sprintf(msg("master-as-proxy-node is off but %d active proxy(ies) still run on the master; move them to another node", "سرور اصلی به‌عنوان نود خاموش است ولی %d پروکسی فعال هنوز روی آن است؛ به نود دیگر منتقل کنید"), local.ActiveProxies))
		} else {
			add("master_node", "ok", msg("central server is management-only (master-as-proxy-node off)", "سرور مرکزی فقط مدیریت است (نود اصلی خاموش)"))
		}
	}
	if overLimit {
		add("instances", "fail", msg("a node port exceeds 16 secrets (official image limit)", "یک پورت نود بیش از ۱۶ سکرت دارد"))
	} else {
		add("instances", "ok", fmt.Sprintf(msg("%d active secrets across %d node(s)", "%d سکرت فعال روی %d نود"), activeSecrets, len(nodes)))
	}
	host := utils.ReadHostMetrics()
	if host.DiskPercent >= 95 {
		add("disk", "fail", fmt.Sprintf(msg("disk %.1f%% full", "دیسک %.1f%% پر است"), host.DiskPercent))
	} else if host.DiskPercent >= 85 {
		add("disk", "warn", fmt.Sprintf(msg("disk %.1f%% full", "دیسک %.1f%% پر است"), host.DiskPercent))
	} else {
		add("disk", "ok", fmt.Sprintf(msg("disk %.1f%% used", "مصرف دیسک %.1f%%"), host.DiskPercent))
	}
	if err := os.MkdirAll(h.Cfg.BackupDir, 0o700); err != nil {
		add("backups", "fail", msg("backup dir not writable: ", "پوشه پشتیبان قابل نوشتن نیست: ")+err.Error())
	} else if count, latest := h.Backups.CountLatest(); count > 0 {
		add("backups", "ok", fmt.Sprintf(msg("%d backup(s), latest %s", "%d پشتیبان، آخرین: %s"), count, latest))
	} else {
		add("backups", "warn", msg("no backups yet", "هنوز پشتیبانی گرفته نشده"))
	}

	overall := "ok"
	for _, ch := range checks {
		if ch.Status == "fail" {
			overall = "fail"
			break
		}
		if ch.Status == "warn" {
			overall = "warn"
		}
	}
	c.JSON(http.StatusOK, gin.H{"overall": overall, "checks": checks, "version": config.Version})
}

func (h *Handlers) AuditLog(c *gin.Context) {
	entries, err := h.DB.SearchAudit(c.Request.Context(), c.Query("q"), c.Query("result"), queryInt(c, "limit", 100))
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

func (h *Handlers) TrafficHistory(c *gin.Context) {
	samples, err := h.DB.RecentSamples(c.Request.Context(), queryInt(c, "limit", 120))
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"samples": samples})
}

func (h *Handlers) HostHistory(c *gin.Context) {
	samples, err := h.DB.RecentSamples(c.Request.Context(), queryInt(c, "limit", 120))
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	out := []gin.H{}
	for _, s := range samples {
		out = append(out, gin.H{"ts": s.TS, "host_cpu": s.HostCPU, "host_mem": s.HostMem})
	}
	c.JSON(http.StatusOK, gin.H{"samples": out})
}

func (h *Handlers) TrafficExportCSV(c *gin.Context) {
	samples, err := h.DB.RecentSamples(c.Request.Context(), queryInt(c, "limit", 5000))
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if hours := queryInt(c, "hours", 0); hours > 0 && hours <= 24*30 {
		cutoff := time.Now().Add(-time.Duration(hours) * time.Hour)
		filtered := samples[:0]
		for _, s := range samples {
			if !s.TS.Before(cutoff) {
				filtered = append(filtered, s)
			}
		}
		samples = filtered
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="traffic.csv"`)
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"ts", "running", "cpu", "mem", "net_in", "net_out", "host_cpu", "host_mem"})
	for _, s := range samples {
		_ = w.Write([]string{
			s.TS.Format(time.RFC3339), strconv.FormatBool(s.Running),
			strconv.FormatFloat(s.CPU, 'f', 2, 64), strconv.FormatFloat(s.Mem, 'f', 2, 64),
			strconv.FormatInt(s.NetIn, 10), strconv.FormatInt(s.NetOut, 10),
			strconv.FormatFloat(s.HostCPU, 'f', 2, 64), strconv.FormatFloat(s.HostMem, 'f', 2, 64),
		})
	}
	w.Flush()
}
