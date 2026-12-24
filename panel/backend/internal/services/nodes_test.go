package services

import (
	"testing"
	"time"

	"mtproxy/internal/models"
)

func nodeWithHeartbeat(age time.Duration) *models.Node {
	now := time.Now()
	reg := now.Add(-time.Hour)
	hb := now.Add(-age)
	return &models.Node{
		Name: "n1", Enabled: true, RegisteredAt: &reg, LastHeartbeatAt: &hb,
		Capacity: models.NodeCapacity{MaxConfigs: 10, CPUPct: 90, RAMPct: 90, DiskPct: 90},
		Metrics:  &models.NodeMetrics{CPUPct: 10, RAMPct: 20, DiskPct: 30, DockerAvailable: true, ProxyRunning: true},
	}
}

func TestNodeStatusFromHeartbeat(t *testing.T) {
	now := time.Now()
	pending := &models.Node{Name: "new", Enabled: true}
	if got := NodeStatus(pending, now); got != "pending" {
		t.Errorf("registered without heartbeat must be pending, got %s", got)
	}
	if got := NodeStatus(nodeWithHeartbeat(5*time.Second), now); got != "online" {
		t.Errorf("fresh heartbeat must be online, got %s", got)
	}
	if got := NodeStatus(nodeWithHeartbeat(90*time.Second), now); got != "degraded" {
		t.Errorf("stale heartbeat must be degraded, got %s", got)
	}
	if got := NodeStatus(nodeWithHeartbeat(10*time.Minute), now); got != "offline" {
		t.Errorf("old heartbeat must be offline, got %s", got)
	}
	maint := nodeWithHeartbeat(5 * time.Second)
	maint.Maintenance = true
	if got := NodeStatus(maint, now); got != "maintenance" {
		t.Errorf("maintenance flag must win, got %s", got)
	}
	noDocker := nodeWithHeartbeat(5 * time.Second)
	noDocker.ActiveProxies = 2
	noDocker.Metrics.DockerAvailable = false
	if got := NodeStatus(noDocker, now); got != "unhealthy" {
		t.Errorf("docker down with active proxies must be unhealthy, got %s", got)
	}
}

func TestAssignableReason(t *testing.T) {
	n := nodeWithHeartbeat(5 * time.Second)
	n.Status = "online"
	if reason := AssignableReason(n, true, 1); reason != "" {
		t.Errorf("healthy node must be assignable: %s", reason)
	}
	n.AssignedProxies = 10
	if reason := AssignableReason(n, true, 1); reason == "" {
		t.Error("full node must reject new assignments")
	}
	local := nodeWithHeartbeat(5 * time.Second)
	local.IsLocal = true
	local.Status = "online"
	if reason := AssignableReason(local, false, 1); reason == "" {
		t.Error("local node must reject assignments when master switch is off")
	}
	if reason := AssignableReason(local, true, 1); reason != "" {
		t.Errorf("local node must accept when master switch is on: %s", reason)
	}
	offline := nodeWithHeartbeat(10 * time.Minute)
	offline.Status = "offline"
	if reason := AssignableReason(offline, true, 1); reason == "" {
		t.Error("offline node must reject new assignments")
	}
}

func TestAutoSelectNode(t *testing.T) {
	busy := *nodeWithHeartbeat(5 * time.Second)
	busy.ID = 1
	busy.AssignedProxies = 9
	free := *nodeWithHeartbeat(5 * time.Second)
	free.ID = 2
	free.AssignedProxies = 1
	picked, reason := AutoSelectNode([]models.Node{busy, free}, true)
	if reason != "" || picked == nil || picked.ID != 2 {
		t.Errorf("auto-select must pick the freer node, got %+v (%s)", picked, reason)
	}
	down := *nodeWithHeartbeat(10 * time.Minute)
	down.ID = 3
	if _, reason := AutoSelectNode([]models.Node{down}, true); reason == "" {
		t.Error("auto-select with no healthy node must fail with a reason")
	}
}

func TestNodeEndpoint(t *testing.T) {
	settings := models.Settings{ServerIP: "203.0.113.10", PublicDomain: "proxy.example.com"}
	remote := &models.Node{Host: "198.51.100.7", PublicDomain: "node1.example.com"}
	ip, domain := NodeEndpoint(remote, settings)
	if ip != "198.51.100.7" || domain != "node1.example.com" {
		t.Errorf("remote endpoint wrong: %s %s", ip, domain)
	}
	local := &models.Node{IsLocal: true}
	ip, domain = NodeEndpoint(local, settings)
	if ip != "203.0.113.10" || domain != "proxy.example.com" {
		t.Errorf("local endpoint must fall back to settings: %s %s", ip, domain)
	}
}
