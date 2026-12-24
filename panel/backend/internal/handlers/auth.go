package handlers

import (
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/middleware"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/utils"
)

// dummyHash lets unknown-username logins pay the same Argon2 cost as real
// ones, so response timing does not reveal which usernames exist.
var (
	dummyHashOnce sync.Once
	dummyHash     string
)

func burnPasswordTime(password string) {
	dummyHashOnce.Do(func() {
		dummyHash, _ = utils.HashPassword("dummy-password-for-timing")
	})
	if dummyHash != "" {
		_ = utils.VerifyPassword(password, dummyHash)
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func publicUser(u *models.Admin) *models.Admin {
	cp := *u
	cp.PwHash = ""
	if cp.Permissions == nil {
		cp.Permissions = []string{}
	}
	return &cp
}

func (h *Handlers) setSessionCookie(c *gin.Context, token string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookie, token, int(h.Cfg.SessionTTL.Seconds()),
		"/", "", h.Cfg.CookieSecure, true)
}

func (h *Handlers) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Username == "" || req.Password == "" {
		badRequest(c, "username and password are required")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) > 64 || len(req.Password) > 256 {
		// Reject before lockout/audit writes so junk input cannot bloat them.
		errJSON(c, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	ctx := c.Request.Context()
	ip := c.ClientIP()

	// Lockout: 5 fails / 15 min per username+IP, persisted in PostgreSQL.
	if fails, err := h.DB.LoginFailCount(ctx, req.Username, ip); err == nil && fails >= repositories.LockoutThreshold {
		h.DB.Audit(ctx, req.Username, "auth.login", "", "locked", ip)
		errJSON(c, http.StatusTooManyRequests, "locked_out",
			"too many failed logins; try again in 15 minutes")
		return
	}

	var user *models.Admin
	authenticated := false
	if h.Cfg.EnvAdminEnabled() && strings.EqualFold(req.Username, h.Cfg.PanelUsername) {
		if utils.ConstantTimeEqual(req.Password, h.Cfg.PanelPassword) {
			user, _ = h.Auth.ResolveUser(ctx, req.Username)
			authenticated = user != nil
		} else {
			burnPasswordTime(req.Password)
		}
	} else {
		admin, err := h.DB.GetAdmin(ctx, req.Username)
		if err == nil && !admin.Disabled && utils.VerifyPassword(req.Password, admin.PwHash) {
			admin.Permissions = utils.EffectivePermissions(admin.Role, admin.Permissions)
			user = admin
			authenticated = true
		} else if err != nil {
			burnPasswordTime(req.Password)
		}
	}

	if !authenticated {
		h.DB.RecordLoginFail(ctx, req.Username, ip)
		h.DB.Audit(ctx, req.Username, "auth.login", "", "fail", ip)
		errJSON(c, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}

	h.DB.ClearLoginFails(ctx, req.Username, ip)
	h.DB.TouchLastLogin(ctx, user.Username)
	token, sess, err := h.Sessions.Create(ctx, user.Username)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "session_failed", "could not create session: "+err.Error())
		return
	}
	h.setSessionCookie(c, token)
	h.DB.Audit(ctx, user.Username, "auth.login", "", "ok", ip)
	c.JSON(http.StatusOK, gin.H{"user": publicUser(user), "csrf_token": sess.CSRF})
}

func (h *Handlers) Logout(c *gin.Context) {
	if token, err := c.Cookie(middleware.SessionCookie); err == nil && token != "" {
		_ = h.Sessions.Delete(c.Request.Context(), token)
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookie, "", -1, "/", "", h.Cfg.CookieSecure, true)
	h.audit(c, "auth.logout", "", "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) Me(c *gin.Context) {
	user := middleware.CurrentUser(c)
	c.JSON(http.StatusOK, gin.H{
		"user":       publicUser(user),
		"csrf_token": c.GetString(middleware.CtxCSRF),
	})
}
