package config

import "testing"

func TestLoadRejectsBadTagAndTTL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("MTPROXY_TAG", "not-hex")
	if _, err := Load(); err == nil {
		t.Error("invalid MTPROXY_TAG accepted")
	}
	t.Setenv("MTPROXY_TAG", "0123456789abcdef0123456789abcdef")
	t.Setenv("SESSION_TTL_HOURS", "999999999")
	if _, err := Load(); err == nil {
		t.Error("absurd SESSION_TTL_HOURS accepted")
	}
	t.Setenv("SESSION_TTL_HOURS", "12")
	t.Setenv("SERVER_IP", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Error("invalid SERVER_IP accepted")
	}
	t.Setenv("SERVER_IP", "203.0.113.10")
	if _, err := Load(); err != nil {
		t.Errorf("valid config rejected: %v", err)
	}
}
