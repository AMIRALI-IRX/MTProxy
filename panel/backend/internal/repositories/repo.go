package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"mtproxy/internal/models"
)

var ErrNotFound = errors.New("not found")

// ---------- Admins ----------

const adminCols = `id, username, pw_hash, role, permissions, quota_gb, disabled, created_at, last_login`

func scanAdmin(row pgx.Row) (*models.Admin, error) {
	var a models.Admin
	err := row.Scan(&a.ID, &a.Username, &a.PwHash, &a.Role, &a.Permissions,
		&a.QuotaGB, &a.Disabled, &a.CreatedAt, &a.LastLogin)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if a.Permissions == nil {
		a.Permissions = []string{}
	}
	return &a, nil
}

func (d *DB) GetAdmin(ctx context.Context, username string) (*models.Admin, error) {
	return scanAdmin(d.Pool.QueryRow(ctx,
		`SELECT `+adminCols+` FROM admins WHERE lower(username)=lower($1)`, username))
}

func (d *DB) ListAdmins(ctx context.Context) ([]models.Admin, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+adminCols+` FROM admins ORDER BY lower(username)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Admin{}
	for rows.Next() {
		var a models.Admin
		if err := rows.Scan(&a.ID, &a.Username, &a.PwHash, &a.Role, &a.Permissions,
			&a.QuotaGB, &a.Disabled, &a.CreatedAt, &a.LastLogin); err != nil {
			return nil, err
		}
		if a.Permissions == nil {
			a.Permissions = []string{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) CreateAdmin(ctx context.Context, a *models.Admin) error {
	return d.Pool.QueryRow(ctx,
		`INSERT INTO admins(username,pw_hash,role,permissions,quota_gb,disabled)
		 VALUES($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		a.Username, a.PwHash, a.Role, a.Permissions, a.QuotaGB, a.Disabled).
		Scan(&a.ID, &a.CreatedAt)
}

func (d *DB) UpdateAdmin(ctx context.Context, a *models.Admin) error {
	ct, err := d.Pool.Exec(ctx,
		`UPDATE admins SET username=$2, pw_hash=$3, role=$4, permissions=$5, quota_gb=$6, disabled=$7
		 WHERE id=$1`,
		a.ID, a.Username, a.PwHash, a.Role, a.Permissions, a.QuotaGB, a.Disabled)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteAdmin(ctx context.Context, username string) error {
	ct, err := d.Pool.Exec(ctx, `DELETE FROM admins WHERE lower(username)=lower($1)`, username)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAdminAndTokens removes an admin and their API tokens atomically, so
// a future same-name account can never inherit live tokens.
func (d *DB) DeleteAdminAndTokens(ctx context.Context, username string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM api_tokens WHERE lower(username)=lower($1)`, username); err != nil {
		return err
	}
	ct, err := tx.Exec(ctx, `DELETE FROM admins WHERE lower(username)=lower($1)`, username)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (d *DB) TouchLastLogin(ctx context.Context, username string) {
	_, _ = d.Pool.Exec(ctx, `UPDATE admins SET last_login=now() WHERE lower(username)=lower($1)`, username)
}

func (d *DB) CountSuperAdmins(ctx context.Context) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx,
		`SELECT count(*) FROM admins WHERE role='super_admin' AND NOT disabled`).Scan(&n)
	return n, err
}

// QuotaUsage returns (usedGB, proxyCount) for subscriptions created by username.
// Unlimited-volume plans (volume_gb=0) count as proxies but add no GB; they are
// refused at creation time for finite-quota admins.
func (d *DB) QuotaUsage(ctx context.Context, username string) (float64, int, error) {
	var used float64
	var count int
	err := d.Pool.QueryRow(ctx,
		`SELECT COALESCE(sum(volume_gb),0), count(*) FROM subscriptions WHERE lower(created_by)=lower($1)`,
		username).Scan(&used, &count)
	return used, count, err
}

// ---------- API tokens ----------

func (d *DB) CreateToken(ctx context.Context, username, name, hash string) (*models.APIToken, error) {
	t := &models.APIToken{Username: username, Name: name}
	err := d.Pool.QueryRow(ctx,
		`INSERT INTO api_tokens(username,name,token_hash) VALUES($1,$2,$3) RETURNING id, created_at`,
		username, name, hash).Scan(&t.ID, &t.CreatedAt)
	return t, err
}

func (d *DB) ListTokens(ctx context.Context, username string) ([]models.APIToken, error) {
	rows, err := d.Pool.Query(ctx,
		`SELECT id, username, name, created_at, last_used_at, revoked FROM api_tokens
		 WHERE lower(username)=lower($1) ORDER BY id DESC`, username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.APIToken{}
	for rows.Next() {
		var t models.APIToken
		if err := rows.Scan(&t.ID, &t.Username, &t.Name, &t.CreatedAt, &t.LastUsedAt, &t.Revoked); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (d *DB) GetTokenByHash(ctx context.Context, hash string) (*models.APIToken, error) {
	var t models.APIToken
	err := d.Pool.QueryRow(ctx,
		`SELECT id, username, name, created_at, last_used_at, revoked FROM api_tokens WHERE token_hash=$1`,
		hash).Scan(&t.ID, &t.Username, &t.Name, &t.CreatedAt, &t.LastUsedAt, &t.Revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, err
}

func (d *DB) RevokeToken(ctx context.Context, username string, id int64) error {
	ct, err := d.Pool.Exec(ctx,
		`UPDATE api_tokens SET revoked=TRUE WHERE id=$1 AND lower(username)=lower($2)`, id, username)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTokensForUser revokes every API token of a username (admin deletion
// must not leave tokens that a future same-name account would inherit).
func (d *DB) DeleteTokensForUser(ctx context.Context, username string) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM api_tokens WHERE lower(username)=lower($1)`, username)
	return err
}

func (d *DB) TouchToken(ctx context.Context, id int64) {
	_, _ = d.Pool.Exec(ctx, `UPDATE api_tokens SET last_used_at=now() WHERE id=$1`, id)
}

// ---------- Login fails / lockout ----------

const (
	LockoutThreshold = 5
	LockoutWindow    = 15 * time.Minute
)

func (d *DB) RecordLoginFail(ctx context.Context, username, ip string) {
	_, _ = d.Pool.Exec(ctx, `INSERT INTO login_fails(username,ip) VALUES($1,$2)`, username, ip)
}

func (d *DB) LoginFailCount(ctx context.Context, username, ip string) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx,
		`SELECT count(*) FROM login_fails WHERE lower(username)=lower($1) AND ip=$2 AND failed_at > now() - $3::interval`,
		username, ip, fmt.Sprintf("%d seconds", int(LockoutWindow.Seconds()))).Scan(&n)
	return n, err
}

func (d *DB) ClearLoginFails(ctx context.Context, username, ip string) {
	_, _ = d.Pool.Exec(ctx, `DELETE FROM login_fails WHERE lower(username)=lower($1) AND ip=$2`, username, ip)
}

// ---------- Subscriptions ----------

const subCols = `id, name, secret, created_at, expires_at, status, note, port_name,
	volume_gb, user_count, ip_limit, coefficient, group_id, port, created_by,
	COALESCE(node_id,0), deployment_status, last_synced_at`

func scanSub(rows pgx.Rows) (models.Subscription, error) {
	var s models.Subscription
	err := rows.Scan(&s.ID, &s.Name, &s.Secret, &s.CreatedAt, &s.ExpiresAt, &s.Status,
		&s.Note, &s.PortName, &s.VolumeGB, &s.UserCount, &s.IPLimit, &s.Coefficient,
		&s.GroupID, &s.Port, &s.CreatedBy, &s.NodeID, &s.DeploymentStatus, &s.LastSyncedAt)
	return s, err
}

func (d *DB) ListSubscriptions(ctx context.Context) ([]models.Subscription, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+subCols+` FROM subscriptions ORDER BY id`)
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

func (d *DB) GetSubscription(ctx context.Context, id int64) (*models.Subscription, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+subCols+` FROM subscriptions WHERE id=$1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrNotFound
	}
	s, err := scanSub(rows)
	return &s, err
}

// GroupMembers returns all rows of the group the given subscription belongs to
// (or just itself when group_id is empty).
func (d *DB) GroupMembers(ctx context.Context, sub *models.Subscription) ([]models.Subscription, error) {
	if sub.GroupID == "" {
		return []models.Subscription{*sub}, nil
	}
	rows, err := d.Pool.Query(ctx, `SELECT `+subCols+` FROM subscriptions WHERE group_id=$1 ORDER BY id`, sub.GroupID)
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

func (d *DB) InsertSubscription(ctx context.Context, s *models.Subscription) error {
	return d.Pool.QueryRow(ctx,
		`INSERT INTO subscriptions(name,secret,expires_at,status,note,port_name,volume_gb,
		   user_count,ip_limit,coefficient,group_id,port,created_by,node_id,deployment_status)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NULLIF($14,0),'pending') RETURNING id, created_at`,
		s.Name, s.Secret, s.ExpiresAt, s.Status, s.Note, s.PortName, s.VolumeGB,
		s.UserCount, s.IPLimit, s.Coefficient, s.GroupID, s.Port, s.CreatedBy, s.NodeID).
		Scan(&s.ID, &s.CreatedAt)
}

const insertSubSQL = `INSERT INTO subscriptions(name,secret,expires_at,status,note,port_name,volume_gb,
	   user_count,ip_limit,coefficient,group_id,port,created_by,node_id,deployment_status)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NULLIF($14,0),'pending') RETURNING id, created_at`

func insertSubTx(ctx context.Context, tx pgx.Tx, s *models.Subscription) error {
	return tx.QueryRow(ctx, insertSubSQL,
		s.Name, s.Secret, s.ExpiresAt, s.Status, s.Note, s.PortName, s.VolumeGB,
		s.UserCount, s.IPLimit, s.Coefficient, s.GroupID, s.Port, s.CreatedBy, s.NodeID).
		Scan(&s.ID, &s.CreatedAt)
}

// InsertSubscriptions inserts a whole proxy group atomically: a failure
// halfway must not leave orphan secrets behind an error response.
func (d *DB) InsertSubscriptions(ctx context.Context, subs []models.Subscription) ([]models.Subscription, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	out := make([]models.Subscription, len(subs))
	copy(out, subs)
	for i := range out {
		if err := insertSubTx(ctx, tx, &out[i]); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

const updateSubSQL = `UPDATE subscriptions SET name=$2, expires_at=$3, status=$4, note=$5, port_name=$6,
	   volume_gb=$7, user_count=$8, ip_limit=$9, coefficient=$10, port=$11,
	   node_id=NULLIF($12,0) WHERE id=$1`

func updateSubTx(ctx context.Context, tx pgx.Tx, s *models.Subscription) error {
	ct, err := tx.Exec(ctx, updateSubSQL,
		s.ID, s.Name, s.ExpiresAt, s.Status, s.Note, s.PortName, s.VolumeGB,
		s.UserCount, s.IPLimit, s.Coefficient, s.Port, s.NodeID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ApplyGroupUpdate atomically inserts new members, updates existing ones and
// deletes removed ones (user-count changes on a proxy group).
func (d *DB) ApplyGroupUpdate(ctx context.Context, insert, update []models.Subscription, deleteIDs []int64) ([]models.Subscription, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	for _, id := range deleteIDs {
		if _, err := tx.Exec(ctx, `DELETE FROM subscriptions WHERE id=$1`, id); err != nil {
			return nil, err
		}
	}
	inserted := make([]models.Subscription, len(insert))
	copy(inserted, insert)
	for i := range inserted {
		if err := insertSubTx(ctx, tx, &inserted[i]); err != nil {
			return nil, err
		}
	}
	for i := range update {
		if err := updateSubTx(ctx, tx, &update[i]); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return inserted, nil
}

func (d *DB) UpdateSubscription(ctx context.Context, s *models.Subscription) error {
	ct, err := d.Pool.Exec(ctx,
		`UPDATE subscriptions SET name=$2, expires_at=$3, status=$4, note=$5, port_name=$6,
		   volume_gb=$7, user_count=$8, ip_limit=$9, coefficient=$10, port=$11,
		   node_id=NULLIF($12,0) WHERE id=$1`,
		s.ID, s.Name, s.ExpiresAt, s.Status, s.Note, s.PortName, s.VolumeGB,
		s.UserCount, s.IPLimit, s.Coefficient, s.Port, s.NodeID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteSubscription(ctx context.Context, id int64) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM subscriptions WHERE id=$1`, id)
	return err
}

func (d *DB) PortsInUse(ctx context.Context) (map[int]bool, error) {
	return d.portsInUse(ctx, 0)
}

// PortsInUseOnNode is PortsInUse scoped to one node: a port used by a remote
// node's proxy says nothing about whether the master host port is free.
func (d *DB) PortsInUseOnNode(ctx context.Context, nodeID int64) (map[int]bool, error) {
	return d.portsInUse(ctx, nodeID)
}

func (d *DB) portsInUse(ctx context.Context, nodeID int64) (map[int]bool, error) {
	rows, err := d.Pool.Query(ctx, `SELECT DISTINCT port FROM subscriptions
		WHERE $1=0 OR node_id=$1`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rows.Err()
}

// ---------- Settings ----------

func (d *DB) GetSettingsMap(ctx context.Context) (map[string]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (d *DB) SetSetting(ctx context.Context, key, value string) error {
	_, err := d.Pool.Exec(ctx,
		`INSERT INTO settings(key,value,updated_at) VALUES($1,$2,now())
		 ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, value)
	return err
}

// SetSettings writes several settings atomically.
func (d *DB) SetSettings(ctx context.Context, kv [][2]string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, pair := range kv {
		if _, err := tx.Exec(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,now())
			ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`,
			pair[0], pair[1]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SeedSetting inserts only when absent (env defaults never overwrite panel edits).
func (d *DB) SeedSetting(ctx context.Context, key, value string) error {
	if value == "" {
		return nil
	}
	_, err := d.Pool.Exec(ctx,
		`INSERT INTO settings(key,value) VALUES($1,$2) ON CONFLICT(key) DO NOTHING`, key, value)
	return err
}

// ---------- Audit ----------

func (d *DB) Audit(ctx context.Context, actor, action, target, result, ip string) {
	_, _ = d.Pool.Exec(ctx,
		`INSERT INTO audit(actor,action,target,result,ip) VALUES($1,$2,$3,$4,$5)`,
		actor, action, target, result, ip)
}

func (d *DB) SearchAudit(ctx context.Context, q, result string, limit int) ([]models.AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var sb strings.Builder
	sb.WriteString(`SELECT id, ts, actor, action, target, result, ip FROM audit WHERE 1=1`)
	args := []any{}
	if q != "" {
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		args = append(args, "%"+esc+"%")
		fmt.Fprintf(&sb, ` AND (actor ILIKE $%d OR action ILIKE $%d OR target ILIKE $%d)`, len(args), len(args), len(args))
	}
	if result != "" {
		args = append(args, result)
		fmt.Fprintf(&sb, ` AND result=$%d`, len(args))
	}
	args = append(args, limit)
	fmt.Fprintf(&sb, ` ORDER BY id DESC LIMIT $%d`, len(args))

	rows, err := d.Pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.AuditEntry{}
	for rows.Next() {
		var e models.AuditEntry
		if err := rows.Scan(&e.ID, &e.TS, &e.Actor, &e.Action, &e.Target, &e.Result, &e.IP); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------- Samples ----------

func (d *DB) InsertSample(ctx context.Context, s models.Sample) error {
	_, err := d.Pool.Exec(ctx,
		`INSERT INTO samples(running,cpu,mem,net_in,net_out,host_cpu,host_mem)
		 VALUES($1,$2,$3,$4,$5,$6,$7)`,
		s.Running, s.CPU, s.Mem, s.NetIn, s.NetOut, s.HostCPU, s.HostMem)
	return err
}

func (d *DB) InsertPortSample(ctx context.Context, s models.PortSample) error {
	_, err := d.Pool.Exec(ctx,
		`INSERT INTO port_samples(port,net_in,net_out,cpu,mem) VALUES($1,$2,$3,$4,$5)`,
		s.Port, s.NetIn, s.NetOut, s.CPU, s.Mem)
	return err
}

func (d *DB) RecentSamples(ctx context.Context, limit int) ([]models.Sample, error) {
	if limit <= 0 || limit > 5000 {
		limit = 120
	}
	rows, err := d.Pool.Query(ctx,
		`SELECT ts,running,cpu,mem,net_in,net_out,host_cpu,host_mem FROM samples
		 ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Sample{}
	for rows.Next() {
		var s models.Sample
		if err := rows.Scan(&s.TS, &s.Running, &s.CPU, &s.Mem, &s.NetIn, &s.NetOut, &s.HostCPU, &s.HostMem); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	// chronological order for charts
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (d *DB) PortTraffic(ctx context.Context, port int, hours int) ([]models.PortSample, error) {
	if hours <= 0 || hours > 24*30 {
		hours = 24
	}
	rows, err := d.Pool.Query(ctx,
		`SELECT ts,port,net_in,net_out,cpu,mem FROM port_samples
		 WHERE port=$1 AND ts > now() - $2::interval ORDER BY ts`,
		port, fmt.Sprintf("%d hours", hours))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.PortSample{}
	for rows.Next() {
		var s models.PortSample
		if err := rows.Scan(&s.TS, &s.Port, &s.NetIn, &s.NetOut, &s.CPU, &s.Mem); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// PruneSamples keeps roughly 30 days of samples.
func (d *DB) PruneSamples(ctx context.Context) {
	_, _ = d.Pool.Exec(ctx, `DELETE FROM samples WHERE ts < now() - interval '30 days'`)
	_, _ = d.Pool.Exec(ctx, `DELETE FROM port_samples WHERE ts < now() - interval '30 days'`)
	_, _ = d.Pool.Exec(ctx, `DELETE FROM login_fails WHERE failed_at < now() - interval '1 day'`)
}
