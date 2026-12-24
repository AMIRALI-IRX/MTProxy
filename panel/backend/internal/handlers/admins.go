package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/middleware"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/utils"
)

func (h *Handlers) withUsage(c *gin.Context, a *models.Admin) *models.Admin {
	used, count, err := h.DB.QuotaUsage(c.Request.Context(), a.Username)
	if err == nil {
		a.QuotaUsedGB = used
		a.ProxyCount = count
	}
	return publicUser(a)
}

func (h *Handlers) ListAdmins(c *gin.Context) {
	ctx := c.Request.Context()
	admins, err := h.DB.ListAdmins(ctx)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	out := []*models.Admin{}
	if h.Cfg.EnvAdminEnabled() {
		envAdmin, _ := h.Auth.ResolveUser(ctx, h.Cfg.PanelUsername)
		out = append(out, h.withUsage(c, envAdmin))
	}
	for i := range admins {
		admins[i].Permissions = utils.EffectivePermissions(admins[i].Role, admins[i].Permissions)
		out = append(out, h.withUsage(c, &admins[i]))
	}
	c.JSON(http.StatusOK, gin.H{"admins": out})
}

type createAdminRequest struct {
	Username    string    `json:"username"`
	Password    string    `json:"password"`
	Role        string    `json:"role"`
	QuotaGB     float64   `json:"quota_gb"`
	Permissions *[]string `json:"permissions"`
}

func (h *Handlers) CreateAdmin(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	var req createAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !utils.ValidUsername(req.Username) {
		badRequest(c, "username must be 3-64 chars: letters, digits, _ . -")
		return
	}
	if h.Cfg.EnvAdminEnabled() && strings.EqualFold(req.Username, h.Cfg.PanelUsername) {
		errJSON(c, http.StatusConflict, "username_taken", "username is reserved by the env-managed super admin")
		return
	}
	if !utils.ValidPassword(req.Password) {
		badRequest(c, "password must be at least 8 characters")
		return
	}
	if req.Role == "" {
		req.Role = "read_only"
	}
	if !utils.ValidRole(req.Role) {
		badRequest(c, "invalid role")
		return
	}
	if req.Role == "super_admin" && actor.Role != "super_admin" {
		errJSON(c, http.StatusForbidden, "forbidden", "only a super admin can create a super admin")
		return
	}
	if req.QuotaGB < 0 || req.QuotaGB > 1e7 {
		badRequest(c, "quota_gb out of range (0 = unlimited)")
		return
	}
	perms := utils.RolePreset(req.Role)
	if req.Permissions != nil {
		normalized, ok := utils.NormalizePermissions(*req.Permissions)
		if !ok {
			badRequest(c, "unknown permission in list")
			return
		}
		perms = normalized
	}
	if !utils.WithinCeiling(actor.Role, actor.Permissions, perms) {
		errJSON(c, http.StatusForbidden, "permission_ceiling", "you cannot grant permissions you do not hold")
		return
	}
	hash, err := utils.HashPassword(req.Password)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "hash_failed", err.Error())
		return
	}
	admin := &models.Admin{
		Username: req.Username, PwHash: hash, Role: req.Role,
		Permissions: utils.StoredPermissions(perms), QuotaGB: req.QuotaGB,
	}
	if err := h.DB.CreateAdmin(c.Request.Context(), admin); err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			errJSON(c, http.StatusConflict, "username_taken", "username already exists")
			return
		}
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	h.audit(c, "admin.create", admin.Username, "ok")
	c.JSON(http.StatusCreated, gin.H{"admin": h.withUsage(c, admin)})
}

type updateAdminRequest struct {
	Role        *string   `json:"role"`
	Password    *string   `json:"password"`
	QuotaGB     *float64  `json:"quota_gb"`
	Permissions *[]string `json:"permissions"`
	Disabled    *bool     `json:"disabled"`
}

func (h *Handlers) isEnvAdmin(username string) bool {
	return h.Cfg.EnvAdminEnabled() && strings.EqualFold(username, h.Cfg.PanelUsername)
}

// lastSuperAdminGuard blocks demoting/disabling/deleting the final super admin
// (the env-managed one counts, when configured).
func (h *Handlers) lastSuperAdminGuard(c *gin.Context, target *models.Admin) bool {
	if target.Role != "super_admin" || target.Disabled {
		return false
	}
	count, err := h.DB.CountSuperAdmins(c.Request.Context())
	if err != nil {
		return false
	}
	if h.Cfg.EnvAdminEnabled() {
		count++
	}
	return count <= 1
}

func (h *Handlers) UpdateAdmin(c *gin.Context) {
	// Serialized so two super admins cannot demote/disable each other past
	// the last-super-admin guard concurrently.
	h.withMutationLock(c, func() { h.updateAdmin(c) })
}

func (h *Handlers) updateAdmin(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	username := c.Param("username")
	if !utils.Has(actor.Permissions, "admins.manage") {
		errJSON(c, http.StatusForbidden, "forbidden", "missing permission: admins.manage")
		return
	}
	if h.isEnvAdmin(username) {
		badRequest(c, "env-managed super admin is configured via PANEL_USERNAME/PANEL_PASSWORD and cannot be edited here")
		return
	}
	ctx := c.Request.Context()
	target, err := h.DB.GetAdmin(ctx, username)
	if errors.Is(err, repositories.ErrNotFound) {
		errJSON(c, http.StatusNotFound, "not_found", "admin not found")
		return
	} else if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if target.Role == "super_admin" && actor.Role != "super_admin" {
		errJSON(c, http.StatusForbidden, "forbidden", "only a super admin can edit a super admin")
		return
	}
	var req updateAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	self := strings.EqualFold(actor.Username, target.Username)

	if req.Role != nil {
		if !utils.ValidRole(*req.Role) {
			badRequest(c, "invalid role")
			return
		}
		if *req.Role == "super_admin" && actor.Role != "super_admin" {
			errJSON(c, http.StatusForbidden, "forbidden", "only a super admin can grant super_admin")
			return
		}
		if self && *req.Role != target.Role {
			badRequest(c, "you cannot change your own role")
			return
		}
		if target.Role == "super_admin" && *req.Role != "super_admin" && h.lastSuperAdminGuard(c, target) {
			errJSON(c, http.StatusConflict, "last_super_admin", "cannot demote the last super admin")
			return
		}
		target.Role = *req.Role
		if req.Permissions == nil {
			target.Permissions = utils.RolePreset(target.Role)
		}
	}
	if req.Permissions != nil {
		normalized, ok := utils.NormalizePermissions(*req.Permissions)
		if !ok {
			badRequest(c, "unknown permission in list")
			return
		}
		if !utils.WithinCeiling(actor.Role, actor.Permissions, normalized) {
			errJSON(c, http.StatusForbidden, "permission_ceiling", "you cannot grant permissions you do not hold")
			return
		}
		target.Permissions = utils.StoredPermissions(normalized)
	}
	if req.QuotaGB != nil {
		if *req.QuotaGB < 0 || *req.QuotaGB > 1e7 {
			badRequest(c, "quota_gb out of range (0 = unlimited)")
			return
		}
		if self && actor.Role != "super_admin" && *req.QuotaGB != target.QuotaGB {
			// Otherwise an admins.manage holder could raise their own
			// allocation budget to unlimited.
			errJSON(c, http.StatusForbidden, "forbidden", "you cannot change your own quota")
			return
		}
		target.QuotaGB = *req.QuotaGB
	}
	passwordReset := false
	if req.Password != nil && *req.Password != "" {
		if !self && actor.Role != "super_admin" &&
			!utils.WithinCeiling(actor.Role, actor.Permissions,
				utils.EffectivePermissions(target.Role, target.Permissions)) {
			// Resetting a more-privileged admin's password and logging in
			// as them would bypass the permission ceiling entirely.
			errJSON(c, http.StatusForbidden, "permission_ceiling",
				"you cannot reset the password of an admin who holds permissions you do not")
			return
		}
		if !utils.ValidPassword(*req.Password) {
			badRequest(c, "password must be at least 8 characters")
			return
		}
		hash, err := utils.HashPassword(*req.Password)
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "hash_failed", err.Error())
			return
		}
		target.PwHash = hash
		passwordReset = true
	}
	if req.Disabled != nil {
		if self && *req.Disabled {
			badRequest(c, "you cannot disable your own account")
			return
		}
		if *req.Disabled && h.lastSuperAdminGuard(c, target) {
			errJSON(c, http.StatusConflict, "last_super_admin", "cannot disable the last super admin")
			return
		}
		target.Disabled = *req.Disabled
	}
	if err := h.DB.UpdateAdmin(ctx, target); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if passwordReset && self {
		h.refreshSession(c, target.Username)
	} else if target.Disabled || passwordReset {
		_ = h.Sessions.RevokeUser(ctx, target.Username) // live sessions die
	}
	if passwordReset && !self {
		_ = h.DB.DeleteTokensForUser(ctx, target.Username)
	}
	h.audit(c, "admin.update", target.Username, "ok")
	target.Permissions = utils.EffectivePermissions(target.Role, target.Permissions)
	c.JSON(http.StatusOK, gin.H{"admin": h.withUsage(c, target)})
}

func (h *Handlers) DeleteAdmin(c *gin.Context) {
	h.withMutationLock(c, func() { h.deleteAdmin(c) })
}

func (h *Handlers) deleteAdmin(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	username := c.Param("username")
	if strings.EqualFold(actor.Username, username) {
		badRequest(c, "you cannot delete your own account via the admins API")
		return
	}
	if h.isEnvAdmin(username) {
		badRequest(c, "env-managed super admin cannot be deleted here")
		return
	}
	ctx := c.Request.Context()
	target, err := h.DB.GetAdmin(ctx, username)
	if errors.Is(err, repositories.ErrNotFound) {
		errJSON(c, http.StatusNotFound, "not_found", "admin not found")
		return
	} else if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if target.Role == "super_admin" && actor.Role != "super_admin" {
		errJSON(c, http.StatusForbidden, "forbidden", "only a super admin can delete a super admin")
		return
	}
	if h.lastSuperAdminGuard(c, target) {
		errJSON(c, http.StatusConflict, "last_super_admin", "cannot delete the last super admin")
		return
	}
	if err := h.DB.DeleteAdminAndTokens(ctx, username); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	_ = h.Sessions.RevokeUser(ctx, username)
	h.audit(c, "admin.delete", username, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) RevokeSessions(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	username := c.Param("username")
	if username == "me" {
		username = actor.Username
	} else if !utils.Has(actor.Permissions, "admins.manage") &&
		!strings.EqualFold(actor.Username, username) {
		errJSON(c, http.StatusForbidden, "forbidden", "missing permission: admins.manage")
		return
	}
	if err := h.Sessions.RevokeUser(c.Request.Context(), username); err != nil {
		errJSON(c, http.StatusInternalServerError, "session_failed", err.Error())
		return
	}
	h.audit(c, "admin.revoke_sessions", username, "ok")
	// If we just revoked our own sessions, clear the cookie too.
	if strings.EqualFold(actor.Username, username) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(middleware.SessionCookie, "", -1, "/", "", h.Cfg.CookieSecure, true)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- My account ---

func (h *Handlers) requireMe(c *gin.Context) (*models.Admin, bool) {
	if c.Param("username") != "me" {
		errJSON(c, http.StatusNotFound, "not_found", "not found")
		return nil, false
	}
	return middleware.CurrentUser(c), true
}

// refreshSession revokes all sessions for username and issues a fresh one for
// the current client (used after credential changes).
func (h *Handlers) refreshSession(c *gin.Context, username string) string {
	ctx := c.Request.Context()
	_ = h.Sessions.RevokeUser(ctx, username)
	token, sess, err := h.Sessions.Create(ctx, username)
	if err != nil {
		return ""
	}
	h.setSessionCookie(c, token)
	return sess.CSRF
}

func (h *Handlers) ChangeMyUsername(c *gin.Context) {
	actor, ok := h.requireMe(c)
	if !ok {
		return
	}
	if actor.EnvManaged {
		badRequest(c, "env-managed super admin username is set via PANEL_USERNAME")
		return
	}
	var req struct {
		Username        string `json:"username"`
		CurrentPassword string `json:"current_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !utils.ValidUsername(req.Username) {
		badRequest(c, "username must be 3-64 chars: letters, digits, _ . -")
		return
	}
	if h.isEnvAdmin(req.Username) {
		errJSON(c, http.StatusConflict, "username_taken", "username is reserved")
		return
	}
	ctx := c.Request.Context()
	me, err := h.DB.GetAdmin(ctx, actor.Username)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !utils.VerifyPassword(req.CurrentPassword, me.PwHash) {
		errJSON(c, http.StatusUnauthorized, "invalid_credentials", "current password is incorrect")
		return
	}
	if existing, err := h.DB.GetAdmin(ctx, req.Username); err == nil && existing.ID != me.ID {
		errJSON(c, http.StatusConflict, "username_taken", "username already exists")
		return
	}
	old := me.Username
	// Sessions are keyed by username: revoking only the new name would leave
	// old-name sessions alive (and resurrectable if the name is reused).
	_ = h.Sessions.RevokeUser(ctx, old)
	me.Username = req.Username
	if err := h.DB.UpdateAdmin(ctx, me); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Keep ownership references pointing at the renamed account.
	_, _ = h.DB.Pool.Exec(ctx, `UPDATE api_tokens SET username=$2 WHERE lower(username)=lower($1)`, old, req.Username)
	_, _ = h.DB.Pool.Exec(ctx, `UPDATE subscriptions SET created_by=$2 WHERE lower(created_by)=lower($1)`, old, req.Username)
	csrf := h.refreshSession(c, req.Username)
	h.DB.Audit(ctx, req.Username, "account.username", old, "ok", c.ClientIP())
	me.Permissions = utils.EffectivePermissions(me.Role, me.Permissions)
	c.JSON(http.StatusOK, gin.H{"ok": true, "user": publicUser(me), "csrf_token": csrf})
}

func (h *Handlers) ChangeMyPassword(c *gin.Context) {
	actor, ok := h.requireMe(c)
	if !ok {
		return
	}
	if actor.EnvManaged {
		badRequest(c, "env-managed super admin password is set via PANEL_PASSWORD")
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if !utils.ValidPassword(req.NewPassword) {
		badRequest(c, "new password must be at least 8 characters")
		return
	}
	ctx := c.Request.Context()
	me, err := h.DB.GetAdmin(ctx, actor.Username)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !utils.VerifyPassword(req.CurrentPassword, me.PwHash) {
		errJSON(c, http.StatusUnauthorized, "invalid_credentials", "current password is incorrect")
		return
	}
	hash, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "hash_failed", err.Error())
		return
	}
	me.PwHash = hash
	if err := h.DB.UpdateAdmin(ctx, me); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	csrf := h.refreshSession(c, me.Username)
	h.audit(c, "account.password", me.Username, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true, "csrf_token": csrf})
}

// --- Personal API tokens ---

func (h *Handlers) ListTokens(c *gin.Context) {
	actor, ok := h.requireMe(c)
	if !ok {
		return
	}
	tokens, err := h.DB.ListTokens(c.Request.Context(), actor.Username)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if tokens == nil {
		tokens = []models.APIToken{}
	}
	c.JSON(http.StatusOK, gin.H{"tokens": tokens})
}

func (h *Handlers) CreateToken(c *gin.Context) {
	actor, ok := h.requireMe(c)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = c.ShouldBindJSON(&req)
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) > 64 {
		badRequest(c, "token name too long (max 64)")
		return
	}
	ctx := c.Request.Context()
	if existing, err := h.DB.ListTokens(ctx, actor.Username); err == nil {
		active := 0
		for _, t := range existing {
			if !t.Revoked {
				active++
			}
		}
		if active >= 20 {
			badRequest(c, "too many active API tokens (max 20); revoke one first")
			return
		}
	}
	random, err := utils.RandomHex(32)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
		return
	}
	token := "mtp_" + random
	sum := sha256.Sum256([]byte(token))
	rec, err := h.DB.CreateToken(ctx, actor.Username, req.Name, hex.EncodeToString(sum[:]))
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	h.audit(c, "account.token.create", req.Name, "ok")
	// Plaintext token is shown exactly once; only its SHA-256 is stored.
	c.JSON(http.StatusCreated, gin.H{"token": token, "id": rec.ID, "name": rec.Name})
}

func (h *Handlers) DeleteToken(c *gin.Context) {
	actor, ok := h.requireMe(c)
	if !ok {
		return
	}
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	if err := h.DB.RevokeToken(c.Request.Context(), actor.Username, id); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			errJSON(c, http.StatusNotFound, "not_found", "token not found")
			return
		}
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	h.audit(c, "account.token.revoke", "", "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
