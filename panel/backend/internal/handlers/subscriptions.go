package handlers

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/middleware"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

const maxSecretsPerPort = 16 // official MTProxy image limit

type subscriptionRequest struct {
	Name        string  `json:"name"`
	Days        *int    `json:"days"`
	Note        string  `json:"note"`
	PortName    string  `json:"port_name"`
	VolumeGB    float64 `json:"volume_gb"`
	Users       int     `json:"users"`
	IPLimit     int     `json:"ip_limit"`
	Coefficient float64 `json:"coefficient"`
	Active      *bool   `json:"active"`
	Port        int     `json:"port"`
	// Explicit node choice is mandatory on create: either NodeID names the
	// chosen node or AutoSelect is explicitly true. No silent default.
	NodeID     *int64 `json:"node_id"`
	AutoSelect bool   `json:"auto_select"`
}

func (r *subscriptionRequest) normalize(defaultPort int) string {
	r.Name = strings.TrimSpace(r.Name)
	// The proxy title is optional: an empty title gets an auto-generated
	// one on create and keeps the existing title on update.
	if len([]rune(r.Name)) > 128 {
		return "title too long (max 128 chars)"
	}
	if math.IsNaN(r.VolumeGB) || math.IsInf(r.VolumeGB, 0) ||
		math.IsNaN(r.Coefficient) || math.IsInf(r.Coefficient, 0) {
		return "volume_gb/coefficient must be finite numbers"
	}
	if len(r.Note) > 1000 {
		return "note too long (max 1000)"
	}
	if len(r.PortName) > 64 {
		return "port_name too long (max 64)"
	}
	if r.Users == 0 {
		r.Users = 1
	}
	if r.Users < 1 || r.Users > maxSecretsPerPort {
		return fmt.Sprintf("users must be 1-%d", maxSecretsPerPort)
	}
	if r.VolumeGB < 0 || r.VolumeGB > 1e7 {
		return "volume_gb out of range (0 = unlimited plan)"
	}
	if r.IPLimit < 0 || r.IPLimit > 100000 {
		return "ip_limit out of range (0 = unlimited)"
	}
	if r.Coefficient == 0 {
		r.Coefficient = 1
	}
	if r.Coefficient < 0 || r.Coefficient > 1000 {
		return "coefficient out of range"
	}
	if r.Port == 0 {
		r.Port = defaultPort
	}
	if !utils.ValidProxyPort(r.Port) {
		return "port must be 443 or 1024-65535"
	}
	if r.Days != nil && (*r.Days < 0 || *r.Days > 36500) {
		return "days out of range"
	}
	return ""
}

func (r *subscriptionRequest) active() bool { return r.Active == nil || *r.Active }

// defaultProxyTitle builds the auto title used when the operator leaves the
// title field empty on create, e.g. "پروکسی 443-a1b2c3".
func defaultProxyTitle(port int, groupID string) string {
	short := groupID
	if len(short) > 6 {
		short = short[:6]
	}
	return fmt.Sprintf("پروکسی %d-%s", port, short)
}

// portConflict checks whether a host listener already occupies the port.
// Ports already used by our subscriptions are ours (docker container), and a
// permission error (privileged port as non-root) cannot prove a conflict.
func (h *Handlers) portConflict(c *gin.Context, nodeID int64, port int) bool {
	used, err := h.DB.PortsInUseOnNode(c.Request.Context(), nodeID)
	if err == nil && used[port] {
		return false
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		if strings.Contains(err.Error(), "permission denied") {
			return false
		}
		return true
	}
	_ = ln.Close()
	return false
}

// checkQuotaAndCapacity enforces the quota owner's allocation budget and
// the 16-secrets-per-port limit. On create the owner is the actor; on edit
// it is the group's creator (usage is attributed to created_by, so charging
// the editor would both block legitimate edits and let a creator's budget
// be bypassed by having someone else enlarge their proxies).
// excludeGroup/excludeID identify the group being edited ("" / 0 on create).
func (h *Handlers) checkQuotaAndCapacity(c *gin.Context, req *subscriptionRequest, nodeID int64, excludeGroup string, excludeID int64, oldGroupVolume float64, quotaUsername string, quotaGB float64) bool {
	ctx := c.Request.Context()
	if quotaGB > 0 {
		used, _, err := h.DB.QuotaUsage(ctx, quotaUsername)
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return false
		}
		used -= oldGroupVolume
		if used < 0 {
			used = 0
		}
		if !utils.CanAllocate(quotaGB, used, req.VolumeGB*float64(req.Users)) {
			if req.VolumeGB <= 0 {
				errJSON(c, http.StatusForbidden, "quota_exceeded",
					"unlimited-volume plan is not allowed on a finite quota")
			} else {
				errJSON(c, http.StatusForbidden, "quota_exceeded",
					fmt.Sprintf("quota exceeded: %.2f GB used of %.2f GB budget", used, quotaGB))
			}
			return false
		}
	}
	if req.active() {
		count, err := h.DB.ActiveSecretCountOnNodePort(ctx, nodeID, req.Port, excludeGroup, excludeID)
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return false
		}
		if count+req.Users > maxSecretsPerPort {
			errJSON(c, http.StatusConflict, "secret_limit",
				fmt.Sprintf("port %d on the selected node already has %d active secrets; official MTProxy allows max %d per instance",
					req.Port, count, maxSecretsPerPort))
			return false
		}
	}
	return true
}

func (h *Handlers) ListSubscriptions(c *gin.Context) {
	subs, err := h.DB.ListSubscriptions(c.Request.Context())
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscriptions": h.decorateAll(c.Request.Context(), subs, h.settings(c.Request.Context()))})
}

func (h *Handlers) CreateSubscription(c *gin.Context) {
	h.withMutationLock(c, func() { h.createSubscription(c) })
}

func (h *Handlers) createSubscription(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	var req subscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if msg := req.normalize(h.Cfg.MTProxyPort); msg != "" {
		badRequest(c, msg)
		return
	}
	ctx := c.Request.Context()
	node, reason := h.resolveNodeSelection(ctx, req.NodeID, req.AutoSelect, 1, 0)
	if reason != "" {
		errJSON(c, http.StatusConflict, "node_unavailable", reason)
		return
	}
	if node.IsLocal && h.portConflict(c, node.ID, req.Port) {
		errJSON(c, http.StatusConflict, "port_conflict",
			fmt.Sprintf("port %d is already in use on this host", req.Port))
		return
	}
	if !h.checkQuotaAndCapacity(c, &req, node.ID, "", 0, 0, actor.Username, actor.QuotaGB) {
		return
	}
	groupID, err := utils.NewGroupID()
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
		return
	}
	if req.Name == "" {
		req.Name = defaultProxyTitle(req.Port, groupID)
	}
	status := "active"
	if !req.active() {
		status = "suspended"
	}
	var expires *time.Time
	if req.Days != nil && *req.Days > 0 {
		t := time.Now().UTC().AddDate(0, 0, *req.Days)
		expires = &t
	}
	toCreate := []models.Subscription{}
	for i := 0; i < req.Users; i++ {
		secret, err := utils.NewSecret()
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
			return
		}
		toCreate = append(toCreate, models.Subscription{
			Name: req.Name, Secret: secret, ExpiresAt: expires, Status: status,
			Note: req.Note, PortName: req.PortName, VolumeGB: req.VolumeGB,
			UserCount: req.Users, IPLimit: req.IPLimit, Coefficient: req.Coefficient,
			GroupID: groupID, Port: req.Port, CreatedBy: actor.Username,
			NodeID: node.ID, DeploymentStatus: "pending",
		})
	}
	created, err := h.DB.InsertSubscriptions(ctx, toCreate)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	apply := h.applyNodes(ctx, node.ID)
	h.DB.NodeActivity(ctx, node.ID, actor.Username, "proxy.create", req.Name)
	h.audit(c, "subscription.create", req.Name, "ok")
	settings := h.settings(ctx)
	decorated := h.decorateAll(ctx, created, settings)
	c.JSON(http.StatusCreated, gin.H{
		"subscription":  decorated[0],
		"subscriptions": decorated,
		"apply":         apply,
	})
}

func (h *Handlers) UpdateSubscription(c *gin.Context) {
	h.withMutationLock(c, func() { h.updateSubscription(c) })
}

func (h *Handlers) updateSubscription(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var req subscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	if msg := req.normalize(h.Cfg.MTProxyPort); msg != "" {
		badRequest(c, msg)
		return
	}
	ctx := c.Request.Context()
	sub, err := h.DB.GetSubscription(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) {
		errJSON(c, http.StatusNotFound, "not_found", "subscription not found")
		return
	} else if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	members, err := h.DB.GroupMembers(ctx, sub)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if req.Name == "" {
		req.Name = members[0].Name // empty title on edit keeps the current one
	}
	actor := middleware.CurrentUser(c)
	// Quota is charged to the group's creator; fall back to the actor when
	// the creator no longer exists (env admin has quota 0 = unlimited).
	quotaUsername, quotaGB := actor.Username, actor.QuotaGB
	oldGroupVolume := 0.0
	for _, m := range members {
		oldGroupVolume += m.VolumeGB
	}
	if creator, err := h.DB.GetAdmin(ctx, members[0].CreatedBy); err == nil {
		quotaUsername, quotaGB = creator.Username, creator.QuotaGB
	} else if !strings.EqualFold(members[0].CreatedBy, actor.Username) {
		quotaGB = 0
		oldGroupVolume = 0
	}
	node, _ := h.DB.GetNode(ctx, members[0].NodeID)
	if req.Port != members[0].Port && node != nil && node.IsLocal && h.portConflict(c, node.ID, req.Port) {
		errJSON(c, http.StatusConflict, "port_conflict",
			fmt.Sprintf("port %d is already in use on this host", req.Port))
		return
	}
	// Effective expiry/status: editing an expired proxy without extending
	// it must not resurrect it as active with a past expiry.
	var expires *time.Time
	if req.Days != nil {
		if *req.Days > 0 {
			t := time.Now().UTC().AddDate(0, 0, *req.Days)
			expires = &t
		}
	} else {
		expires = members[0].ExpiresAt
	}
	status := "active"
	if !req.active() {
		status = "suspended"
	} else if expires != nil && !expires.After(time.Now()) {
		status = "expired"
	}
	if status != "active" {
		inactive := false
		req.Active = &inactive // capacity check only counts deployed secrets
	}
	if !h.checkQuotaAndCapacity(c, &req, members[0].NodeID, sub.GroupID, sub.ID, oldGroupVolume, quotaUsername, quotaGB) {
		return
	}

	// Build the final member set first, then apply insert/update/delete in
	// one transaction (mint secrets when user count rises, revoke when it
	// falls) so a failure cannot leave a half-edited group.
	applyFields := func(m *models.Subscription) {
		m.Name = req.Name
		m.Note = req.Note
		m.PortName = req.PortName
		m.VolumeGB = req.VolumeGB
		m.UserCount = req.Users
		m.IPLimit = req.IPLimit
		m.Coefficient = req.Coefficient
		m.Port = req.Port
		m.Status = status
		m.ExpiresAt = expires
	}
	var toInsert, toUpdate []models.Subscription
	var deleteIDs []int64
	for i, m := range members {
		if i >= req.Users {
			deleteIDs = append(deleteIDs, m.ID)
			continue
		}
		applyFields(&m)
		toUpdate = append(toUpdate, m)
	}
	for len(toUpdate)+len(toInsert) < req.Users {
		secret, err := utils.NewSecret()
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
			return
		}
		clone := members[0]
		clone.ID = 0
		clone.Secret = secret
		applyFields(&clone)
		toInsert = append(toInsert, clone)
	}
	inserted, err := h.DB.ApplyGroupUpdate(ctx, toInsert, toUpdate, deleteIDs)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	members = append(toUpdate, inserted...)
	apply := h.applyNodes(ctx, members[0].NodeID)
	h.audit(c, "subscription.update", req.Name, "ok")
	c.JSON(http.StatusOK, gin.H{
		"subscriptions": h.decorateAll(ctx, members, h.settings(ctx)),
		"apply":         apply,
	})
}

// SubscriptionAction dispatches POST /subscriptions/{id}/{action} and
// POST /subscriptions/bulk (id segment == "bulk", body {ids, op}).
func (h *Handlers) SubscriptionAction(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	idParam := c.Param("id")
	action := c.Param("action")

	_ = idParam
	switch action {
	case "suspend", "reactivate", "renew", "delete":
		if !utils.Has(actor.Permissions, "proxies.manage") {
			errJSON(c, http.StatusForbidden, "forbidden", "missing permission: proxies.manage")
			return
		}
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		h.applyGroupOp(c, []int64{id}, action)
	case "test":
		if !utils.Has(actor.Permissions, "proxies.view") {
			errJSON(c, http.StatusForbidden, "forbidden", "missing permission: proxies.view")
			return
		}
		h.testSubscription(c)
	default:
		errJSON(c, http.StatusNotFound, "not_found", "unknown action")
	}
}

// SubscriptionBulk handles POST /subscriptions/bulk (routed via :id == "bulk").
func (h *Handlers) SubscriptionBulk(c *gin.Context) {
	if c.Param("id") != "bulk" {
		errJSON(c, http.StatusNotFound, "not_found", "not found")
		return
	}
	h.bulkSubscriptions(c)
}

func (h *Handlers) bulkSubscriptions(c *gin.Context) {
	actor := middleware.CurrentUser(c)
	if !utils.Has(actor.Permissions, "proxies.manage") {
		errJSON(c, http.StatusForbidden, "forbidden", "missing permission: proxies.manage")
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
		Op  string  `json:"op"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		badRequest(c, "ids[] and op are required")
		return
	}
	if len(req.IDs) > 500 {
		badRequest(c, "too many ids (max 500 per bulk request)")
		return
	}
	switch req.Op {
	case "suspend", "reactivate", "renew", "delete":
	default:
		badRequest(c, "op must be suspend|reactivate|renew|delete")
		return
	}
	h.applyGroupOp(c, req.IDs, req.Op)
}

// applyGroupOp applies op to the whole group of each given subscription id.
// It validates every group first (existence, expiry, port secret capacity)
// and only then mutates, so a bad id in a bulk request cannot leave earlier
// groups changed but never redeployed.
func (h *Handlers) applyGroupOp(c *gin.Context, ids []int64, op string) {
	h.withMutationLock(c, func() { h.applyGroupOpLocked(c, ids, op) })
}

func (h *Handlers) applyGroupOpLocked(c *gin.Context, ids []int64, op string) {
	ctx := c.Request.Context()
	type group struct {
		sub     *models.Subscription
		members []models.Subscription
	}
	groups := []group{}
	seenGroups := map[string]bool{}
	affectedNodes := map[int64]bool{}
	targetName := ""
	for _, id := range ids {
		if id <= 0 {
			badRequest(c, "invalid subscription id")
			return
		}
		sub, err := h.DB.GetSubscription(ctx, id)
		if errors.Is(err, repositories.ErrNotFound) {
			errJSON(c, http.StatusNotFound, "not_found", fmt.Sprintf("subscription %d not found", id))
			return
		} else if err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		key := sub.GroupID
		if key == "" {
			key = fmt.Sprintf("id:%d", sub.ID)
		}
		if seenGroups[key] {
			continue
		}
		seenGroups[key] = true
		members, err := h.DB.GroupMembers(ctx, sub)
		if err != nil {
			errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		groups = append(groups, group{sub, members})
		affectedNodes[sub.NodeID] = true
		targetName = sub.Name
	}
	// Validation phase.
	if op == "reactivate" || op == "renew" {
		// Secrets that will become active per node/port, including several
		// groups in one bulk request landing on the same port.
		pending := map[string]int{}
		for _, g := range groups {
			becoming := 0
			for _, m := range g.members {
				if op == "reactivate" && m.ExpiresAt != nil && m.ExpiresAt.Before(time.Now()) {
					errJSON(c, http.StatusConflict, "expired", "proxy is expired; renew it instead of reactivating")
					return
				}
				if m.Status != "active" || (m.ExpiresAt != nil && !m.ExpiresAt.After(time.Now())) {
					becoming++
				}
			}
			if becoming == 0 {
				continue
			}
			count, err := h.DB.ActiveSecretCountOnNodePort(ctx, g.sub.NodeID, g.sub.Port, g.sub.GroupID, g.sub.ID)
			if err != nil {
				errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			key := fmt.Sprintf("%d:%d", g.sub.NodeID, g.sub.Port)
			if count+pending[key]+becoming > maxSecretsPerPort {
				errJSON(c, http.StatusConflict, "secret_limit",
					fmt.Sprintf("port %d on the node already has %d active secrets; official MTProxy allows max %d per instance",
						g.sub.Port, count+pending[key], maxSecretsPerPort))
				return
			}
			pending[key] += becoming
		}
	}
	// Mutation phase.
	for _, g := range groups {
		for i := range g.members {
			m := &g.members[i]
			var opErr error
			switch op {
			case "suspend":
				m.Status = "suspended"
				opErr = h.DB.UpdateSubscription(ctx, m)
			case "reactivate":
				m.Status = "active"
				opErr = h.DB.UpdateSubscription(ctx, m)
			case "renew":
				if m.ExpiresAt != nil {
					base := *m.ExpiresAt
					if base.Before(time.Now()) {
						base = time.Now().UTC()
					}
					t := base.AddDate(0, 0, 30)
					m.ExpiresAt = &t
				}
				m.Status = "active"
				opErr = h.DB.UpdateSubscription(ctx, m)
			case "delete":
				opErr = h.DB.DeleteSubscription(ctx, m.ID)
			}
			if opErr != nil {
				errJSON(c, http.StatusInternalServerError, "db_error", opErr.Error())
				return
			}
		}
	}
	nodeIDs := []int64{}
	for id := range affectedNodes {
		nodeIDs = append(nodeIDs, id)
	}
	apply := h.applyNodes(ctx, nodeIDs...)
	h.audit(c, "subscription."+op, targetName, "ok")
	c.JSON(http.StatusOK, gin.H{"ok": true, "apply": apply})
}

func (h *Handlers) testSubscription(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	sub, err := h.DB.GetSubscription(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) {
		errJSON(c, http.StatusNotFound, "not_found", "subscription not found")
		return
	} else if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	settings := h.settings(ctx)
	host := ""
	if sub.NodeID == 0 {
		host = settings.ServerIP
		if host == "" {
			host = settings.PublicDomain
		}
	}
	if node, err := h.DB.GetNode(ctx, sub.NodeID); err == nil {
		ip, domain := services.NodeEndpoint(node, settings)
		host = ip
		if host == "" {
			host = domain
		}
	}
	if host == "" {
		// Never probe the central server as a stand-in for a remote node:
		// that would report the wrong machine's result as the proxy's.
		errJSON(c, http.StatusConflict, "no_endpoint",
			"the assigned node has no public IP/domain configured to test against")
		return
	}
	result := utils.ProbeMTProxy(host, sub.Port, sub.Secret, 8*time.Second)
	h.audit(c, "subscription.test", sub.Name, map[bool]string{true: "ok", false: "fail"}[result.OK])
	c.JSON(http.StatusOK, result)
}

func (h *Handlers) SubscriptionTraffic(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	sub, err := h.DB.GetSubscription(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) {
		errJSON(c, http.StatusNotFound, "not_found", "subscription not found")
		return
	} else if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	hours := queryInt(c, "hours", 24)
	samples, err := h.DB.PortTraffic(ctx, sub.Port, hours)
	if err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Traffic is metered per instance/port by the official engine, not per
	// user — points/totals are the port's counters (honest, not fabricated).
	type point struct {
		TS  time.Time `json:"ts"`
		In  int64     `json:"in"`
		Out int64     `json:"out"`
	}
	points := []point{}
	ins := make([]int64, 0, len(samples))
	outs := make([]int64, 0, len(samples))
	for _, s := range samples {
		points = append(points, point{TS: s.TS, In: s.NetIn, Out: s.NetOut})
		ins = append(ins, s.NetIn)
		outs = append(outs, s.NetOut)
	}
	c.JSON(http.StatusOK, gin.H{
		"points": points,
		"totals": gin.H{"in": utils.CounterDelta(ins), "out": utils.CounterDelta(outs)},
	})
}
