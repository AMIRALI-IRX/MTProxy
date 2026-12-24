package handlers

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

// Agent protocol: outbound-only. The agent registers once with a one-time
// token and its Ed25519 public key; every later request is signed with the
// private key that never leaves the node. Transport must be TLS in
// production (the local compose agent talks over the internal network).

const agentBodyLimit = 1 << 20

// truncateTail/Head cut on rune boundaries: slicing raw bytes can split a
// multi-byte rune and PostgreSQL then rejects the whole heartbeat/update.
func truncateTail(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[len(s)-max:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}

func truncateHead(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func clampNonNegative(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func (h *Handlers) AgentRegister(c *gin.Context) {
	var req struct {
		RegistrationToken string `json:"registration_token"`
		AgentVersion      string `json:"agent_version"`
		OS                string `json:"os"`
		Hostname          string `json:"hostname"`
		PublicKey         string `json:"public_key"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if req.RegistrationToken == "" || len(req.RegistrationToken) > 256 {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "registration token required")
		return
	}
	req.AgentVersion = truncateHead(strings.TrimSpace(req.AgentVersion), 64)
	req.Hostname = truncateHead(strings.TrimSpace(req.Hostname), 255)
	req.OS = truncateHead(strings.TrimSpace(req.OS), 128)
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		badRequest(c, "public_key must be a base64 Ed25519 public key")
		return
	}
	ctx := c.Request.Context()
	// Store the canonical encoding: the raw input may carry whitespace that
	// decoded fine here but would fail verification on every later request.
	canonicalKey := base64.StdEncoding.EncodeToString(pub)
	nodeID, err := h.DB.RegisterWithToken(ctx, req.RegistrationToken, canonicalKey, req.AgentVersion, req.Hostname, req.OS)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			errJSON(c, http.StatusUnauthorized, "unauthorized", "registration token is invalid, expired or already used")
		} else {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		}
		return
	}
	node, _ := h.DB.GetNode(ctx, nodeID)
	name := ""
	if node != nil {
		name = node.Name
	}
	h.DB.NodeActivity(ctx, nodeID, "agent", "node.register", "agent "+req.AgentVersion)
	h.DB.Audit(ctx, "agent", "node.register", name, "ok", c.ClientIP())
	// Queue the current desired state so a fresh agent converges at once,
	// serialized with panel mutations so it cannot supersede a newer edit.
	h.withMutationLockQuiet(c, func() {
		_ = services.ReconcileNodes(ctx, h.DB, h.settings(ctx), []int64{nodeID})
	})
	c.JSON(http.StatusOK, gin.H{
		"node_id": nodeID, "node_name": name,
		"heartbeat_interval_seconds": 15,
		"server_time":                time.Now().UTC().Format(time.RFC3339),
		"min_agent_version":          services.MinAgentVersion,
	})
}

// verifyAgent authenticates a signed agent request and returns the node id
// and raw body. Signature covers METHOD\nPATH\nTIMESTAMP\nNONCE\nsha256hex(body).
func (h *Handlers) verifyAgent(c *gin.Context) (int64, []byte, bool) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, agentBodyLimit))
	if err != nil {
		badRequest(c, "cannot read body")
		return 0, nil, false
	}
	nodeID, err := strconv.ParseInt(c.GetHeader("X-Node-ID"), 10, 64)
	tsHeader := c.GetHeader("X-Node-Timestamp")
	nonce := c.GetHeader("X-Node-Nonce")
	sigB64 := c.GetHeader("X-Node-Signature")
	if err != nil || nodeID <= 0 || tsHeader == "" || nonce == "" || sigB64 == "" {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "signed agent headers required")
		return 0, nil, false
	}
	ts, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)) > 5*time.Minute || time.Until(time.Unix(ts, 0)) > 5*time.Minute {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "agent timestamp outside allowed window")
		return 0, nil, false
	}
	if len(nonce) < 16 || len(nonce) > 128 {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "invalid nonce")
		return 0, nil, false
	}
	ctx := c.Request.Context()
	pubB64, err := h.DB.NodePublicKey(ctx, nodeID)
	if err != nil {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "node credential unknown or revoked")
		return 0, nil, false
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "node credential invalid")
		return 0, nil, false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "invalid signature encoding")
		return 0, nil, false
	}
	sum := sha256.Sum256(body)
	msg := strings.Join([]string{
		c.Request.Method, c.Request.URL.Path, tsHeader, nonce, hex.EncodeToString(sum[:]),
	}, "\n")
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(msg), sig) {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "agent signature verification failed")
		return 0, nil, false
	}
	claimed, err := h.DB.ClaimNonce(ctx, nodeID, nonce)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return 0, nil, false
	}
	if !claimed {
		errJSON(c, http.StatusUnauthorized, "unauthorized", "agent nonce replay detected")
		return 0, nil, false
	}
	return nodeID, body, true
}

type heartbeatRequest struct {
	AgentVersion string `json:"agent_version"`
	Metrics      struct {
		CPUPct        float64 `json:"cpu_pct"`
		RAMPct        float64 `json:"ram_pct"`
		RAMUsed       int64   `json:"ram_used"`
		RAMTotal      int64   `json:"ram_total"`
		DiskPct       float64 `json:"disk_pct"`
		DiskUsed      int64   `json:"disk_used"`
		DiskTotal     int64   `json:"disk_total"`
		NetIn         int64   `json:"net_in"`
		NetOut        int64   `json:"net_out"`
		UptimeSeconds int64   `json:"uptime_seconds"`
		Load1         float64 `json:"load1"`
	} `json:"metrics"`
	Proxy struct {
		DockerAvailable bool `json:"docker_available"`
		Running         bool `json:"running"`
		Containers      []struct {
			Name    string `json:"name"`
			Port    int    `json:"port"`
			Running bool   `json:"running"`
		} `json:"containers"`
		PortTraffic []struct {
			Port   int     `json:"port"`
			NetIn  int64   `json:"net_in"`
			NetOut int64   `json:"net_out"`
			CPU    float64 `json:"cpu"`
			Mem    float64 `json:"mem"`
		} `json:"port_traffic"`
		LogsTail string `json:"logs_tail"`
	} `json:"proxy"`
}

func (h *Handlers) AgentHeartbeat(c *gin.Context) {
	nodeID, body, ok := h.verifyAgent(c)
	if !ok {
		return
	}
	var req heartbeatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	ctx := c.Request.Context()
	req.AgentVersion = truncateHead(strings.TrimSpace(req.AgentVersion), 64)
	activePorts := 0
	for _, cont := range req.Proxy.Containers {
		if cont.Running {
			activePorts++
		}
	}
	if activePorts > 1024 {
		activePorts = 1024
	}
	m := models.NodeMetrics{
		CPUPct: clampPct(req.Metrics.CPUPct), RAMPct: clampPct(req.Metrics.RAMPct),
		RAMUsed: clampNonNegative(req.Metrics.RAMUsed), RAMTotal: clampNonNegative(req.Metrics.RAMTotal),
		DiskPct: clampPct(req.Metrics.DiskPct), DiskUsed: clampNonNegative(req.Metrics.DiskUsed),
		DiskTotal: clampNonNegative(req.Metrics.DiskTotal), NetIn: clampNonNegative(req.Metrics.NetIn),
		NetOut: clampNonNegative(req.Metrics.NetOut), UptimeSeconds: clampNonNegative(req.Metrics.UptimeSeconds),
		Load1:           clampLoad(req.Metrics.Load1),
		DockerAvailable: req.Proxy.DockerAvailable, ProxyRunning: req.Proxy.Running,
		ActivePorts: activePorts,
	}
	logs := truncateTail(utils.Redact(req.Proxy.LogsTail), 65536)
	if err := h.DB.RecordHeartbeat(ctx, nodeID, req.AgentVersion, m, logs); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Per-port traffic samples feed the existing traffic pages. Only the
	// local node's ports map onto the legacy samples table without
	// collision; remote port traffic is visible per node.
	if node, err := h.DB.GetNode(ctx, nodeID); err == nil && node.IsLocal {
		for i, pt := range req.Proxy.PortTraffic {
			if i >= 64 {
				break // one heartbeat must not fan out into unbounded writes
			}
			if !utils.ValidProxyPort(pt.Port) {
				continue
			}
			_ = h.DB.InsertPortSample(ctx, models.PortSample{
				Port: pt.Port, NetIn: clampNonNegative(pt.NetIn), NetOut: clampNonNegative(pt.NetOut),
				CPU: clampPct(pt.CPU), Mem: clampPct(pt.Mem),
			})
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "server_time": time.Now().UTC().Format(time.RFC3339),
		"commands_pending": h.DB.PendingCommandCount(ctx, nodeID),
	})
}

func clampLoad(v float64) float64 {
	if v < 0 || v != v { // negative or NaN
		return 0
	}
	if v > 10000 {
		return 10000
	}
	return v
}

func clampPct(v float64) float64 {
	if v != v { // NaN would poison aggregates and JSON encoding
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func (h *Handlers) AgentCommands(c *gin.Context) {
	nodeID, _, ok := h.verifyAgent(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	commands, err := h.DB.PendingCommands(ctx, nodeID)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	out := []gin.H{}
	for _, cmd := range commands {
		var payload any
		if len(cmd.Payload) > 0 {
			_ = json.Unmarshal(cmd.Payload, &payload)
		}
		out = append(out, gin.H{
			"id": cmd.ID, "type": cmd.Type, "deployment_id": cmd.DeploymentID,
			"config_version": cmd.ConfigVersion, "payload": payload,
			"created_at": cmd.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"commands": out})
}

func (h *Handlers) AgentCommandResult(c *gin.Context) {
	nodeID, body, ok := h.verifyAgent(c)
	if !ok {
		return
	}
	commandID, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req struct {
		Status               string `json:"status"`
		Detail               string `json:"detail"`
		AppliedConfigVersion int64  `json:"applied_config_version"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if req.Status != "applied" && req.Status != "failed" {
		badRequest(c, "status must be applied|failed")
		return
	}
	detail := truncateHead(utils.Redact(strings.TrimSpace(req.Detail)), 2000)
	ctx := c.Request.Context()
	deploymentID, err := h.DB.CompleteCommand(ctx, nodeID, commandID, req.Status, detail, req.AppliedConfigVersion)
	if err != nil {
		if errors.Is(err, repositories.ErrVersionMismatch) {
			errJSON(c, http.StatusConflict, "version_mismatch",
				"applied_config_version does not match this command; fetch pending commands again")
		} else if err == repositories.ErrNotFound {
			errJSON(c, http.StatusNotFound, "not_found", "command not found or already completed")
		} else {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		}
		return
	}
	h.DB.NodeActivity(ctx, nodeID, "agent", "deployment."+req.Status,
		fmt.Sprintf("command %d deployment %d: %s", commandID, deploymentID, detail))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) AgentRotateCredential(c *gin.Context) {
	nodeID, body, ok := h.verifyAgent(c)
	if !ok {
		return
	}
	var req struct {
		PublicKey string `json:"public_key"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.PublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		badRequest(c, "public_key must be a base64 Ed25519 public key")
		return
	}
	ctx := c.Request.Context()
	if err := h.DB.RotateNodeCredential(ctx, nodeID, base64.StdEncoding.EncodeToString(pub)); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	h.DB.NodeActivity(ctx, nodeID, "agent", "node.credential_rotate", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// AgentInstallScript serves the agent installer so the wizard's one-liner
// works against the panel itself. The script contains no secrets.
func (h *Handlers) AgentInstallScript(c *gin.Context) {
	if h.AgentInstallScriptPath == "" {
		errJSON(c, http.StatusNotFound, "not_found", "agent installer is not bundled with this deployment; use scripts/install-agent.sh from the package")
		return
	}
	c.File(h.AgentInstallScriptPath)
}
