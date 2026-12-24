package config

import (
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hex32Re = regexp.MustCompile(`^[0-9a-f]{32}$`)

const Version = "0.0.1"

type Config struct {
	DatabaseURL      string
	RedisURL         string
	PanelUsername    string
	PanelPassword    string
	PublicHost       string // legacy: domain or IP
	ServerIP         string
	MTProxyPort      int
	MTProxyContainer string
	MTProxyTag       string
	PanelEncKey      string
	SessionTTL       time.Duration
	BackupDir        string
	ListenAddr       string
	CookieSecure     bool
	LocalNodeToken   string // registration token for the local agent (from .env)
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func sessionTTL() time.Duration {
	h := envInt("SESSION_TTL_HOURS", 12)
	if h < 0 {
		h = 0
	}
	if h > 24*365 {
		h = 24 * 365
	}
	return time.Duration(h) * time.Hour
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func Load() (*Config, error) {
	c := &Config{
		DatabaseURL:      env("DATABASE_URL", ""),
		RedisURL:         env("REDIS_URL", "redis://localhost:6379/0"),
		PanelUsername:    env("PANEL_USERNAME", ""),
		PanelPassword:    env("PANEL_PASSWORD", ""),
		PublicHost:       env("PUBLIC_HOST", ""),
		ServerIP:         env("SERVER_IP", ""),
		MTProxyPort:      envInt("MTPROXY_PORT", 443),
		MTProxyContainer: env("MTPROXY_CONTAINER", "mtproxy-pro"),
		MTProxyTag:       strings.ToLower(env("MTPROXY_TAG", "")),
		PanelEncKey:      os.Getenv("PANEL_ENC_KEY"),
		SessionTTL:       sessionTTL(),
		BackupDir:        env("BACKUP_DIR", "./backups"),
		ListenAddr:       env("LISTEN_ADDR", ":8080"),
		CookieSecure:     envBool("COOKIE_SECURE", false),
		LocalNodeToken:   os.Getenv("LOCAL_NODE_TOKEN"),
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required (e.g. postgres://user:pass@host:5432/dbname?sslmode=disable)")
	}
	if (c.PanelUsername == "") != (c.PanelPassword == "") {
		return nil, fmt.Errorf("PANEL_USERNAME and PANEL_PASSWORD must be set together")
	}
	if c.MTProxyPort < 1 || c.MTProxyPort > 65535 {
		return nil, fmt.Errorf("MTPROXY_PORT out of range: %d", c.MTProxyPort)
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 12 * time.Hour
	}
	if c.SessionTTL > 30*24*time.Hour {
		// Also guards the hours->Duration multiplication against overflow
		// for absurd SESSION_TTL_HOURS values.
		return nil, fmt.Errorf("SESSION_TTL_HOURS out of range (max 720)")
	}
	if c.MTProxyTag != "" && !hex32Re.MatchString(c.MTProxyTag) {
		return nil, fmt.Errorf("MTPROXY_TAG must be empty or 32 hex characters")
	}
	if c.ServerIP != "" && net.ParseIP(c.ServerIP) == nil {
		return nil, fmt.Errorf("SERVER_IP must be an IP address")
	}
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return nil, fmt.Errorf("LISTEN_ADDR must be host:port: %v", err)
	}
	return c, nil
}

// EnvAdminEnabled reports whether the env-managed super admin exists.
func (c *Config) EnvAdminEnabled() bool { return c.PanelUsername != "" && c.PanelPassword != "" }

// LegacyPublicDomain / LegacyServerIP split PUBLIC_HOST into domain vs IP.
func (c *Config) LegacyPublicDomain() string {
	if c.PublicHost != "" && net.ParseIP(c.PublicHost) == nil {
		return c.PublicHost
	}
	return ""
}

func (c *Config) LegacyServerIP() string {
	if c.ServerIP != "" {
		return c.ServerIP
	}
	if c.PublicHost != "" && net.ParseIP(c.PublicHost) != nil {
		return c.PublicHost
	}
	return ""
}
