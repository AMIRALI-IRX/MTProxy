package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"mtproxy/internal/repositories"
	"mtproxy/internal/utils"
)

// Backup format: zip containing manifest.json + data.json (full export of
// admins, subscriptions, settings, api_tokens, audit). Optionally the whole
// zip is AES-256-GCM encrypted with PANEL_ENC_KEY (see utils/crypto.go);
// the key itself is never inside the backup.

type BackupInfo struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Encrypted bool      `json:"encrypted"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

type BackupService struct {
	Dir    string
	EncKey string
	DB     *repositories.DB
}

type backupData struct {
	Version       int              `json:"version"`
	CreatedAt     time.Time        `json:"created_at"`
	Admins        []map[string]any `json:"admins"`
	Subscriptions []map[string]any `json:"subscriptions"`
	Settings      []map[string]any `json:"settings"`
	APITokens     []map[string]any `json:"api_tokens"`
	Audit         []map[string]any `json:"audit"`
	Nodes         []map[string]any `json:"nodes,omitempty"`
	NodeCapacity  []map[string]any `json:"node_capacity,omitempty"`
}

func (b *BackupService) ensureDir() error {
	return os.MkdirAll(b.Dir, 0o700)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (b *BackupService) exportTable(ctx context.Context, q querier, table string) ([]map[string]any, error) {
	// Table names are fixed literals from export(), never user input.
	rows, err := q.Query(ctx, "SELECT to_jsonb(t) FROM "+table+" t")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (b *BackupService) export(ctx context.Context) (*backupData, error) {
	// One repeatable-read snapshot: tables exported at different instants
	// could reference rows that no longer exist (or miss new ones).
	tx, err := b.DB.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	data := &backupData{Version: 1, CreatedAt: time.Now().UTC()}
	if data.Admins, err = b.exportTable(ctx, tx, "admins"); err != nil {
		return nil, err
	}
	if data.Subscriptions, err = b.exportTable(ctx, tx, "subscriptions"); err != nil {
		return nil, err
	}
	if data.Settings, err = b.exportTable(ctx, tx, "settings"); err != nil {
		return nil, err
	}
	if data.APITokens, err = b.exportTable(ctx, tx, "api_tokens"); err != nil {
		return nil, err
	}
	if data.Audit, err = b.exportTable(ctx, tx, "audit"); err != nil {
		return nil, err
	}
	// Nodes and capacity are backed up; node credentials are deliberately
	// NOT (agents re-register with a fresh token after a restore).
	if data.Nodes, err = b.exportTable(ctx, tx, "nodes"); err != nil {
		return nil, err
	}
	if data.NodeCapacity, err = b.exportTable(ctx, tx, "node_capacity"); err != nil {
		return nil, err
	}
	return data, tx.Commit(ctx)
}

// Create writes a backup file. prefix is "backup", "auto" or "safety".
func (b *BackupService) Create(ctx context.Context, prefix string, encrypt bool) (*BackupInfo, error) {
	if err := b.ensureDir(); err != nil {
		return nil, err
	}
	data, err := b.export(ctx)
	if err != nil {
		return nil, fmt.Errorf("export database: %w", err)
	}
	dataJSON, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, err
	}
	manifest, _ := json.MarshalIndent(map[string]any{
		"app": "mtproxy-panel", "version": 1, "created_at": data.CreatedAt,
		"tables": []string{"admins", "nodes", "node_capacity", "subscriptions", "settings", "api_tokens", "audit"},
	}, "", "  ")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string][]byte{"manifest.json": manifest, "data.json": dataJSON} {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}

	payload := buf.Bytes()
	ext := ".zip"
	if encrypt {
		payload, err = utils.EncryptBackup(payload, b.EncKey)
		if err != nil {
			return nil, err
		}
		ext = ".zip.enc"
	}
	// Unique name (second-resolution timestamps alone collide on rapid or
	// concurrent creates and would silently overwrite the earlier backup),
	// written via temp file + rename so a crash never leaves a truncated
	// backup that looks valid in the list.
	var name, path string
	for attempt := 0; attempt < 10; attempt++ {
		suffix, err := utils.RandomHex(3)
		if err != nil {
			return nil, err
		}
		name = fmt.Sprintf("%s-%s-%s%s", prefix, time.Now().UTC().Format("20060102-150405"), suffix, ext)
		path = filepath.Join(b.Dir, name)
		tmp, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			continue
		}
		if _, err := tmp.Write(payload); err != nil {
			tmp.Close()
			os.Remove(path + ".tmp")
			return nil, err
		}
		if err := tmp.Close(); err != nil {
			os.Remove(path + ".tmp")
			return nil, err
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			os.Remove(path + ".tmp")
			return nil, err
		}
		break
	}
	if name == "" {
		return nil, fmt.Errorf("could not allocate a unique backup name")
	}
	sum := sha256.Sum256(payload)
	return &BackupInfo{
		Name: name, Size: int64(len(payload)), Encrypted: encrypt,
		SHA256: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC(),
	}, nil
}

func (b *BackupService) List() ([]BackupInfo, error) {
	if err := b.ensureDir(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(b.Dir)
	if err != nil {
		return nil, err
	}
	out := []BackupInfo{}
	for _, e := range entries {
		if e.IsDir() || !utils.ValidBackupName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue // never follow symlinks planted in the backup dir
		}
		f, err := os.Open(filepath.Join(b.Dir, e.Name()))
		if err != nil {
			continue
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, f)
		f.Close()
		if copyErr != nil {
			continue
		}
		sum := h.Sum(nil)
		out = append(out, BackupInfo{
			Name: e.Name(), Size: info.Size(),
			Encrypted: strings.HasSuffix(e.Name(), ".enc"),
			SHA256:    hex.EncodeToString(sum),
			CreatedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (b *BackupService) Path(name string) (string, error) {
	if !utils.ValidBackupName(name) {
		return "", fmt.Errorf("invalid backup name")
	}
	path := filepath.Join(b.Dir, filepath.Base(name))
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("backup is not a regular file")
	}
	return path, nil
}

// CountLatest is a cheap summary for health checks (no file hashing).
func (b *BackupService) CountLatest() (int, string) {
	entries, err := os.ReadDir(b.Dir)
	if err != nil {
		return 0, ""
	}
	count := 0
	latest := ""
	var latestTime time.Time
	for _, e := range entries {
		if e.IsDir() || !utils.ValidBackupName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		count++
		if info.ModTime().After(latestTime) {
			latestTime = info.ModTime()
			latest = e.Name()
		}
	}
	return count, latest
}

func (b *BackupService) Delete(name string) error {
	path, err := b.Path(name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// Restore imports a backup transactionally, after taking a safety backup.
func (b *BackupService) Restore(ctx context.Context, name string) (string, error) {
	path, err := b.Path(name)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if utils.IsEncryptedBackup(raw) {
		raw, err = utils.DecryptBackup(raw, b.EncKey)
		if err != nil {
			return "", fmt.Errorf("decrypt backup: %w", err)
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("invalid backup zip: %w", err)
	}
	var dataJSON []byte
	for _, f := range zr.File {
		if f.Name == "data.json" {
			if dataJSON != nil {
				return "", fmt.Errorf("backup contains duplicate data.json entries")
			}
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			dataJSON, err = io.ReadAll(io.LimitReader(rc, (512<<20)+1))
			rc.Close()
			if err != nil {
				return "", err
			}
			if len(dataJSON) > 512<<20 {
				return "", fmt.Errorf("backup data.json exceeds 512MB")
			}
		}
	}
	if dataJSON == nil {
		return "", fmt.Errorf("backup has no data.json")
	}
	var data backupData
	if err := json.Unmarshal(dataJSON, &data); err != nil {
		return "", fmt.Errorf("parse backup data: %w", err)
	}
	if err := validateBackupData(&data); err != nil {
		return "", err
	}

	safety, err := b.Create(ctx, "safety", false)
	if err != nil {
		return "", fmt.Errorf("pre-restore safety backup failed, restore aborted: %w", err)
	}

	tx, err := b.DB.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	// FK-safe order: subscriptions reference nodes; node child tables
	// cascade from nodes.
	for _, table := range []string{"audit", "api_tokens", "subscriptions", "admins", "settings", "nodes"} {
		if _, err := tx.Exec(ctx, "DELETE FROM "+table); err != nil {
			return "", err
		}
	}
	importRows := func(table string, rows []map[string]any) error {
		for _, row := range rows {
			rawRow, err := json.Marshal(row)
			if err != nil {
				return err
			}
			// jsonb_populate_record keeps this generic and type-correct.
			_, err = tx.Exec(ctx,
				fmt.Sprintf("INSERT INTO %s SELECT * FROM jsonb_populate_record(NULL::%s, $1::jsonb)", table, table),
				string(rawRow))
			if err != nil {
				return fmt.Errorf("import %s: %w", table, err)
			}
		}
		return nil
	}
	if err := importRows("admins", data.Admins); err != nil {
		return "", err
	}
	if err := importRows("nodes", data.Nodes); err != nil {
		return "", err
	}
	if err := importRows("node_capacity", data.NodeCapacity); err != nil {
		return "", err
	}
	// Old backups have no nodes: recreate the local node and reassign.
	if _, err := tx.Exec(ctx, `INSERT INTO nodes(name,is_local,enabled,location)
		SELECT 'سرور اصلی (محلی)', TRUE, TRUE, 'local'
		WHERE NOT EXISTS (SELECT 1 FROM nodes WHERE is_local)`); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_capacity(node_id) SELECT id FROM nodes
		ON CONFLICT(node_id) DO NOTHING`); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO node_credentials(node_id) SELECT id FROM nodes
		ON CONFLICT(node_id) DO NOTHING`); err != nil {
		return "", err
	}
	// Subscriptions pointing at nodes that are not in this backup (old
	// backups without nodes, or hand-trimmed files) are reassigned to the
	// local node BEFORE import; the FK would otherwise abort the restore.
	var localID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM nodes WHERE is_local`).Scan(&localID); err != nil {
		return "", fmt.Errorf("local node missing during restore: %w", err)
	}
	knownNodes := map[int64]bool{}
	for _, row := range data.Nodes {
		if id, ok := row["id"].(float64); ok {
			knownNodes[int64(id)] = true
		}
	}
	for _, row := range data.Subscriptions {
		raw, present := row["node_id"]
		if !present || raw == nil {
			row["node_id"] = localID
			continue
		}
		if id, ok := raw.(float64); !ok || !knownNodes[int64(id)] {
			row["node_id"] = localID
		}
	}
	if err := importRows("subscriptions", data.Subscriptions); err != nil {
		return "", err
	}
	if err := importRows("settings", data.Settings); err != nil {
		return "", err
	}
	if err := importRows("api_tokens", data.APITokens); err != nil {
		return "", err
	}
	if err := importRows("audit", data.Audit); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE subscriptions SET node_id=(SELECT id FROM nodes WHERE is_local)
		WHERE node_id IS NULL OR node_id NOT IN (SELECT id FROM nodes)`); err != nil {
		return "", err
	}
	for _, seq := range []string{"admins", "subscriptions", "api_tokens", "audit", "nodes"} {
		_, _ = tx.Exec(ctx, fmt.Sprintf(
			"SELECT setval(pg_get_serial_sequence('%s','id'), COALESCE((SELECT max(id) FROM %s),1))", seq, seq))
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("restored %s (safety backup: %s)", name, safety.Name), nil
}

// validateBackupData rejects files that are not panel backups before the
// destructive import starts (wrong version, missing tables).
func validateBackupData(data *backupData) error {
	if data.Version != 1 {
		return fmt.Errorf("unsupported backup version %d", data.Version)
	}
	if data.Admins == nil || data.Subscriptions == nil || data.Settings == nil ||
		data.APITokens == nil || data.Audit == nil {
		return fmt.Errorf("backup is missing required tables; refusing to restore")
	}
	return nil
}

// PruneAutoBackups deletes oldest auto-* backups beyond keep. Manual and
// safety backups are never touched.
func (b *BackupService) PruneAutoBackups(keep int) {
	if keep < 1 {
		keep = 1
	}
	list, err := b.List()
	if err != nil {
		return
	}
	autos := []BackupInfo{}
	for _, info := range list {
		if strings.HasPrefix(info.Name, "auto-") {
			autos = append(autos, info)
		}
	}
	if len(autos) <= keep {
		return
	}
	for _, old := range autos[keep:] { // List is newest-first
		_ = b.Delete(old.Name)
	}
}

// LastAutoBackup returns the newest auto backup time, or zero.
func (b *BackupService) LastAutoBackup() time.Time {
	list, err := b.List()
	if err != nil {
		return time.Time{}
	}
	for _, info := range list {
		if strings.HasPrefix(info.Name, "auto-") {
			return info.CreatedAt
		}
	}
	return time.Time{}
}
