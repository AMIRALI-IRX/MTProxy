package utils

import (
	"strings"
	"testing"
)

// An explicitly empty permission set must stay empty, and unknown stored
// entries must be dropped instead of widening to the role preset.
func TestEffectivePermissionsNoEscalation(t *testing.T) {
	if got := EffectivePermissions("operator", StoredPermissions(nil)); len(got) != 0 {
		t.Errorf("explicit zero permissions became %v", got)
	}
	if got := EffectivePermissions("operator", []string{"proxies.view", "bogus.perm"}); len(got) != 1 || got[0] != "proxies.view" {
		t.Errorf("unknown stored permission widened access: %v", got)
	}
	if got := EffectivePermissions("admin", []string{"bogus.perm"}); len(got) != 0 {
		t.Errorf("all-unknown stored set became preset: %v", got)
	}
	// Legacy rows with no stored set still get the preset.
	if got := EffectivePermissions("read_only", nil); len(got) == 0 {
		t.Error("legacy empty stored set should fall back to preset")
	}
}

// Planted Argon2 parameters must be rejected, not panic or allocate hugely.
func TestVerifyPasswordBoundsParameters(t *testing.T) {
	bad := []string{
		"$argon2id$v=19$m=65536,t=3,p=256$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=999999,p=4$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=1048576,t=3,p=4$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=3,p=4$AA$AA",
		"pbkdf2$AA$AA",
	}
	for _, enc := range bad {
		if VerifyPassword("whatever-password", enc) {
			t.Errorf("out-of-bounds hash accepted: %s", enc)
		}
	}
}

func TestIsPublicIPMoreRanges(t *testing.T) {
	for _, ip := range []string{"0.1.2.3", "2001:db8::1", "192.0.0.8", "198.18.0.1"} {
		if ValidPublicIPString(ip) {
			t.Errorf("%s must not be treated as public", ip)
		}
	}
	if !ValidPublicIPString("2606:4700:4700::1111") {
		t.Error("public IPv6 rejected")
	}
}

func TestRedactQuotedSecret(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	for _, in := range []string{
		`{"secret":"` + secret + `"}`,
		`{"secret":"dd` + secret + `"}`,
		`tag: "` + secret + `"`,
		"SECRET=" + secret,
	} {
		if out := Redact(in); strings.Contains(out, secret) {
			t.Errorf("secret leaked: %s -> %s", in, out)
		}
	}
}

func TestIPv6LinkBracketed(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	link := SecureLink("2606:4700:4700::1111", 443, secret)
	if !strings.Contains(link, "server=%5B2606%3A4700%3A4700%3A%3A1111%5D") {
		t.Errorf("IPv6 link not bracketed: %s", link)
	}
}
