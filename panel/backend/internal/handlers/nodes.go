package handlers

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/middleware"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

type nodeRequest struct {
	Name           string              `json:"name"`
	Host           string              `json:"host"`
	PublicIP       string              `json:"public_ip"`
	PublicDomain   string              `json:"public_domain"`
	ManagementPort int                 `json:"management_port"`
	Location       string              `json:"location"`
	OS             string              `json:"os"`
	Capacity       models.NodeCapacity `json:"capacity"`
}

func (r *nodeRequest) validate() string {
	r.Name = strings.TrimSpace(r.Name)
	r.Host = strings.TrimSpace(r.Host)
	r.PublicIP = strings.TrimSpace(r.PublicIP)
	r.PublicDomain = strings.ToLower(strings.TrimSpace(r.PublicDomain))
	r.Location = strings.TrimSpace(r.Location)
	r.OS = strings.TrimSpace(r.OS)
	if r.Name == "" || len(r.Name) > 128 {
		return "node name is required (max 128 chars)"
	}
	if r.Host == "" && r.PublicIP == "" && r.PublicDomain == "" {
		return "node IP address or hostname is required"
	}
	if r.Host != "" && net.ParseIP(r.Host) == nil && !utils.ValidDomain(r.Host) {
		return "host must be an IP address or a valid hostname"
	}
	if r.PublicIP != "" && net.ParseIP(r.PublicIP) == nil {
		return "public_ip must be an IP address"
	}
	if r.PublicDomain != "" && !utils.ValidDomain(r.PublicDomain) {
		return "public_domain is not a valid domain"
	}
	if r.ManagementPort < 0 || r.ManagementPort > 65535 {
		return "management_port out of range"
	}
	if len(r.Location) > 128 || len(r.OS) > 128 {
		return "location/os too long"
	}
	c := &r.Capacity
	if c.MaxConfigs < 0 || c.MaxConfigs > 100000 {
		return "capacity.max_configs out of range"
	}
	for _, v := range []float64{c.CPUPct, c.RAMPct, c.DiskPct} {
		if v < 0 || v > 100 {
			return "capacity thresholds must be 0-100 percent"
		}
	}
	if c.BandwidthMbps < 0 || c.BandwidthMbps > 1e6 {
		return "capacity.bandwidth_mbps out of range"
	}
	if c.CPUPct == 0 {
		c.CPUPct = 90
	}
	if c.RAMPct == 0 {
		c.RAMPct = 90
	}
	if c.DiskPct == 0 {
		c.DiskPct = 90
	}
	return ""
}

func (r *nodeRequest) toNode() models.Node {
	return models.Node{
		Name: r.Name, Host: r.Host, PublicIP: r.PublicIP, PublicDomain: r.PublicDomain,
		ManagementPort: r.ManagementPort, Location: r.Location, OS: r.OS, Capacity: r.Capacity,
	}
}

// panelBaseURL derives the panel origin for install commands. The Host
// header is client-controlled and lands inside a shell command the admin
// pastes into a terminal, so anything outside a strict host[:port] shape
// is replaced with a placeholder instead of being interpolated.
func panelBaseURL(c *gin.Context) string {
	scheme := "https"
	if c.Request.TLS == nil && c.GetHeader("X-Forwarded-Proto") != "https" {
		scheme = "http"
	}
	host := c.Request.Host
	for _, ch := range host {
		ok := ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' ||
			ch >= '0' && ch <= '9' || ch == '.' || ch == '-' ||
			ch == ':' || ch == '[' || ch == ']'
		if !ok {
			host = "YOUR_PANEL_HOST"
			break
		}
	}
	if host == "" {
		host = "YOUR_PANEL_HOST"
	}
	return scheme + "://" + host
}

func installCommand(c *gin.Context, token string) string {
	central := panelBaseURL(c)
	return fmt.Sprintf("curl -fsSL %s/agent/install-agent.sh -o install-agent.sh && sudo CENTRAL_URL=%s REGISTRATION_TOKEN=%s bash install-agent.sh",
		central, central, token)
}

func (h *Handlers) newRegistrationToken(c *gin.Context, nodeID int64) (string, bool) {
	token, err := utils.RandomHex(24)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
		return "", false
	}
	if err := h.DB.SetRegistrationToken(c.Request.Context(), nodeID, token, 24*time.Hour); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return "", false
	}
	return token, true
}

func nodesSummary(nodes []models.Node, depTotal, depApplied int) gin.H {
	s := gin.H{
		"total": len(nodes), "online": 0, "offline": 0, "degraded": 0,
		"unhealthy": 0, "maintenance": 0, "pending": 0,
		"assigned_proxies": 0, "active_services": 0,
		"avg_cpu": 0.0, "avg_ram": 0.0, "avg_disk": 0.0,
		"total_net_in": int64(0), "total_net_out": int64(0),
		"deployments_total": depTotal, "deployments_applied": depApplied,
		"deployment_success_rate": 0.0,
	}
	var cpu, ram, disk float64
	measured := 0
	for i := range nodes {
		n := &nodes[i]
		s[n.Status] = s[n.Status].(int) + 1
		s["assigned_proxies"] = s["assigned_proxies"].(int) + n.AssignedProxies
		if n.Metrics != nil && (n.Status == "online" || n.Status == "degraded" || n.Status == "unhealthy") {
			measured++
			cpu += n.Metrics.CPUPct
			ram += n.Metrics.RAMPct
			disk += n.Metrics.DiskPct
			s["total_net_in"] = s["total_net_in"].(int64) + n.Metrics.NetIn
			s["total_net_out"] = s["total_net_out"].(int64) + n.Metrics.NetOut
			if n.Metrics.ProxyRunning {
				s["active_services"] = s["active_services"].(int) + 1
			}
		}
	}
	if measured > 0 {
		s["avg_cpu"] = cpu / float64(measured)
		s["avg_ram"] = ram / float64(measured)
		s["avg_disk"] = disk / float64(measured)
	}
	if depTotal > 0 {
		s["deployment_success_rate"] = float64(depApplied) / float64(depTotal) * 100
	}
	return s
}

func (h *Handlers) ListNodes(c *gin.Context) {
	ctx := c.Request.Context()
	nodes, err := h.DB.ListNodes(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	for i := range nodes {
		services.DecorateNodeStatus(&nodes[i])
	}
	depTotal, depApplied, _ := h.DB.DeploymentStats(ctx)
	c.JSON(http.StatusOK, gin.H{"nodes": nodes, "summary": nodesSummary(nodes, depTotal, depApplied)})
}

func (h *Handlers) CreateNode(c *gin.Context) {
	var req nodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if msg := req.validate(); msg != "" {
		badRequest(c, msg)
		return
	}
	node := req.toNode()
	node.Enabled = true
	ctx := c.Request.Context()
	if err := h.DB.CreateNode(ctx, &node); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	token, ok := h.newRegistrationToken(c, node.ID)
	if !ok {
		_ = h.DB.DeleteNode(ctx, node.ID) // do not leave an orphan node behind
		return
	}
	services.DecorateNodeStatus(&node)
	h.DB.NodeActivity(ctx, node.ID, actorName(c), "node.create", node.Name)
	h.audit(c, "node.create", node.Name, "ok")
	c.JSON(http.StatusCreated, gin.H{
		"node": node, "registration_token": token,
		"install_command":        installCommand(c, token),
		"token_expires_in_hours": 24,
	})
}

func (h *Handlers) GetNode(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	node, err := h.DB.GetNode(ctx, id)
	if err != nil {
		nodeNotFound(c, err)
		return
	}
	services.DecorateNodeStatus(node)
	subs, _ := h.DB.NodeSubscriptions(ctx, id)
	deployments, _ := h.DB.ListDeployments(ctx, id, 50)
	activity, _ := h.DB.ListNodeActivity(ctx, id, 100)
	history, _ := h.DB.NodeMetricsHistory(ctx, id, 120)
	if deployments == nil {
		deployments = []models.NodeDeployment{}
	}
	if activity == nil {
		activity = []models.NodeActivity{}
	}
	if history == nil {
		history = []models.NodeMetrics{}
	}
	c.JSON(http.StatusOK, gin.H{
		"node": node, "proxies": h.decorateAll(ctx, subs, h.settings(ctx)),
		"deployments": deployments, "activity": activity, "metrics_history": history,
	})
}

func nodeNotFound(c *gin.Context, err error) {
	if err == repositories.ErrNotFound {
		errJSON(c, http.StatusNotFound, "not_found", "node not found")
		return
	}
	errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
}

func (h *Handlers) UpdateNode(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req nodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if msg := req.validate(); msg != "" {
		badRequest(c, msg)
		return
	}
	ctx := c.Request.Context()
	node, err := h.DB.GetNode(ctx, id)
	if err != nil {
		nodeNotFound(c, err)
		return
	}
	updated := req.toNode()
	updated.ID = id
	updated.Enabled = node.Enabled
	updated.Maintenance = node.Maintenance
	updated.IsLocal = node.IsLocal
	if err := h.DB.UpdateNode(ctx, &updated); err != nil {
		nodeNotFound(c, err)
		return
	}
	h.DB.NodeActivity(ctx, id, actorName(c), "node.update", updated.Name)
	h.audit(c, "node.update", updated.Name, "ok")
	fresh, err := h.DB.GetNode(ctx, id)
	if err != nil {
		nodeNotFound(c, err)
		return
	}
	services.DecorateNodeStatus(fresh)
	c.JSON(http.StatusOK, gin.H{"ok": true, "node": fresh})
}

func (h *Handlers) DeleteNode(c *gin.Context) {
	h.withMutationLock(c, func() { h.deleteNode(c) })
}

func (h *Handlers) deleteNode(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	node, err := h.DB.GetNode(ctx, id)
	if err != nil {
		nodeNotFound(c, err)
		return
	}
	if node.IsLocal {
		errJSON(c, http.StatusConflict, "local_node", "the master (local) node cannot be deleted; switch it off in Settings instead")
		return
	}
	groups, _, err := h.DB.NodeProxyCount(ctx, id)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if groups > 0 {
		errJSON(c, http.StatusConflict, "node_has_proxies",
			fmt.Sprintf("node %q still has %d assigned proxy configuration(s); move them to another node first", node.Name, groups))
		return
	}
	if err := h.DB.DeleteNode(ctx, id); err != nil {
		if strings.Contains(err.Error(), "foreign key") {
			errJSON(c, http.StatusConflict, "node_has_proxies",
				"node still has assigned proxies; move them to another node first")
			return
		}
		nodeNotFound(c, err)
		return
	}
	h.audit(c, "node.delete", node.Name, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) NodeAction(c *gin.Context) {
	h.withMutationLock(c, func() { h.nodeAction(c) })
}

func (h *Handlers) nodeAction(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	ctx := c.Request.Context()
	node, err := h.DB.GetNode(ctx, id)
	if err != nil {
		nodeNotFound(c, err)
		return
	}
	resp := gin.H{"ok": true}
	switch req.Action {
	case "enable", "disable", "maintenance", "unmaintenance":
		switch req.Action {
		case "enable":
			node.Enabled = true
			node.Maintenance = false
		case "disable":
			node.Enabled = false
		case "maintenance":
			node.Maintenance = !node.Maintenance
		case "unmaintenance":
			node.Maintenance = false
		}
		if err := h.DB.UpdateNode(ctx, node); err != nil {
			nodeNotFound(c, err)
			return
		}
		if node.IsLocal && (req.Action == "enable" || req.Action == "disable") {
			// Keep the master-as-proxy-node switch in sync with the local
			// node's enabled flag, whichever screen changed it.
			_ = h.DB.SetSetting(ctx, "master_as_proxy_node",
				map[bool]string{true: "true", false: "false"}[node.Enabled])
		}
	case "sync":
		apply := services.ReconcileNodes(ctx, h.DB, h.settings(ctx), []int64{id})
		resp["apply"] = apply
	case "restart":
		if _, err := h.DB.QueueNodeCommand(ctx, id, "restart_proxy"); err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		resp["message"] = "restart command queued for the node agent"
	case "stop":
		if _, err := h.DB.QueueNodeCommand(ctx, id, "stop_proxy"); err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		resp["message"] = "stop command queued for the node agent"
	case "revoke-credential":
		if err := h.DB.RevokeNodeCredential(ctx, id); err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		resp["message"] = "node credential revoked; the agent can no longer authenticate"
	case "rotate-token":
		if node.IsLocal {
			badRequest(c, "the local node's registration token comes from LOCAL_NODE_TOKEN in .env and cannot be rotated here")
			return
		}
		token, ok := h.newRegistrationToken(c, id)
		if !ok {
			return
		}
		resp["registration_token"] = token
		resp["install_command"] = installCommand(c, token)
		resp["token_expires_in_hours"] = 24
	default:
		badRequest(c, "unknown action")
		return
	}
	h.DB.NodeActivity(ctx, id, actorName(c), "node."+req.Action, node.Name)
	h.audit(c, "node."+req.Action, node.Name, "ok")
	fresh, _ := h.DB.GetNode(ctx, id)
	if fresh != nil {
		services.DecorateNodeStatus(fresh)
		resp["node"] = fresh
	}
	c.JSON(http.StatusOK, resp)
}

// MoveSubscription moves a whole proxy group to another node safely:
// destination validated (health/capacity/port secrets), assignment updated,
// destination deployment queued first, then the source node is reconciled
// (which removes the secrets there). If the destination deployment later
// fails, the deployment record shows it and the admin can move back; the
// source reconciliation is only queued after the destination deployment
// exists, so the proxy is never left undeployed by this call itself.
func (h *Handlers) MoveSubscription(c *gin.Context) {
	h.withMutationLock(c, func() { h.moveSubscription(c) })
}

func (h *Handlers) moveSubscription(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req struct {
		NodeID     *int64 `json:"node_id"`
		AutoSelect bool   `json:"auto_select"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	ctx := c.Request.Context()
	sub, err := h.DB.GetSubscription(ctx, id)
	if err != nil {
		if err == repositories.ErrNotFound {
			errJSON(c, http.StatusNotFound, "not_found", "subscription not found")
		} else {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		}
		return
	}
	members, err := h.DB.GroupMembers(ctx, sub)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	dest, msg := h.resolveNodeSelection(ctx, req.NodeID, req.AutoSelect, 1, sub.NodeID)
	if msg != "" {
		errJSON(c, http.StatusConflict, "node_unavailable", msg)
		return
	}
	if dest.ID == sub.NodeID {
		badRequest(c, "proxy is already assigned to this node")
		return
	}
	// Port secret limit on the destination.
	activeMembers := 0
	for _, m := range members {
		if m.Status == "active" {
			activeMembers++
		}
	}
	if activeMembers > 0 {
		count, err := h.DB.ActiveSecretCountOnNodePort(ctx, dest.ID, sub.Port, sub.GroupID, sub.ID)
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if count+activeMembers > maxSecretsPerPort {
			errJSON(c, http.StatusConflict, "secret_limit",
				fmt.Sprintf("port %d on node %q already has %d active secrets; official MTProxy allows max %d per instance",
					sub.Port, dest.Name, count, maxSecretsPerPort))
			return
		}
	}
	sourceNodeID := sub.NodeID
	if err := h.DB.MoveGroupToNode(ctx, sub.GroupID, sub.ID, dest.ID); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	settings := h.settings(ctx)
	apply := services.ReconcileNodes(ctx, h.DB, settings, []int64{dest.ID, sourceNodeID})
	h.DB.NodeActivity(ctx, dest.ID, actorName(c), "proxy.move_in", sub.Name)
	if sourceNodeID > 0 {
		h.DB.NodeActivity(ctx, sourceNodeID, actorName(c), "proxy.move_out", sub.Name)
	}
	h.audit(c, "subscription.move", fmt.Sprintf("%s -> %s", sub.Name, dest.Name), "ok")
	moved, _ := h.DB.GroupMembers(ctx, sub)
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "subscriptions": h.decorateAll(ctx, moved, settings),
		"node": dest, "apply": apply,
		"message": fmt.Sprintf("proxy moved to node %q; destination deployment queued before source cleanup", dest.Name),
	})
}

// resolveNodeSelection enforces explicit node choice: node_id must name a
// valid assignable node, or auto_select must be explicitly true. There is
// deliberately no silent default.
func (h *Handlers) resolveNodeSelection(ctx context.Context, nodeID *int64, autoSelect bool, addingGroups int, excludeNodeID int64) (*models.Node, string) {
	settings := h.settings(ctx)
	if autoSelect {
		nodes, err := h.DB.ListNodes(ctx)
		if err != nil {
			return nil, err.Error()
		}
		if excludeNodeID > 0 {
			filtered := nodes[:0]
			for _, n := range nodes {
				if n.ID != excludeNodeID {
					filtered = append(filtered, n)
				}
			}
			nodes = filtered
		}
		return services.AutoSelectNode(nodes, settings.MasterAsProxyNode)
	}
	if nodeID == nil || *nodeID <= 0 {
		return nil, "node_id is required: choose a proxy node explicitly (or auto_select=true)"
	}
	node, err := h.DB.GetNode(ctx, *nodeID)
	if err != nil {
		if err == repositories.ErrNotFound {
			return nil, "selected node does not exist"
		}
		return nil, err.Error()
	}
	services.DecorateNodeStatus(node)
	if reason := services.AssignableReason(node, settings.MasterAsProxyNode, addingGroups); reason != "" {
		return nil, reason
	}
	return node, ""
}

// NodeActionDispatch routes POST /nodes/:id/:action where the public URLs
// are /nodes/{id}/action, /nodes/ssh/test and /nodes/ssh/install.
func (h *Handlers) NodeActionDispatch(c *gin.Context) {
	if c.Param("id") == "ssh" {
		switch c.Param("action") {
		case "test":
			h.NodeSSHTest(c)
		case "install":
			h.NodeSSHInstall(c)
		default:
			errJSON(c, http.StatusNotFound, "not_found", "unknown ssh action")
		}
		return
	}
	if c.Param("action") != "action" {
		errJSON(c, http.StatusNotFound, "not_found", "unknown node action")
		return
	}
	h.NodeAction(c)
}

// NodeSubDispatch routes GET /nodes/install-jobs/:id.
func (h *Handlers) NodeSubDispatch(c *gin.Context) {
	if c.Param("id") == "install-jobs" {
		if !utils.HasPermission(middleware.CurrentUser(c).Permissions, "nodes.manage") {
			errJSON(c, http.StatusForbidden, "forbidden", "nodes.manage permission required")
			return
		}
		c.Params = append(c.Params, gin.Param{Key: "job", Value: c.Param("sub")})
		h.NodeInstallJob(c)
		return
	}
	errJSON(c, http.StatusNotFound, "not_found", "not found")
}
