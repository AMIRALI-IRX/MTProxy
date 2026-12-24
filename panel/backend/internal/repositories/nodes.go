package repositories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"mtproxy/internal/models"
)

// ---------- Nodes ----------

const nodeCols = `n.id, n.name, n.host, n.public_ip, n.public_domain, n.management_port,
	n.location, n.os, n.is_local, n.enabled, n.maintenance, n.agent_version, n.hostname,
	n.config_version, n.registered_at, n.last_heartbeat_at, n.created_at, n.logs_tail,
	COALESCE(c.max_configs,0), COALESCE(c.cpu_pct,90), COALESCE(c.ram_pct,90),
	COALESCE(c.disk_pct,90), COALESCE(c.bandwidth_mbps,0),
	(SELECT count(DISTINCT CASE WHEN s.group_id<>'' THEN s.group_id ELSE 'id:'||s.id END)
	   FROM subscriptions s WHERE s.node_id=n.id),
	(SELECT count(*) FROM subscriptions s WHERE s.node_id=n.id AND s.status='active'
	   AND (s.expires_at IS NULL OR s.expires_at>now()))`

func scanNode(row pgx.Row) (*models.Node, error) {
	var n models.Node
	err := row.Scan(&n.ID, &n.Name, &n.Host, &n.PublicIP, &n.PublicDomain, &n.ManagementPort,
		&n.Location, &n.OS, &n.IsLocal, &n.Enabled, &n.Maintenance, &n.AgentVersion, &n.Hostname,
		&n.ConfigVersion, &n.RegisteredAt, &n.LastHeartbeatAt, &n.CreatedAt, &n.LogsTail,
		&n.Capacity.MaxConfigs, &n.Capacity.CPUPct, &n.Capacity.RAMPct,
		&n.Capacity.DiskPct, &n.Capacity.BandwidthMbps,
		&n.AssignedProxies, &n.ActiveProxies)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

const nodeFrom = ` FROM nodes n LEFT JOIN node_capacity c ON c.node_id=n.id`

func (d *DB) ListNodes(ctx context.Context) ([]models.Node, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+nodeCols+nodeFrom+` ORDER BY n.is_local DESC, n.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		m, err := d.LatestNodeMetrics(ctx, out[i].ID)
		if err == nil {
			out[i].Metrics = m
		}
	}
	return out, nil
}

func (d *DB) GetNode(ctx context.Context, id int64) (*models.Node, error) {
	n, err := scanNode(d.Pool.QueryRow(ctx, `SELECT `+nodeCols+nodeFrom+` WHERE n.id=$1`, id))
	if err != nil {
		return nil, err
	}
	if m, err := d.LatestNodeMetrics(ctx, n.ID); err == nil {
		n.Metrics = m
	}
	return n, nil
}

func (d *DB) LocalNode(ctx context.Context) (*models.Node, error) {
	n, err := scanNode(d.Pool.QueryRow(ctx, `SELECT `+nodeCols+nodeFrom+` WHERE n.is_local`))
	if err != nil {
		return nil, err
	}
	if m, err := d.LatestNodeMetrics(ctx, n.ID); err == nil {
		n.Metrics = m
	}
	return n, nil
}

func (d *DB) CreateNode(ctx context.Context, n *models.Node) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO nodes(name,host,public_ip,public_domain,management_port,location,os)
		VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
		n.Name, n.Host, n.PublicIP, n.PublicDomain, n.ManagementPort, n.Location, n.OS).
		Scan(&n.ID, &n.CreatedAt)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_capacity(node_id,max_configs,cpu_pct,ram_pct,disk_pct,bandwidth_mbps)
		VALUES($1,$2,$3,$4,$5,$6)`, n.ID, n.Capacity.MaxConfigs, n.Capacity.CPUPct,
		n.Capacity.RAMPct, n.Capacity.DiskPct, n.Capacity.BandwidthMbps); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_credentials(node_id) VALUES($1)`, n.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) UpdateNode(ctx context.Context, n *models.Node) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	ct, err := tx.Exec(ctx, `UPDATE nodes SET name=$2,host=$3,public_ip=$4,public_domain=$5,
		management_port=$6,location=$7,os=$8,enabled=$9,maintenance=$10,updated_at=now() WHERE id=$1`,
		n.ID, n.Name, n.Host, n.PublicIP, n.PublicDomain, n.ManagementPort, n.Location, n.OS,
		n.Enabled, n.Maintenance)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_capacity(node_id,max_configs,cpu_pct,ram_pct,disk_pct,bandwidth_mbps)
		VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(node_id) DO UPDATE SET max_configs=EXCLUDED.max_configs,
		cpu_pct=EXCLUDED.cpu_pct,ram_pct=EXCLUDED.ram_pct,disk_pct=EXCLUDED.disk_pct,
		bandwidth_mbps=EXCLUDED.bandwidth_mbps`, n.ID, n.Capacity.MaxConfigs, n.Capacity.CPUPct,
		n.Capacity.RAMPct, n.Capacity.DiskPct, n.Capacity.BandwidthMbps); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) DeleteNode(ctx context.Context, id int64) error {
	ct, err := d.Pool.Exec(ctx, `DELETE FROM nodes WHERE id=$1 AND NOT is_local`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) NodeProxyCount(ctx context.Context, nodeID int64) (groups int, active int, err error) {
	err = d.Pool.QueryRow(ctx, `SELECT
		count(DISTINCT CASE WHEN group_id<>'' THEN group_id ELSE 'id:'||id END),
		count(*) FILTER (WHERE status='active' AND (expires_at IS NULL OR expires_at>now()))
		FROM subscriptions WHERE node_id=$1`, nodeID).Scan(&groups, &active)
	return
}

func (d *DB) NodeActivity(ctx context.Context, nodeID int64, actor, action, detail string) {
	_, _ = d.Pool.Exec(ctx, `INSERT INTO node_activity_logs(node_id,actor,action,detail) VALUES($1,$2,$3,$4)`,
		nodeID, actor, action, detail)
}

func (d *DB) ListNodeActivity(ctx context.Context, nodeID int64, limit int) ([]models.NodeActivity, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.Pool.Query(ctx, `SELECT id,node_id,ts,actor,action,detail FROM node_activity_logs
		WHERE node_id=$1 ORDER BY id DESC LIMIT $2`, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NodeActivity{}
	for rows.Next() {
		var a models.NodeActivity
		if err := rows.Scan(&a.ID, &a.NodeID, &a.TS, &a.Actor, &a.Action, &a.Detail); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- Credentials / registration ----------

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (d *DB) SetRegistrationToken(ctx context.Context, nodeID int64, token string, ttl time.Duration) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO node_credentials(node_id,registration_token_hash,registration_expires_at)
		VALUES($1,$2,now()+$3::interval) ON CONFLICT(node_id) DO UPDATE
		SET registration_token_hash=EXCLUDED.registration_token_hash,
		    registration_expires_at=EXCLUDED.registration_expires_at`,
		nodeID, HashToken(token), ttl.String())
	return err
}

// RegisterWithToken consumes the registration token and stores the agent
// public key in one transaction: a failure after burning a one-time token
// must not strand the node unable to register. Returns the node id.
func (d *DB) RegisterWithToken(ctx context.Context, token, publicKey, agentVersion, hostname, osName string) (int64, error) {
	hash := HashToken(token)
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var nodeID int64
	err = tx.QueryRow(ctx, `UPDATE node_credentials c
		SET registration_token_hash='', registration_expires_at=NULL
		FROM nodes n
		WHERE c.node_id=n.id AND NOT n.is_local
		  AND c.registration_token_hash=$1 AND c.registration_token_hash<>''
		  AND (c.registration_expires_at IS NULL OR c.registration_expires_at>now())
		RETURNING c.node_id`, hash).Scan(&nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Local node token stays reusable (it lives only in the server .env).
		err = tx.QueryRow(ctx, `SELECT c.node_id FROM node_credentials c
			JOIN nodes n ON n.id=c.node_id
			WHERE n.is_local AND c.registration_token_hash=$1 AND c.registration_token_hash<>''
			  AND (c.registration_expires_at IS NULL OR c.registration_expires_at>now())`,
			hash).Scan(&nodeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_credentials(node_id,public_key,credential_created_at,revoked_at)
		VALUES($1,$2,now(),NULL) ON CONFLICT(node_id) DO UPDATE SET public_key=EXCLUDED.public_key,
		credential_created_at=now(), revoked_at=NULL`, nodeID, publicKey); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE nodes SET agent_version=$2, hostname=$3,
		os=CASE WHEN $4<>'' THEN $4 ELSE os END, registered_at=now(), updated_at=now() WHERE id=$1`,
		nodeID, agentVersion, hostname, osName); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return nodeID, nil
}

// NodePublicKey returns the active (non-revoked) Ed25519 public key, base64.
func (d *DB) NodePublicKey(ctx context.Context, nodeID int64) (string, error) {
	var key string
	err := d.Pool.QueryRow(ctx, `SELECT public_key FROM node_credentials
		WHERE node_id=$1 AND public_key<>'' AND revoked_at IS NULL`, nodeID).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return key, err
}

func (d *DB) RotateNodeCredential(ctx context.Context, nodeID int64, publicKey string) error {
	ct, err := d.Pool.Exec(ctx, `UPDATE node_credentials SET public_key=$2, credential_rotated_at=now()
		WHERE node_id=$1 AND revoked_at IS NULL`, nodeID, publicKey)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) RevokeNodeCredential(ctx context.Context, nodeID int64) error {
	_, err := d.Pool.Exec(ctx, `UPDATE node_credentials SET revoked_at=now(), public_key='',
		registration_token_hash='', registration_expires_at=NULL WHERE node_id=$1`, nodeID)
	return err
}

// ClaimNonce records a nonce; false means replay.
func (d *DB) ClaimNonce(ctx context.Context, nodeID int64, nonce string) (bool, error) {
	ct, err := d.Pool.Exec(ctx, `INSERT INTO node_nonces(node_id,nonce) VALUES($1,$2)
		ON CONFLICT DO NOTHING`, nodeID, nonce)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

// ---------- Heartbeat / metrics ----------

func (d *DB) RecordHeartbeat(ctx context.Context, nodeID int64, agentVersion string, m models.NodeMetrics, logsTail string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO node_heartbeats(node_id,agent_version) VALUES($1,$2)`,
		nodeID, agentVersion); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_metrics(node_id,cpu_pct,ram_pct,ram_used,ram_total,
		disk_pct,disk_used,disk_total,net_in,net_out,uptime_seconds,load1,docker_available,proxy_running,active_ports)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		nodeID, m.CPUPct, m.RAMPct, m.RAMUsed, m.RAMTotal, m.DiskPct, m.DiskUsed, m.DiskTotal,
		m.NetIn, m.NetOut, m.UptimeSeconds, m.Load1, m.DockerAvailable, m.ProxyRunning, m.ActivePorts); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE nodes SET last_heartbeat_at=now(), agent_version=$2,
		logs_tail=CASE WHEN $3<>'' THEN $3 ELSE logs_tail END, updated_at=now() WHERE id=$1`,
		nodeID, agentVersion, logsTail); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func scanMetrics(row pgx.Row) (*models.NodeMetrics, error) {
	var m models.NodeMetrics
	err := row.Scan(&m.TS, &m.CPUPct, &m.RAMPct, &m.RAMUsed, &m.RAMTotal, &m.DiskPct,
		&m.DiskUsed, &m.DiskTotal, &m.NetIn, &m.NetOut, &m.UptimeSeconds, &m.Load1,
		&m.DockerAvailable, &m.ProxyRunning, &m.ActivePorts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

const metricsCols = `ts,cpu_pct,ram_pct,ram_used,ram_total,disk_pct,disk_used,disk_total,
	net_in,net_out,uptime_seconds,load1,docker_available,proxy_running,active_ports`

func (d *DB) LatestNodeMetrics(ctx context.Context, nodeID int64) (*models.NodeMetrics, error) {
	return scanMetrics(d.Pool.QueryRow(ctx, `SELECT `+metricsCols+` FROM node_metrics
		WHERE node_id=$1 ORDER BY id DESC LIMIT 1`, nodeID))
}

func (d *DB) NodeMetricsHistory(ctx context.Context, nodeID int64, limit int) ([]models.NodeMetrics, error) {
	if limit <= 0 || limit > 1000 {
		limit = 120
	}
	rows, err := d.Pool.Query(ctx, `SELECT `+metricsCols+` FROM node_metrics
		WHERE node_id=$1 ORDER BY id DESC LIMIT $2`, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NodeMetrics{}
	for rows.Next() {
		m, err := scanMetrics(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// ---------- Deployments & commands ----------

// CreateDeployment bumps the node config version, supersedes still-pending
// deployments/commands, and queues an apply_config command with the desired
// state payload. Returns the deployment.
func (d *DB) CreateDeployment(ctx context.Context, nodeID int64, payload []byte) (*models.NodeDeployment, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var version int64
	if err := tx.QueryRow(ctx, `UPDATE nodes SET config_version=config_version+1, updated_at=now()
		WHERE id=$1 RETURNING config_version`, nodeID).Scan(&version); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE node_deployments SET status='superseded', completed_at=now()
		WHERE node_id=$1 AND status='pending'`, nodeID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE node_commands SET status='superseded', completed_at=now()
		WHERE node_id=$1 AND type='apply_config' AND status IN ('pending','delivered')`, nodeID); err != nil {
		return nil, err
	}
	dep := &models.NodeDeployment{NodeID: nodeID, ConfigVersion: version, Status: "pending"}
	if err := tx.QueryRow(ctx, `INSERT INTO node_deployments(node_id,config_version)
		VALUES($1,$2) RETURNING id, created_at`, nodeID, version).Scan(&dep.ID, &dep.CreatedAt); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_commands(node_id,deployment_id,type,config_version,payload)
		VALUES($1,$2,'apply_config',$3,$4)`, nodeID, dep.ID, version, payload); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE subscriptions SET deployment_status='pending'
		WHERE node_id=$1 AND status='active'`, nodeID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return dep, nil
}

func (d *DB) QueueNodeCommand(ctx context.Context, nodeID int64, cmdType string) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, `INSERT INTO node_commands(node_id,type,config_version)
		SELECT id,$2,config_version FROM nodes WHERE id=$1 RETURNING id`,
		nodeID, cmdType).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (d *DB) PendingCommands(ctx context.Context, nodeID int64) ([]models.NodeCommand, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id,node_id,deployment_id,type,config_version,payload,created_at
		FROM node_commands WHERE node_id=$1 AND status IN ('pending','delivered') ORDER BY id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NodeCommand{}
	for rows.Next() {
		var cmd models.NodeCommand
		if err := rows.Scan(&cmd.ID, &cmd.NodeID, &cmd.DeploymentID, &cmd.Type,
			&cmd.ConfigVersion, &cmd.Payload, &cmd.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, cmd)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		ids := make([]int64, len(out))
		for i, cmd := range out {
			ids[i] = cmd.ID
		}
		_, _ = d.Pool.Exec(ctx, `UPDATE node_commands SET status='delivered', delivered_at=now()
			WHERE id=ANY($1) AND status='pending'`, ids)
	}
	return out, nil
}

func (d *DB) PendingCommandCount(ctx context.Context, nodeID int64) int {
	var n int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM node_commands
		WHERE node_id=$1 AND status IN ('pending','delivered')`, nodeID).Scan(&n)
	return n
}

// CompleteCommand records an agent result and mirrors it onto the deployment
// and the node's subscriptions. Returns the deployment id (0 when none).
var ErrVersionMismatch = errors.New("applied config version does not match the command")

func (d *DB) CompleteCommand(ctx context.Context, nodeID, commandID int64, status, detail string, appliedVersion int64) (int64, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var deploymentID *int64
	var cmdType string
	err = tx.QueryRow(ctx, `UPDATE node_commands SET status=$3, detail=$4, completed_at=now()
		WHERE id=$1 AND node_id=$2 AND status IN ('pending','delivered')
		  AND ($5=0 OR config_version=$5 OR type<>'apply_config')
		RETURNING deployment_id, type`, commandID, nodeID, status, detail, appliedVersion).Scan(&deploymentID, &cmdType)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM node_commands
			WHERE id=$1 AND node_id=$2 AND status IN ('pending','delivered'))`,
			commandID, nodeID).Scan(&exists)
		if exists {
			return 0, ErrVersionMismatch
		}
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if deploymentID != nil {
		depStatus := "applied"
		if status != "applied" {
			depStatus = "failed"
		}
		if _, err := tx.Exec(ctx, `UPDATE node_deployments SET status=$2, detail=$3, completed_at=now()
			WHERE id=$1 AND status='pending'`, *deploymentID, depStatus, detail); err != nil {
			return 0, err
		}
		if cmdType == "apply_config" {
			// Only the node's current config version may mirror onto
			// subscriptions; a late report for a superseded deployment
			// must not fake the state of a newer one.
			if depStatus == "applied" {
				_, err = tx.Exec(ctx, `UPDATE subscriptions SET deployment_status='applied',
					last_synced_at=now() WHERE node_id=$1 AND status='active'
					AND EXISTS (SELECT 1 FROM node_deployments d JOIN nodes n ON n.id=d.node_id
						WHERE d.id=$2 AND d.config_version=n.config_version)`, nodeID, *deploymentID)
			} else {
				_, err = tx.Exec(ctx, `UPDATE subscriptions SET deployment_status='failed'
					WHERE node_id=$1 AND status='active'
					AND EXISTS (SELECT 1 FROM node_deployments d JOIN nodes n ON n.id=d.node_id
						WHERE d.id=$2 AND d.config_version=n.config_version)`, nodeID, *deploymentID)
			}
			if err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if deploymentID == nil {
		return 0, nil
	}
	return *deploymentID, nil
}

func (d *DB) ListDeployments(ctx context.Context, nodeID int64, limit int) ([]models.NodeDeployment, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := d.Pool.Query(ctx, `SELECT id,node_id,config_version,status,detail,rollback_status,created_at,completed_at
		FROM node_deployments WHERE node_id=$1 ORDER BY id DESC LIMIT $2`, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.NodeDeployment{}
	for rows.Next() {
		var dep models.NodeDeployment
		if err := rows.Scan(&dep.ID, &dep.NodeID, &dep.ConfigVersion, &dep.Status, &dep.Detail,
			&dep.RollbackStatus, &dep.CreatedAt, &dep.CompletedAt); err != nil {
			return nil, err
		}
		out = append(out, dep)
	}
	return out, rows.Err()
}

func (d *DB) DeploymentStats(ctx context.Context) (total, applied int, err error) {
	err = d.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('applied','failed')),
		count(*) FILTER (WHERE status='applied') FROM node_deployments`).Scan(&total, &applied)
	return
}

func (d *DB) MarkDeploymentRollback(ctx context.Context, deploymentID int64, rollbackStatus string) {
	_, _ = d.Pool.Exec(ctx, `UPDATE node_deployments SET rollback_status=$2 WHERE id=$1`,
		deploymentID, rollbackStatus)
}

// ---------- Per-node proxy state ----------

// ActiveSecretsByNodePort: desired state for one node, port -> secrets.
func (d *DB) ActiveSecretsByNodePort(ctx context.Context, nodeID int64) (map[int][]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT port, secret FROM subscriptions
		WHERE node_id=$1 AND status='active' AND (expires_at IS NULL OR expires_at>now())
		ORDER BY port, id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int][]string{}
	for rows.Next() {
		var port int
		var secret string
		if err := rows.Scan(&port, &secret); err != nil {
			return nil, err
		}
		out[port] = append(out[port], secret)
	}
	return out, rows.Err()
}

// ActiveSecretCountOnNodePort counts deployed secrets on one node port,
// excluding the group (or single ungrouped subscription) being edited.
// Expired-but-not-yet-swept rows do not occupy a secret slot.
func (d *DB) ActiveSecretCountOnNodePort(ctx context.Context, nodeID int64, port int, excludeGroup string, excludeID int64) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM subscriptions
		WHERE node_id=$1 AND port=$2 AND status='active'
		  AND (expires_at IS NULL OR expires_at>now())
		  AND NOT (($3<>'' AND group_id=$3) OR ($3='' AND $4>0 AND id=$4))`,
		nodeID, port, excludeGroup, excludeID).Scan(&n)
	return n, err
}

func (d *DB) NodeSubscriptions(ctx context.Context, nodeID int64) ([]models.Subscription, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+subCols+` FROM subscriptions WHERE node_id=$1 ORDER BY id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Subscription{}
	for rows.Next() {
		s, err := scanSub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MoveGroupToNode reassigns every member of a group to another node.
func (d *DB) MoveGroupToNode(ctx context.Context, groupID string, subID, nodeID int64) error {
	var err error
	if groupID != "" {
		_, err = d.Pool.Exec(ctx, `UPDATE subscriptions SET node_id=$2, deployment_status='pending'
			WHERE group_id=$1`, groupID, nodeID)
	} else {
		_, err = d.Pool.Exec(ctx, `UPDATE subscriptions SET node_id=$2, deployment_status='pending'
			WHERE id=$1`, subID, nodeID)
	}
	return err
}

// ExpireOverdueNodes is ExpireOverdue plus the affected node ids.
func (d *DB) ExpireOverdueNodes(ctx context.Context) ([]int64, error) {
	rows, err := d.Pool.Query(ctx, `UPDATE subscriptions SET status='expired'
		WHERE status='active' AND expires_at IS NOT NULL AND expires_at <= now()
		RETURNING COALESCE(node_id,0)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// PruneNodeData keeps metrics/heartbeats/nonces bounded.
func (d *DB) PruneNodeData(ctx context.Context) {
	_, _ = d.Pool.Exec(ctx, `DELETE FROM node_metrics WHERE ts < now() - interval '30 days'`)
	_, _ = d.Pool.Exec(ctx, `DELETE FROM node_heartbeats WHERE ts < now() - interval '7 days'`)
	_, _ = d.Pool.Exec(ctx, `DELETE FROM node_nonces WHERE ts < now() - interval '1 hour'`)
	_, _ = d.Pool.Exec(ctx, `DELETE FROM node_activity_logs WHERE ts < now() - interval '90 days'`)
}

func (d *DB) NodeSSHFingerprint(ctx context.Context, nodeID int64) string {
	var fp string
	_ = d.Pool.QueryRow(ctx, `SELECT ssh_host_key_fingerprint FROM nodes WHERE id=$1`, nodeID).Scan(&fp)
	return fp
}

func (d *DB) SetNodeSSHFingerprint(ctx context.Context, nodeID int64, fingerprint string) {
	_, _ = d.Pool.Exec(ctx, `UPDATE nodes SET ssh_host_key_fingerprint=$2 WHERE id=$1`, nodeID, fingerprint)
}
