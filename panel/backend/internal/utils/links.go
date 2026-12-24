package utils

import (
	"net"
	"net/url"
	"strconv"
)

func proxyLink(host string, port int, secret string) string {
	// IPv6 hosts must be bracketed in the server parameter.
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		host = "[" + host + "]"
	}
	return "https://t.me/proxy?server=" + url.QueryEscape(host) +
		"&port=" + strconv.Itoa(port) + "&secret=" + url.QueryEscape(secret)
}

// SecureLink builds the dd (secure / random-padding) MTProxy link.
func SecureLink(host string, port int, secret string) string {
	return proxyLink(host, port, "dd"+secret)
}

// ClassicLink builds the classic (no dd prefix) MTProxy link.
func ClassicLink(host string, port int, secret string) string {
	return proxyLink(host, port, secret)
}

// SecretHint masks a secret for display: first 4 + last 4 hex chars.
func SecretHint(secret string) string {
	if len(secret) <= 8 {
		return "••••"
	}
	return secret[:4] + "…" + secret[len(secret)-4:]
}

// LinkSet holds the dual IP+domain variants for one secret.
type LinkSet struct {
	Secure  *string // domain variant if set, else IP variant
	Classic *string
	IP      *string // dd link via server IP
	Domain  *string // dd link via public domain
}

func strptr(s string) *string { return &s }

// BuildLinks returns nil variants for unset hosts.
func BuildLinks(serverIP, publicDomain string, port int, secret string) LinkSet {
	var ls LinkSet
	if serverIP != "" {
		ls.IP = strptr(SecureLink(serverIP, port, secret))
	}
	if publicDomain != "" {
		ls.Domain = strptr(SecureLink(publicDomain, port, secret))
	}
	host := publicDomain
	if host == "" {
		host = serverIP
	}
	if host != "" {
		ls.Secure = strptr(SecureLink(host, port, secret))
		ls.Classic = strptr(ClassicLink(host, port, secret))
	}
	return ls
}
