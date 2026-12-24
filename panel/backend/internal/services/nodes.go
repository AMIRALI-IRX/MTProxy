package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"time"

	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
)

// ApplyResult is returned by subscription/settings mutations. In the
// multi-node architecture "applied" means the deployment was queued to the
// node's agent; the agent confirms asynchronously and the subscription's
// deployment_status tracks pending -> applied/failed. Success is never
// claimed before the agent reports it.
type ApplyResult struct {
	Applied     bool            `json:"applied"`
	FailedPorts []int           `json:"failed_ports"`
	Detail      string          `json:"detail"`
	Deployments []DeploymentRef `json:"deployments,omitempty"`
}

type DeploymentRef struct {
	NodeID        int64  `json:"node_id"`
	NodeName      string `json:"node_name"`
	DeploymentID  int64  `json:"deployment_id"`
	ConfigVersion int64  `json:"config_version"`
	Status        string `json:"status"`
}

const (
	HeartbeatOnlineWindow   = 45 * time.Second
	HeartbeatDegradedWindow = 3 * time.Minute
	MinAgentVersion         = "0.0.1"
)

// NodeStatus derives the live status from the real heartbeat. A registered
// node without a heartbeat is "pending", never online.
func NodeStatus(n *models.Node, now time.Time) string {
	if n.Maintenance {
		return "maintenance"
	}
	if n.RegisteredAt == nil || n.LastHeartbeatAt == nil {
		return "pending"
	}
	if !n.Enabled {
		return "offline"
	}
	age := now.Sub(*n.LastHeartbeatAt)
	if age < -HeartbeatOnlineWindow {
		// Heartbeat timestamped in the future (clock skew / restored DB):
		// do not report online forever on stale data.
		return "degraded"
	}
	if age > HeartbeatDegradedWindow {
		return "offline"
	}
	m := n.Metrics
	if m != nil {
		if !m.DockerAvailable && n.ActiveProxies > 0 {
			return "unhealthy"
		}
		if m.DiskPct >= 97 {
			return "unhealthy"
		}
		if age > HeartbeatOnlineWindow ||
			(n.Capacity.CPUPct > 0 && m.CPUPct > n.Capacity.CPUPct) ||
			(n.Capacity.RAMPct > 0 && m.RAMPct > n.Capacity.RAMPct) ||
			(n.Capacity.DiskPct > 0 && m.DiskPct > n.Capacity.DiskPct) {
			return "degraded"
		}
	} else if age > HeartbeatOnlineWindow {
		return "degraded"
	}
	return "online"
}

func DecorateNodeStatus(n *models.Node) {
	n.Status = NodeStatus(n, time.Now())
}

// NodeEndpoint returns the public IP/domain used for this node's links. The
// local node falls back to the panel settings (single-server installs).
func NodeEndpoint(n *models.Node, settings models.Settings) (ip, domain string) {
	ip, domain = n.PublicIP, n.PublicDomain
	if ip == "" && n.Host != "" && net.ParseIP(n.Host) != nil {
		ip = n.Host
	}
	if domain == "" && n.Host != "" && net.ParseIP(n.Host) == nil {
		domain = n.Host
	}
	if n.IsLocal {
		// Panel settings are the source of truth for the master server:
		// editing server_ip/public_domain must change local links at once,
		// not only after a restart re-syncs the local node row.
		if settings.ServerIP != "" {
			ip = settings.ServerIP
		}
		if settings.PublicDomain != "" {
			domain = settings.PublicDomain
		}
	}
	return ip, domain
}

// AssignableReason returns "" when the node may receive a new proxy group,
// otherwise a human-readable reason. masterOn is the master-as-proxy-node
// switch (only relevant for the local node).
func AssignableReason(n *models.Node, masterOn bool, addingGroups int) string {
	if n.IsLocal && !masterOn {
		return "سرور اصلی به‌عنوان نود پروکسی خاموش است (تنظیمات) / master server is not enabled as a proxy node"
	}
	if !n.Enabled {
		return fmt.Sprintf("node %q is disabled", n.Name)
	}
	if n.Maintenance {
		return fmt.Sprintf("node %q is in maintenance mode", n.Name)
	}
	switch n.Status {
	case "online", "degraded":
	default:
		return fmt.Sprintf("node %q is %s and cannot receive new proxies", n.Name, n.Status)
	}
	if n.Capacity.MaxConfigs > 0 && n.AssignedProxies+addingGroups > n.Capacity.MaxConfigs {
		return fmt.Sprintf("node %q is at capacity (%d/%d configurations)",
			n.Name, n.AssignedProxies, n.Capacity.MaxConfigs)
	}
	if m := n.Metrics; m != nil {
		if n.Capacity.CPUPct > 0 && m.CPUPct > n.Capacity.CPUPct {
			return fmt.Sprintf("node %q CPU %.0f%% exceeds its %.0f%% threshold", n.Name, m.CPUPct, n.Capacity.CPUPct)
		}
		if n.Capacity.RAMPct > 0 && m.RAMPct > n.Capacity.RAMPct {
			return fmt.Sprintf("node %q RAM %.0f%% exceeds its %.0f%% threshold", n.Name, m.RAMPct, n.Capacity.RAMPct)
		}
		if n.Capacity.DiskPct > 0 && m.DiskPct > n.Capacity.DiskPct {
			return fmt.Sprintf("node %q disk %.0f%% exceeds its %.0f%% threshold", n.Name, m.DiskPct, n.Capacity.DiskPct)
		}
	}
	return ""
}

// AutoSelectNode picks the healthiest assignable node (explicit admin choice
// only; never a silent default). Score: load ratio + resource pressure.
func AutoSelectNode(nodes []models.Node, masterOn bool) (*models.Node, string) {
	candidates := []models.Node{}
	for i := range nodes {
		DecorateNodeStatus(&nodes[i])
		if AssignableReason(&nodes[i], masterOn, 1) == "" {
			candidates = append(candidates, nodes[i])
		}
	}
	if len(candidates) == 0 {
		return nil, "no healthy node with free capacity is available for auto-selection"
	}
	score := func(n *models.Node) float64 {
		s := float64(n.AssignedProxies)
		if n.Capacity.MaxConfigs > 0 {
			s = float64(n.AssignedProxies) / float64(n.Capacity.MaxConfigs) * 100
		}
		if n.Metrics != nil {
			s += (n.Metrics.CPUPct + n.Metrics.RAMPct) / 4
		}
		if n.Status == "degraded" {
			s += 50
		}
		return s
	}
	sort.Slice(candidates, func(i, j int) bool { return score(&candidates[i]) < score(&candidates[j]) })
	return &candidates[0], ""
}

// ReconcileNode queues a versioned apply_config deployment with the node's
// exact desired secret set. The agent applies and reports the result.
func ReconcileNode(ctx context.Context, db *repositories.DB, settings models.Settings, nodeID int64) (*models.NodeDeployment, error) {
	desired, err := db.ActiveSecretsByNodePort(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	ports := map[string][]string{}
	for port, secrets := range desired {
		ports[strconv.Itoa(port)] = secrets
	}
	payload, err := json.Marshal(map[string]any{"ports": ports, "tag": settings.ProxyTag})
	if err != nil {
		return nil, err
	}
	return db.CreateDeployment(ctx, nodeID, payload)
}

// ReconcileNodes reconciles several nodes and aggregates an ApplyResult.
func ReconcileNodes(ctx context.Context, db *repositories.DB, settings models.Settings, nodeIDs []int64) ApplyResult {
	res := ApplyResult{Applied: true, FailedPorts: []int{}, Deployments: []DeploymentRef{}}
	seen := map[int64]bool{}
	details := []string{}
	for _, id := range nodeIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		node, err := db.GetNode(ctx, id)
		if err != nil {
			res.Applied = false
			details = append(details, fmt.Sprintf("node %d: %v", id, err))
			continue
		}
		DecorateNodeStatus(node)
		dep, err := ReconcileNode(ctx, db, settings, id)
		if err != nil {
			res.Applied = false
			details = append(details, fmt.Sprintf("node %q: %v", node.Name, err))
			continue
		}
		res.Deployments = append(res.Deployments, DeploymentRef{
			NodeID: id, NodeName: node.Name, DeploymentID: dep.ID,
			ConfigVersion: dep.ConfigVersion, Status: dep.Status,
		})
		if node.Status == "online" || node.Status == "degraded" {
			details = append(details, fmt.Sprintf("deployment v%d queued to node %q; agent applies within seconds", dep.ConfigVersion, node.Name))
		} else {
			details = append(details, fmt.Sprintf("deployment v%d queued to node %q (currently %s); it applies when the agent reconnects", dep.ConfigVersion, node.Name, node.Status))
		}
	}
	if len(details) == 0 {
		res.Detail = "no node deployment needed"
		res.Applied = true
		return res
	}
	res.Detail = details[0]
	for _, d := range details[1:] {
		res.Detail += "; " + d
	}
	return res
}
