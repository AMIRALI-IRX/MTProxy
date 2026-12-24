package handlers

import (
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

func TestTruncateUTF8Boundaries(t *testing.T) {
	s := strings.Repeat("پ", 100) // 2 bytes each
	if got := truncateTail(s, 51); !utf8.ValidString(got) {
		t.Error("truncateTail split a rune")
	}
	if got := truncateHead(s, 51); !utf8.ValidString(got) {
		t.Error("truncateHead split a rune")
	}
}

func TestCappedWriterConcurrent(t *testing.T) {
	w := &cappedWriter{cap: 1024}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, _ = w.Write([]byte("0123456789"))
				_ = w.String()
			}
		}()
	}
	wg.Wait()
	if len(w.String()) > 1024 {
		t.Error("cap exceeded")
	}
}

// A hostile Host header must not be interpolated into the shell install
// command shown to the admin.
func TestPanelBaseURLHostInjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, host := range []string{"evil.com;id", "$(id).example.com", "a b", "x`id`"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request.Host = host
		if got := panelBaseURL(c); strings.Contains(got, host) {
			t.Errorf("host %q interpolated into %q", host, got)
		}
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Request.Host = "panel.example.com:8443"
	if got := panelBaseURL(c); got != "http://panel.example.com:8443" {
		t.Errorf("normal host mangled: %q", got)
	}
}

func TestRedactSecretsMultilineKey(t *testing.T) {
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAAB3NzaC1yc2EAAAADAQABAAABAQC7\n-----END OPENSSH PRIVATE KEY-----"
	out := redactSecrets("failed with AAAAB3NzaC1yc2EAAAADAQABAAABAQC7 inside", key)
	if strings.Contains(out, "AAAAB3NzaC1yc2E") {
		t.Errorf("private key line leaked: %s", out)
	}
}
