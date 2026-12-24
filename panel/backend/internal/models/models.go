package models

import "time"

type Admin struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	PwHash      string     `json:"-"`
	Role        string     `json:"role"`
	Permissions []string   `json:"permissions"`
	QuotaGB     float64    `json:"quota_gb"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   *time.Time `json:"created_at"`
	LastLogin   *time.Time `json:"last_login"`
	EnvManaged  bool       `json:"env_managed"`
	QuotaUsedGB float64    `json:"quota_used_gb,omitempty"`
	ProxyCount  int        `json:"proxy_count,omitempty"`
}

type Subscription struct {
	ID           int64      `json:"id"`
	Name         string     `json:"name"`
	Secret       string     `json:"-"`
	SecretHint   string     `json:"secret_hint"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    *time.Time `json:"expires_at"`
	Status       string     `json:"status"` // active | suspended | expired
	Note         string     `json:"note"`
	PortName     string     `json:"port_name"`
	VolumeGB     float64    `json:"volume_gb"`
	UserCount    int        `json:"user_count"`
	IPLimit      int        `json:"ip_limit"`
	Coefficient  float64    `json:"coefficient"`
	GroupID      string     `json:"group_id"`
	Port         int        `json:"port"`
	CreatedBy    string     `json:"created_by"`
	LinkSecure   *string    `json:"link_secure"`
	LinkClassic  *string    `json:"link_classic"`
	LinkIP       *string    `json:"link_ip"`
	LinkDomain   *string    `json:"link_domain"`
	ServerIP     string     `json:"server_ip"`
	PublicDomain string     `json:"public_domain"`
	// Multi-node assignment (1.1.0): exactly one node owns each proxy and
	// links are built from that node's public endpoint.
	NodeID           int64      `json:"node_id"`
	NodeName         string     `json:"node_name"`
	DeploymentStatus string     `json:"deployment_status"`
	LastSyncedAt     *time.Time `json:"last_synced_at"`
}

// Node is a remote (or local) proxy node managed by the central panel.
type Node struct {
	ID              int64        `json:"id"`
	Name            string       `json:"name"`
	Host            string       `json:"host"`
	PublicIP        string       `json:"public_ip"`
	PublicDomain    string       `json:"public_domain"`
	ManagementPort  int          `json:"management_port"`
	Location        string       `json:"location"`
	OS              string       `json:"os"`
	IsLocal         bool         `json:"is_local"`
	Enabled         bool         `json:"enabled"`
	Maintenance     bool         `json:"maintenance"`
	Status          string       `json:"status"` // online|offline|degraded|unhealthy|maintenance|pending
	AgentVersion    string       `json:"agent_version"`
	Hostname        string       `json:"hostname,omitempty"`
	ConfigVersion   int64        `json:"config_version"`
	RegisteredAt    *time.Time   `json:"registered_at"`
	LastHeartbeatAt *time.Time   `json:"last_heartbeat_at"`
	Capacity        NodeCapacity `json:"capacity"`
	AssignedProxies int          `json:"assigned_proxies"`
	ActiveProxies   int          `json:"active_proxies"`
	Metrics         *NodeMetrics `json:"metrics"`
	CreatedAt       time.Time    `json:"created_at"`
	LogsTail        string       `json:"-"`
}

type NodeCapacity struct {
	MaxConfigs    int     `json:"max_configs"`
	CPUPct        float64 `json:"cpu_pct"`
	RAMPct        float64 `json:"ram_pct"`
	DiskPct       float64 `json:"disk_pct"`
	BandwidthMbps float64 `json:"bandwidth_mbps"`
}

type NodeMetrics struct {
	TS              time.Time `json:"ts"`
	CPUPct          float64   `json:"cpu_pct"`
	RAMPct          float64   `json:"ram_pct"`
	RAMUsed         int64     `json:"ram_used"`
	RAMTotal        int64     `json:"ram_total"`
	DiskPct         float64   `json:"disk_pct"`
	DiskUsed        int64     `json:"disk_used"`
	DiskTotal       int64     `json:"disk_total"`
	NetIn           int64     `json:"net_in"`
	NetOut          int64     `json:"net_out"`
	UptimeSeconds   int64     `json:"uptime_seconds"`
	Load1           float64   `json:"load1"`
	DockerAvailable bool      `json:"docker_available"`
	ProxyRunning    bool      `json:"proxy_running"`
	ActivePorts     int       `json:"active_ports"`
}

type NodeDeployment struct {
	ID             int64      `json:"id"`
	NodeID         int64      `json:"node_id"`
	ConfigVersion  int64      `json:"config_version"`
	Status         string     `json:"status"`
	Detail         string     `json:"detail"`
	RollbackStatus string     `json:"rollback_status"`
	CreatedAt      time.Time  `json:"created_at"`
	CompletedAt    *time.Time `json:"completed_at"`
}

type NodeActivity struct {
	ID     int64     `json:"id"`
	NodeID int64     `json:"node_id"`
	TS     time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

type NodeCommand struct {
	ID            int64     `json:"id"`
	NodeID        int64     `json:"-"`
	DeploymentID  *int64    `json:"deployment_id"`
	Type          string    `json:"type"`
	ConfigVersion int64     `json:"config_version"`
	Payload       []byte    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
}

type APIToken struct {
	ID         int64      `json:"id"`
	Username   string     `json:"-"`
	Name       string     `json:"name"`
	TokenHash  string     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	Revoked    bool       `json:"revoked"`
}

type AuditEntry struct {
	ID     int64     `json:"id"`
	TS     time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Result string    `json:"result"`
	IP     string    `json:"ip"`
}

type Sample struct {
	TS      time.Time `json:"ts"`
	Running bool      `json:"running"`
	CPU     float64   `json:"cpu"`
	Mem     float64   `json:"mem"`
	NetIn   int64     `json:"net_in"`
	NetOut  int64     `json:"net_out"`
	HostCPU float64   `json:"host_cpu"`
	HostMem float64   `json:"host_mem"`
}

type PortSample struct {
	TS     time.Time `json:"ts"`
	Port   int       `json:"port"`
	NetIn  int64     `json:"net_in"`
	NetOut int64     `json:"net_out"`
	CPU    float64   `json:"cpu"`
	Mem    float64   `json:"mem"`
}

type Settings struct {
	PublicDomain      string `json:"public_domain"`
	ServerIP          string `json:"server_ip"`
	ProxyTag          string `json:"-"`
	SampleInterval    int    `json:"sample_interval"`
	AutoBackupEnabled bool   `json:"auto_backup_enabled"`
	AutoBackupHours   int    `json:"auto_backup_hours"`
	AutoBackupKeep    int    `json:"auto_backup_keep"`
	BackupEncrypt     bool   `json:"backup_encrypt"`
	// MasterAsProxyNode: when true the central server also runs the local
	// agent and can host proxies; when false it is management-only.
	MasterAsProxyNode bool `json:"master_as_proxy_node"`
	// Owner brand links shown in the panel (sidebar footer, login, about).
	// Empty means hidden; set by the owner in Settings.
	GithubURL string `json:"github_url"`
}
