package utils

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]{3,64}$`)
	domainRe   = regexp.MustCompile(`^([a-zA-Z0-9](?:[a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`)
	hex32Re    = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	backupRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]*\.(zip|zip\.enc)$`)
)

func ValidUsername(u string) bool { return usernameRe.MatchString(u) }
func ValidDomain(d string) bool {
	d = strings.TrimSpace(d)
	return len(d) >= 4 && len(d) <= 253 && domainRe.MatchString(d)
}
func ValidHex32(s string) bool { return hex32Re.MatchString(strings.TrimSpace(s)) }

// ValidProxyPort: 443 or 1024–65535 (per inventory).
func ValidProxyPort(p int) bool { return p == 443 || (p >= 1024 && p <= 65535) }

func ValidPassword(p string) bool { return len(p) >= 8 && len(p) <= 256 }

// ValidBackupName: strict, no path traversal, .zip / .zip.enc only.
func ValidBackupName(name string) bool {
	if strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	return backupRe.MatchString(name)
}

// IsPublicIP reports whether ip is a globally routable unicast address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// CGNAT 100.64.0.0/10 and documentation ranges are not public endpoints.
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return false // 0.0.0.0/8 "this host on this network"
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
		if ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 2 {
			return false
		}
		if ip4[0] == 198 && ip4[1] == 51 && ip4[2] == 100 {
			return false
		}
		if ip4[0] == 203 && ip4[1] == 0 && ip4[2] == 113 {
			return false
		}
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
			return false // benchmarking 198.18.0.0/15
		}
		if ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 0 {
			return false // IETF protocol assignments 192.0.0.0/24
		}
		if ip4[0] >= 240 {
			return false
		}
	} else if len(ip) == net.IPv6len {
		// 2001:db8::/32 documentation range.
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
			return false
		}
	}
	return true
}

// ValidPublicIPString validates a user-supplied server IP for links.
func ValidPublicIPString(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && IsPublicIP(ip)
}

// DetectPublicIP finds the outbound source address via a UDP "dial"
// (no packets are sent) and returns it only if it is a public IP.
func DetectPublicIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || !IsPublicIP(addr.IP) {
		return ""
	}
	return addr.IP.String()
}

// RandomHex returns n random bytes hex-encoded (2n chars).
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewSecret mints a 32-hex MTProxy secret.
func NewSecret() (string, error) { return RandomHex(16) }

// NewGroupID mints a subscription group identifier.
func NewGroupID() (string, error) { return RandomHex(16) }

var secretInTextRe = regexp.MustCompile(`(?i)(secret["']?\s*[:=]\s*["']?(?:dd)?|\bdd)([0-9a-f]{32})`)
var tagInTextRe = regexp.MustCompile(`(?i)(tag["']?\s*[:=]\s*["']?)([0-9a-f]{32})`)

// Redact masks secrets/TAGs in docker output before showing it in the panel.
func Redact(s string) string {
	s = secretInTextRe.ReplaceAllString(s, "${1}••••••••")
	s = tagInTextRe.ReplaceAllString(s, "${1}••••••••")
	return s
}

// NormalizeBrandURL validates and normalizes an owner-configured public
// brand link (the owner's GitHub profile). Empty input
// stays empty (link hidden). Only https URLs on the expected host are
// accepted, so a stored value can never become a javascript: or
// credential-bearing link in the panel. Bare forms are accepted for
// convenience: "github.com/user".
func NormalizeBrandURL(raw, kind string) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", true
	}
	if len(v) > 300 || strings.ContainsAny(v, " \t\r\n<>\"'") {
		return "", false
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	switch kind {
	case "github":
		if host != "github.com" && host != "www.github.com" {
			return "", false
		}
		host = "github.com"
	default:
		return "", false
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return "", false
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
	}
	out := &url.URL{Scheme: "https", Host: host, Path: "/" + path}
	if u.RawQuery != "" {
		out.RawQuery = u.RawQuery
	}
	return out.String(), true
}
