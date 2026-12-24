package services

import (
	"context"
	"strconv"

	"mtproxy/internal/config"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
)

// LoadSettings reads settings from DB with env-derived defaults.
func LoadSettings(ctx context.Context, db *repositories.DB, cfg *config.Config) models.Settings {
	m, _ := db.GetSettingsMap(ctx)
	s := models.Settings{
		PublicDomain:      cfg.LegacyPublicDomain(),
		ServerIP:          cfg.LegacyServerIP(),
		ProxyTag:          cfg.MTProxyTag,
		SampleInterval:    60,
		AutoBackupEnabled: false,
		AutoBackupHours:   24,
		AutoBackupKeep:    7,
		BackupEncrypt:     false,
		MasterAsProxyNode: true,
		// Owner-confirmed project address; editable/hideable in Settings.
		GithubURL: "https://github.com/AMIRALI-IRX",
	}
	if v, ok := m["public_domain"]; ok {
		s.PublicDomain = v
	}
	if v, ok := m["server_ip"]; ok {
		s.ServerIP = v
	}
	if v, ok := m["proxy_tag"]; ok {
		s.ProxyTag = v
	}
	if v, ok := m["sample_interval"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 15 && n <= 3600 {
			s.SampleInterval = n
		}
	}
	if v, ok := m["auto_backup_enabled"]; ok {
		s.AutoBackupEnabled = v == "true"
	}
	if v, ok := m["auto_backup_hours"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 24*30 {
			s.AutoBackupHours = n
		}
	}
	if v, ok := m["auto_backup_keep"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 365 {
			s.AutoBackupKeep = n
		}
	}
	if v, ok := m["backup_encrypt"]; ok {
		s.BackupEncrypt = v == "true"
	}
	if v, ok := m["master_as_proxy_node"]; ok {
		s.MasterAsProxyNode = v == "true"
	}
	if v, ok := m["github_url"]; ok {
		s.GithubURL = v
	}
	return s
}

// SeedSettings persists env defaults once (never overwrites panel edits).
func SeedSettings(ctx context.Context, db *repositories.DB, cfg *config.Config) {
	_ = db.SeedSetting(ctx, "public_domain", cfg.LegacyPublicDomain())
	_ = db.SeedSetting(ctx, "server_ip", cfg.LegacyServerIP())
	_ = db.SeedSetting(ctx, "proxy_tag", cfg.MTProxyTag)
}
