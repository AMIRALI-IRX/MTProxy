package utils

import "sort"

var AllPermissions = []string{
	"proxies.view", "proxies.manage", "traffic.view", "monitoring.view",
	"sponsored.manage", "settings.manage", "backups.manage", "audit.view",
	"admins.manage", "nodes.view", "nodes.manage",
}

var Roles = []string{"super_admin", "admin", "operator", "read_only"}

func ValidRole(r string) bool {
	for _, x := range Roles {
		if x == r {
			return true
		}
	}
	return false
}

func HasPermission(perms []string, want string) bool {
	for _, p := range perms {
		if p == want {
			return true
		}
	}
	return false
}

func ValidPermission(p string) bool {
	for _, x := range AllPermissions {
		if x == p {
			return true
		}
	}
	return false
}

// RolePreset returns the default permission set for a role.
func RolePreset(role string) []string {
	switch role {
	case "super_admin":
		return append([]string{}, AllPermissions...)
	case "admin":
		out := []string{}
		for _, p := range AllPermissions {
			if p != "admins.manage" {
				out = append(out, p)
			}
		}
		return out
	case "operator":
		return []string{"proxies.view", "proxies.manage", "traffic.view", "monitoring.view", "nodes.view"}
	case "read_only":
		return []string{"proxies.view", "traffic.view", "monitoring.view", "nodes.view"}
	}
	return []string{}
}

func Has(perms []string, p string) bool {
	for _, x := range perms {
		if x == p {
			return true
		}
	}
	return false
}

// NormalizePermissions validates, dedupes and sorts a permission list.
// Returns ok=false if any entry is unknown.
func NormalizePermissions(perms []string) ([]string, bool) {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range perms {
		if !ValidPermission(p) {
			return nil, false
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, true
}

// WithinCeiling reports whether every granted permission is held by the actor
// (nobody grants more than they hold). Super admins hold everything.
func WithinCeiling(actorRole string, actorPerms, granted []string) bool {
	if actorRole == "super_admin" {
		return true
	}
	for _, p := range granted {
		if !Has(actorPerms, p) {
			return false
		}
	}
	return true
}

// NoPermissionsMarker is stored in admins.permissions when an admin was
// explicitly granted zero permissions. Without it, an explicitly empty set
// would be indistinguishable from a legacy row that never had custom
// permissions stored (which falls back to the role preset).
const NoPermissionsMarker = "__none__"

// StoredPermissions converts an explicitly chosen permission set into its
// stored form (empty set -> marker, so it stays empty).
func StoredPermissions(perms []string) []string {
	if len(perms) == 0 {
		return []string{NoPermissionsMarker}
	}
	return perms
}

// EffectivePermissions: super_admin always has all; otherwise the stored
// custom set. A legacy empty stored set falls back to the role preset, but
// unknown entries are dropped rather than widening access to the preset: a
// corrupted or hand-edited row must never grant more than it lists.
func EffectivePermissions(role string, stored []string) []string {
	if role == "super_admin" {
		return RolePreset(role)
	}
	if len(stored) == 0 {
		return RolePreset(role)
	}
	valid := []string{}
	for _, p := range stored {
		if ValidPermission(p) {
			valid = append(valid, p)
		}
	}
	out, _ := NormalizePermissions(valid)
	return out
}
