package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mtproxy/internal/models"
)

// IPv6 node hosts are IPs, not domains; panel settings win for the local node.
func TestNodeEndpointIPv6AndLocalSettings(t *testing.T) {
	settings := models.Settings{ServerIP: "203.0.113.10", PublicDomain: "proxy.example.com"}
	remote := &models.Node{Host: "2606:4700:4700::1111"}
	ip, domain := NodeEndpoint(remote, settings)
	if ip != "2606:4700:4700::1111" || domain != "" {
		t.Errorf("IPv6 host misclassified: ip=%q domain=%q", ip, domain)
	}
	local := &models.Node{IsLocal: true, PublicIP: "198.51.100.1", PublicDomain: "old.example.com"}
	ip, domain = NodeEndpoint(local, settings)
	if ip != settings.ServerIP || domain != settings.PublicDomain {
		t.Errorf("local endpoint must follow settings, got %s %s", ip, domain)
	}
}

func TestNodeStatusFutureHeartbeat(t *testing.T) {
	n := nodeWithHeartbeat(-time.Hour) // heartbeat one hour in the future
	if got := NodeStatus(n, time.Now()); got == "online" {
		t.Error("future heartbeat must not report online")
	}
}

func TestMemorySessionsRevokeAllAndPrune(t *testing.T) {
	s := NewMemorySessions(time.Hour)
	ctx := context.Background()
	tok, _, err := s.Create(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, tok); err == nil {
		t.Error("session survived RevokeAll")
	}
	// Expired entries are pruned on Create, not kept forever.
	s.byID["stale"] = Session{Username: "bob"}
	s.exp["stale"] = time.Now().Add(-time.Minute)
	if _, _, err := s.Create(ctx, "carol"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.byID["stale"]; ok {
		t.Error("expired session not pruned")
	}
}

func TestValidateBackupData(t *testing.T) {
	good := &backupData{Version: 1,
		Admins: []map[string]any{}, Subscriptions: []map[string]any{},
		Settings: []map[string]any{}, APITokens: []map[string]any{},
		Audit: []map[string]any{}}
	if err := validateBackupData(good); err != nil {
		t.Errorf("valid backup rejected: %v", err)
	}
	if err := validateBackupData(&backupData{Version: 2}); err == nil {
		t.Error("unknown backup version accepted")
	}
	missing := *good
	missing.Admins = nil
	if err := validateBackupData(&missing); err == nil {
		t.Error("backup missing admins table accepted")
	}
}

func TestPruneAutoBackupsKeepGuard(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"auto-1.zip", "auto-2.zip", "backup-1.zip"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b := &BackupService{Dir: dir}
	b.PruneAutoBackups(0) // must not panic or delete everything
	if _, err := os.Stat(filepath.Join(dir, "backup-1.zip")); err != nil {
		t.Error("manual backup pruned")
	}
	autos := 0
	for _, name := range []string{"auto-1.zip", "auto-2.zip"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			autos++
		}
	}
	if autos != 1 {
		t.Errorf("keep=0 should clamp to 1 auto backup, left %d", autos)
	}
	// Symlinks in the backup dir are never followed.
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "evil.zip")); err == nil {
		if _, err := b.Path("evil.zip"); err == nil {
			t.Error("symlinked backup path accepted")
		}
	}
}
