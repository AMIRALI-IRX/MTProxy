export type Role = 'super_admin' | 'admin' | 'operator' | 'read_only';

export interface User {
  id: number | string;
  username: string;
  role: Role | string;
  permissions: string[];
  quota_gb: number;
  disabled: boolean;
  created_at?: string | null;
  last_login?: string | null;
  env_managed?: boolean;
  quota_used_gb?: number;
  proxy_count?: number;
}

export interface Subscription {
  id: number;
  name: string;
  secret_hint?: string;
  created_at?: string | null;
  expires_at?: string | null;
  status: string; // active | suspended | expired | inactive ...
  note?: string;
  port_name?: string;
  volume_gb: number;
  user_count: number;
  ip_limit: number;
  coefficient: number;
  group_id?: string | number | null;
  port: number;
  created_by?: string;
  link_secure?: string | null;
  link_classic?: string | null;
  link_ip?: string | null;
  link_domain?: string | null;
  server_ip?: string | null;
  public_domain?: string | null;
  node_id?: number | null;
  node_name?: string | null;
  deployment_status?: DeploymentStatus | string | null;
  last_synced_at?: string | null;
}

/* ---------------- Multi-node (1.1.0) ---------------- */
export type NodeStatus = 'online' | 'offline' | 'degraded' | 'unhealthy' | 'maintenance' | 'pending';
export type DeploymentStatus = 'pending' | 'applied' | 'failed' | 'superseded' | 'unknown';

export interface NodeCapacity {
  max_configs: number;
  cpu_pct: number;
  ram_pct: number;
  disk_pct: number;
  bandwidth_mbps: number;
}

export interface NodeMetrics {
  cpu_pct: number; ram_pct: number; ram_used: number; ram_total: number;
  disk_pct: number; disk_used: number; disk_total: number;
  net_in: number; net_out: number; uptime_seconds: number; load1: number;
  docker_available: boolean; proxy_running: boolean;
}

export interface ProxyNode {
  id: number;
  name: string;
  host: string;
  public_ip?: string | null;
  public_domain?: string | null;
  management_port: number;
  location?: string | null;
  os?: string | null;
  is_local: boolean;
  enabled: boolean;
  maintenance: boolean;
  status: NodeStatus | string;
  agent_version?: string | null;
  registered_at?: string | null;
  last_heartbeat_at?: string | null;
  config_version?: number | null;
  capacity: NodeCapacity;
  assigned_proxies: number;
  active_proxies: number;
  metrics: NodeMetrics | null;
  created_at?: string | null;
}

export interface NodesSummary {
  total: number; online: number; offline: number; degraded: number;
  unhealthy: number; maintenance: number; pending: number;
  assigned_proxies: number; active_services: number;
  avg_cpu: number; avg_ram: number; avg_disk: number;
  total_net_in: number; total_net_out: number;
  deployment_success_rate: number; deployments_total: number; deployments_applied: number;
}

export interface NodesResponse { nodes: ProxyNode[]; summary: NodesSummary }

export interface NodeDeployment {
  id: number; node_id: number; config_version: number;
  status: 'pending' | 'applied' | 'failed' | 'rolled_back' | 'superseded' | string;
  detail?: string | null; created_at?: string | null; completed_at?: string | null;
  rollback_status?: string | null;
}

export interface NodeActivity { id: number; ts: string; actor: string; action: string; detail?: string | null }
export interface NodeMetricPoint { ts: string; cpu_pct: number; ram_pct: number; disk_pct: number; net_in: number; net_out: number }

export interface NodeDetail {
  node: ProxyNode;
  proxies: Subscription[];
  deployments: NodeDeployment[];
  activity: NodeActivity[];
  metrics_history: NodeMetricPoint[];
}

export interface NodeWriteBody {
  name: string; host: string; public_ip: string; public_domain: string;
  management_port: number; location: string; os: string; capacity: NodeCapacity;
}

export interface NodeCreateResponse { node: ProxyNode; registration_token: string; install_command: string }

/* Automatic node install over SSH (credentials are sent once, never stored client-side) */
export interface SshTestRequest {
  host: string; ssh_port: number; username: string;
  password?: string; private_key?: string;
}
export interface SshTestResponse {
  ok: boolean; fingerprint: string; os: string; arch: string;
  docker_available: boolean; is_root: boolean; has_sudo?: boolean; systemd?: boolean; message?: string;
}
export interface SshInstallRequest extends NodeWriteBody {
  ssh_port: number; username: string;
  password?: string; private_key?: string;
  host_key_fingerprint: string; central_url?: string;
}
export interface SshInstallResponse { node: ProxyNode; job_id: number | string }
export type InstallJobStatus = 'running' | 'done' | 'failed';
export type InstallStage =
  | 'connecting' | 'checking' | 'prerequisites' | 'installing_agent'
  | 'registering' | 'health_check' | 'done';
export interface InstallJob {
  id: number | string; node_id: number; status: InstallJobStatus | string;
  stage: InstallStage | string; log?: string | null; error?: string | null;
  created_at?: string | null;
}
export interface InstallJobResponse { job: InstallJob }
export type NodeAction = 'enable' | 'disable' | 'maintenance' | 'unmaintenance' | 'sync' | 'restart' | 'revoke-credential' | 'rotate-token';
export interface NodeActionResponse {
  ok: boolean; node?: ProxyNode;
  registration_token?: string; install_command?: string; message?: string;
}

export interface ApplyResult { applied: boolean; failed_ports?: number[]; detail?: string }

export interface HostInfo {
  cpu_percent: number; mem_percent: number; mem_used: number; mem_total: number;
  disk_percent: number; disk_used: number; disk_total: number;
  uptime_seconds: number; cpu_model?: string; kernel?: string; cores?: number;
}

export interface ProxyStatus {
  running: boolean; container?: string;
  /** Summed agent CPU/RAM percentages (not bytes). */
  cpu: number; mem: number;
  /** Cumulative counters summed over nodes (not rates). */
  nodes_total?: number; nodes_online?: number;
  net_in: number; net_out: number; host: HostInfo;
  active_proxies: number; total_proxies: number;
  attention: { id: number; name: string; status: string; expires_at?: string | null }[];
  version?: string; timestamp?: string;
}

export interface ProxyLink { index: number; secure?: string | null; classic?: string | null; secure_ip?: string | null; secure_domain?: string | null; node_id?: number; node_name?: string; port?: number }
export interface LinksResponse { ok: boolean; host?: string; server_ip?: string | null; public_domain?: string | null; port?: number; secret_count?: number; links: ProxyLink[] }

export interface Settings {
  public_host?: string; public_domain?: string; server_ip?: string;
  server_ip_detected?: string; proxy_tag_configured: boolean;
  sample_interval: number; auto_backup_enabled: boolean; auto_backup_hours: number;
  auto_backup_keep: number; backup_encrypt: boolean;
  master_as_proxy_node?: boolean;
  master_node_active_proxies?: number;
  github_url?: string;
}

export interface Branding {
  github_url?: string;
  version?: string;
}

export interface SettingsUpdateResponse {
  ok?: boolean; changed?: string[]; apply?: ApplyResult; warning?: string;
}

export interface Backup { name: string; size: number; encrypted: boolean; sha256?: string; created_at?: string }
export interface AuditEntry { id: number; ts: string; actor: string; action: string; target: string; result: string; ip: string }
export interface ApiToken { id: number | string; name: string; created_at?: string; last_used_at?: string | null; revoked: boolean }
export interface HealthCheck { key: string; status: 'ok' | 'warn' | 'fail' | string; detail: string }
export interface SponsoredInfo {
  tag_configured: boolean; server?: string; port?: number; steps: string[];
  registration_server?: string; registration_port?: number; first_secret_hint?: string;
}
export interface TrafficPoint { ts: string; in: number; out: number }
export interface HistorySample { ts: string; running?: boolean; cpu?: number; mem?: number; net_in?: number; net_out?: number; host_cpu?: number; host_mem?: number }

export const ALL_PERMISSIONS = [
  'proxies.view', 'proxies.manage', 'nodes.view', 'nodes.manage', 'traffic.view', 'monitoring.view',
  'sponsored.manage', 'settings.manage', 'backups.manage', 'audit.view', 'admins.manage',
] as const;

export const ROLE_PRESETS: Record<string, string[]> = {
  super_admin: [...ALL_PERMISSIONS],
  admin: ALL_PERMISSIONS.filter((p) => p !== 'admins.manage'),
  operator: ['proxies.view', 'proxies.manage', 'nodes.view', 'traffic.view', 'monitoring.view'],
  read_only: ['proxies.view', 'nodes.view', 'traffic.view', 'monitoring.view'],
};
