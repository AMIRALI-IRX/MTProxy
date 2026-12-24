package handlers

import (
	"testing"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/config"
	"mtproxy/internal/middleware"
)

// Route registration must not panic (gin radix tree rejects static/param
// siblings) and must expose every contract endpoint.
func TestRegisterRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handlers{Cfg: &config.Config{}, Auth: &middleware.Authenticator{}}
	r := gin.New()
	h.Register(r)

	want := map[string]bool{
		"GET /health": false, "GET /ready": false,
		"POST /api/v1/auth/login": false, "POST /api/v1/auth/logout": false,
		"GET /api/v1/auth/me": false,
		"GET /api/v1/admins":  false, "POST /api/v1/admins": false,
		"PUT /api/v1/admins/:username": false, "DELETE /api/v1/admins/:username": false,
		"POST /api/v1/admins/:username/revoke-sessions": false,
		"PUT /api/v1/admins/:username/username":         false,
		"PUT /api/v1/admins/:username/password":         false,
		"GET /api/v1/admins/:username/tokens":           false,
		"POST /api/v1/admins/:username/tokens":          false,
		"DELETE /api/v1/admins/:username/tokens/:id":    false,
		"GET /api/v1/subscriptions":                     false, "POST /api/v1/subscriptions": false,
		"PUT /api/v1/subscriptions/:id":          false,
		"POST /api/v1/subscriptions/:id":         false, // bulk
		"POST /api/v1/subscriptions/:id/:action": false,
		"GET /api/v1/subscriptions/:id/traffic":  false,
		"GET /api/v1/proxy/status":               false, "POST /api/v1/proxy/:action": false,
		"GET /api/v1/proxy/links": false, "GET /api/v1/proxy/logs": false,
		"GET /api/v1/sponsored": false,
		"GET /api/v1/settings":  false, "PUT /api/v1/settings": false,
		"GET /api/v1/ports": false, "GET /api/v1/health-checks": false,
		"GET /api/v1/audit": false, "GET /api/v1/traffic/history": false,
		"GET /api/v1/traffic/export.csv": false, "GET /api/v1/host/history": false,
		"POST /api/v1/backups": false, "GET /api/v1/backups": false,
		"GET /api/v1/backups/:name/download": false,
		"POST /api/v1/backups/:name/restore": false,
		"DELETE /api/v1/backups/:name":       false,
		"GET /ws/monitoring":                 false, "GET /ws/logs": false,
	}
	for _, route := range r.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("missing route %s", key)
		}
	}
}
