package handlers

import (
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/middleware"
	"mtproxy/internal/services"
)

func (h *Handlers) CreateBackup(c *gin.Context) {
	settings := h.settings(c.Request.Context())
	if settings.BackupEncrypt && h.Cfg.PanelEncKey == "" {
		badRequest(c, "backup encryption is enabled but PANEL_ENC_KEY is not set on the server")
		return
	}
	info, err := h.Backups.Create(c.Request.Context(), "backup", settings.BackupEncrypt)
	if err != nil {
		h.audit(c, "backup.create", "", "fail")
		errJSON(c, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	h.audit(c, "backup.create", info.Name, "ok")
	c.JSON(http.StatusCreated, gin.H{
		"ok": true, "name": info.Name, "size": info.Size,
		"sha256": info.SHA256, "encrypted": info.Encrypted,
	})
}

func (h *Handlers) ListBackups(c *gin.Context) {
	list, err := h.Backups.List()
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	if list == nil {
		list = []services.BackupInfo{}
	}
	c.JSON(http.StatusOK, gin.H{"backups": list})
}

func (h *Handlers) DownloadBackup(c *gin.Context) {
	name := c.Param("name")
	path, err := h.Backups.Path(name)
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	if _, err := os.Stat(path); err != nil {
		errJSON(c, http.StatusNotFound, "not_found", "backup not found")
		return
	}
	h.audit(c, "backup.download", name, "ok")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.File(path)
}

func (h *Handlers) RestoreBackup(c *gin.Context) {
	h.withMutationLock(c, func() { h.restoreBackup(c) })
}

func (h *Handlers) restoreBackup(c *gin.Context) {
	name := c.Param("name")
	ctx := c.Request.Context()
	detail, err := h.Backups.Restore(ctx, name)
	if err != nil {
		h.audit(c, "backup.restore", name, "fail")
		errJSON(c, http.StatusBadRequest, "restore_failed", err.Error())
		return
	}
	// Admins/passwords were replaced wholesale: every existing session is
	// revoked (including the caller's) so a pre-restore session cannot ride
	// into a restored account. The admin logs in again with restored creds.
	_ = h.Sessions.RevokeAll(ctx)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookie, "", -1, "/", "", h.Cfg.CookieSecure, true)
	// Node credentials are not in backups; re-arm the local agent's .env
	// registration token and endpoint so it can re-register without a
	// panel restart. Remote agents need a fresh token from the Nodes page.
	if local, err := h.DB.LocalNode(ctx); err == nil {
		settings := h.settings(ctx)
		local.PublicIP = settings.ServerIP
		local.PublicDomain = settings.PublicDomain
		local.Enabled = settings.MasterAsProxyNode
		local.Maintenance = !settings.MasterAsProxyNode
		_ = h.DB.UpdateNode(ctx, local)
		if h.Cfg.LocalNodeToken != "" {
			_ = h.DB.SetRegistrationToken(ctx, local.ID, h.Cfg.LocalNodeToken, 365*24*time.Hour)
		}
	}
	// Restored subscriptions/settings may differ: reconcile containers.
	apply := h.applyNodes(ctx)
	h.audit(c, "backup.restore", name, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true, "detail": detail, "apply": apply,
		"message": "restore complete; all sessions were revoked, please log in again"})
}

func (h *Handlers) DeleteBackup(c *gin.Context) {
	name := c.Param("name")
	if err := h.Backups.Delete(name); err != nil {
		if os.IsNotExist(err) {
			errJSON(c, http.StatusNotFound, "not_found", "backup not found")
			return
		}
		badRequest(c, err.Error())
		return
	}
	h.audit(c, "backup.delete", name, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
