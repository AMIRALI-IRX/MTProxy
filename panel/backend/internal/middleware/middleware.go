package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/config"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

const (
	CtxUser       = "auth_user"
	CtxCSRF       = "auth_csrf"
	CtxViaToken   = "auth_via_token"
	SessionCookie = "mtproxy_session"
)

func Error(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if c.Request.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

// RateLimiter is a fixed-window per-IP limiter (in-memory; the panel is a
// single process, and login lockout itself is persisted in PostgreSQL).
type RateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	hits      map[string][]time.Time
	lastSweep time.Time
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, hits: map[string][]time.Time{}}
}

func (r *RateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		if path == "" {
			// Unmatched routes share one bucket per IP; keying by the raw
			// URL would let random paths grow the map without bound.
			path = "unmatched"
		}
		key := c.ClientIP() + "|" + path
		now := time.Now()
		r.mu.Lock()
		cutoff := now.Add(-r.window)
		// Periodically drop keys whose window has fully expired so the
		// map cannot grow forever with one-off client IPs.
		if now.Sub(r.lastSweep) >= r.window {
			r.lastSweep = now
			for k, ts := range r.hits {
				alive := false
				for _, t := range ts {
					if t.After(cutoff) {
						alive = true
						break
					}
				}
				if !alive {
					delete(r.hits, k)
				}
			}
		}
		kept := r.hits[key][:0]
		for _, t := range r.hits[key] {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		if len(kept) >= r.limit {
			r.hits[key] = kept
			r.mu.Unlock()
			Error(c, http.StatusTooManyRequests, "rate_limited", "too many requests, slow down")
			return
		}
		r.hits[key] = append(kept, now)
		r.mu.Unlock()
		c.Next()
	}
}

type Authenticator struct {
	Cfg      *config.Config
	DB       *repositories.DB
	Sessions services.SessionStore
}

// ResolveUser loads the current account (env super admin is virtual, not in DB).
func (a *Authenticator) ResolveUser(ctx context.Context, username string) (*models.Admin, error) {
	if a.Cfg.EnvAdminEnabled() && strings.EqualFold(username, a.Cfg.PanelUsername) {
		return &models.Admin{
			Username: a.Cfg.PanelUsername, Role: "super_admin",
			Permissions: utils.RolePreset("super_admin"), QuotaGB: 0, EnvManaged: true,
		}, nil
	}
	admin, err := a.DB.GetAdmin(ctx, username)
	if err != nil {
		return nil, err
	}
	if admin.Disabled {
		return nil, repositories.ErrNotFound
	}
	admin.Permissions = utils.EffectivePermissions(admin.Role, admin.Permissions)
	return admin, nil
}

// Auth accepts either a Bearer API token (no CSRF) or the session cookie.
func (a *Authenticator) Auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if authz := c.GetHeader("Authorization"); len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			token := strings.TrimSpace(authz[7:])
			sum := sha256.Sum256([]byte(token))
			rec, err := a.DB.GetTokenByHash(ctx, hex.EncodeToString(sum[:]))
			if err != nil || rec.Revoked {
				Error(c, http.StatusUnauthorized, "invalid_token", "invalid or revoked API token")
				return
			}
			user, err := a.ResolveUser(ctx, rec.Username)
			if err != nil {
				Error(c, http.StatusUnauthorized, "invalid_token", "token owner no longer exists or is disabled")
				return
			}
			a.DB.TouchToken(ctx, rec.ID)
			c.Set(CtxUser, user)
			c.Set(CtxViaToken, true)
			c.Next()
			return
		}

		token, err := c.Cookie(SessionCookie)
		if err != nil || token == "" {
			Error(c, http.StatusUnauthorized, "unauthorized", "login required")
			return
		}
		sess, err := a.Sessions.Get(ctx, token)
		if err != nil {
			Error(c, http.StatusUnauthorized, "session_expired", "session expired, login again")
			return
		}
		user, err := a.ResolveUser(ctx, sess.Username)
		if err != nil {
			Error(c, http.StatusUnauthorized, "unauthorized", "account disabled or removed")
			return
		}
		c.Set(CtxUser, user)
		c.Set(CtxCSRF, sess.CSRF)
		c.Set(CtxViaToken, false)
		c.Next()
	}
}

// CSRF requires X-CSRF-Token on mutating cookie-authenticated requests.
// Bearer-token requests are exempt (no ambient cookie authority).
func CSRF() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool(CtxViaToken) {
			c.Next()
			return
		}
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		want := c.GetString(CtxCSRF)
		got := c.GetHeader("X-CSRF-Token")
		if want == "" || !utils.ConstantTimeEqual(got, want) {
			Error(c, http.StatusForbidden, "csrf_failed", "missing or invalid X-CSRF-Token header")
			return
		}
		c.Next()
	}
}

// RequireSession blocks Bearer API tokens from sensitive account actions
// (password/username change, token management): a leaked token must not be
// able to take over or perpetuate the account.
func RequireSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool(CtxViaToken) {
			Error(c, http.StatusForbidden, "session_required", "this action requires a browser session, not an API token")
			return
		}
		c.Next()
	}
}

// BodyLimit caps request bodies (SSH install carries a private key, hence 1MB).
func BodyLimit(max int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		}
		c.Next()
	}
}

// RequirePermission enforces one of the 9 permissions server-side.
func RequirePermission(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := CurrentUser(c)
		if user == nil {
			Error(c, http.StatusUnauthorized, "unauthorized", "login required")
			return
		}
		if !utils.Has(user.Permissions, perm) {
			Error(c, http.StatusForbidden, "forbidden", "missing permission: "+perm)
			return
		}
		c.Next()
	}
}

func CurrentUser(c *gin.Context) *models.Admin {
	if v, ok := c.Get(CtxUser); ok {
		if u, ok := v.(*models.Admin); ok {
			return u
		}
	}
	return nil
}
