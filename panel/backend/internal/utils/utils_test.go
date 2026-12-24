package utils

import (
	"strings"
	"testing"
)

func TestLinks(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	if got := SecureLink("1.2.3.4", 443, secret); got != "https://t.me/proxy?server=1.2.3.4&port=443&secret=dd"+secret {
		t.Errorf("SecureLink = %s", got)
	}
	if got := ClassicLink("proxy.example.com", 8443, secret); got != "https://t.me/proxy?server=proxy.example.com&port=8443&secret="+secret {
		t.Errorf("ClassicLink = %s", got)
	}
	ls := BuildLinks("1.2.3.4", "proxy.example.com", 443, secret)
	if ls.IP == nil || !strings.Contains(*ls.IP, "server=1.2.3.4") {
		t.Errorf("IP variant wrong: %v", ls.IP)
	}
	if ls.Domain == nil || !strings.Contains(*ls.Domain, "server=proxy.example.com") {
		t.Errorf("domain variant wrong: %v", ls.Domain)
	}
	if ls.Secure == nil || *ls.Secure != *ls.Domain {
		t.Errorf("secure should prefer domain variant")
	}
	ls = BuildLinks("1.2.3.4", "", 443, secret)
	if ls.Domain != nil {
		t.Errorf("domain variant should be nil when unset")
	}
	if ls.Secure == nil || *ls.Secure != *ls.IP {
		t.Errorf("secure should fall back to IP variant")
	}
	ls = BuildLinks("", "", 443, secret)
	if ls.Secure != nil || ls.Classic != nil || ls.IP != nil || ls.Domain != nil {
		t.Errorf("all variants should be nil with no host")
	}
	if got := SecretHint(secret); got != "0123…cdef" {
		t.Errorf("SecretHint = %s", got)
	}
}

func TestValidation(t *testing.T) {
	if !ValidUsername("admin_1.x-y") || ValidUsername("ab") || ValidUsername("a b c") || ValidUsername("") {
		t.Error("username validation wrong")
	}
	if !ValidDomain("proxy.example.com") || ValidDomain("not a domain") || ValidDomain("-bad.com") || ValidDomain("localhost") {
		t.Error("domain validation wrong")
	}
	if !ValidHex32("0123456789abcdef0123456789abcdef") || ValidHex32("xyz") || ValidHex32(strings.Repeat("a", 31)) {
		t.Error("hex32 validation wrong")
	}
	for _, p := range []int{443, 1024, 8443, 65535} {
		if !ValidProxyPort(p) {
			t.Errorf("port %d should be valid", p)
		}
	}
	for _, p := range []int{0, 80, 1023, 65536, -1} {
		if ValidProxyPort(p) {
			t.Errorf("port %d should be invalid", p)
		}
	}
	if !ValidBackupName("backup-20261224-010203.zip") || !ValidBackupName("auto-1.zip.enc") {
		t.Error("valid backup names rejected")
	}
	for _, n := range []string{"../etc/passwd", "a/b.zip", `a\b.zip`, "x.zip/../y", "noext", ".zip", "a..zip"} {
		if ValidBackupName(n) {
			t.Errorf("backup name %q should be invalid", n)
		}
	}
	if !ValidPublicIPString("8.8.8.8") || ValidPublicIPString("192.168.1.1") ||
		ValidPublicIPString("10.0.0.5") || ValidPublicIPString("127.0.0.1") ||
		ValidPublicIPString("100.64.1.1") || ValidPublicIPString("not-an-ip") {
		t.Error("public IP validation wrong")
	}
}

func TestPermissions(t *testing.T) {
	if len(RolePreset("super_admin")) != 11 {
		t.Error("super_admin must have all 11 permissions")
	}
	admin := RolePreset("admin")
	if len(admin) != 10 || Has(admin, "admins.manage") {
		t.Error("admin preset must be all but admins.manage")
	}
	op := RolePreset("operator")
	if !Has(op, "proxies.manage") || Has(op, "settings.manage") || Has(op, "backups.manage") {
		t.Error("operator preset wrong")
	}
	ro := RolePreset("read_only")
	if Has(ro, "proxies.manage") || !Has(ro, "proxies.view") {
		t.Error("read_only preset wrong")
	}
	if _, ok := NormalizePermissions([]string{"proxies.view", "bogus.perm"}); ok {
		t.Error("unknown permission accepted")
	}
	norm, ok := NormalizePermissions([]string{"traffic.view", "proxies.view", "traffic.view"})
	if !ok || len(norm) != 2 || norm[0] != "proxies.view" {
		t.Errorf("normalize wrong: %v", norm)
	}
	// Ceiling: operator cannot grant settings.manage; super admin can grant all.
	if WithinCeiling("operator", op, []string{"settings.manage"}) {
		t.Error("ceiling breached")
	}
	if !WithinCeiling("operator", op, []string{"proxies.view"}) {
		t.Error("ceiling too strict")
	}
	if !WithinCeiling("super_admin", nil, AllPermissions) {
		t.Error("super admin ceiling wrong")
	}
	// Effective: custom set wins, empty falls back to preset, super always all.
	if got := EffectivePermissions("operator", []string{"proxies.view"}); len(got) != 1 {
		t.Errorf("custom permissions not honored: %v", got)
	}
	if got := EffectivePermissions("operator", nil); len(got) != len(op) {
		t.Errorf("preset fallback wrong: %v", got)
	}
	if got := EffectivePermissions("super_admin", []string{"proxies.view"}); len(got) != 11 {
		t.Errorf("super_admin must always have all: %v", got)
	}
}

func TestArgon2Roundtrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Errorf("hash format wrong: %s", hash)
	}
	if !VerifyPassword("correct horse battery staple", hash) {
		t.Error("correct password rejected")
	}
	if VerifyPassword("wrong password", hash) {
		t.Error("wrong password accepted")
	}
	if VerifyPassword("correct horse battery staple", "garbage") {
		t.Error("garbage hash accepted")
	}
	hash2, _ := HashPassword("correct horse battery staple")
	if hash == hash2 {
		t.Error("salt not random: identical hashes")
	}
}

func TestQuotaMath(t *testing.T) {
	if !CanAllocate(0, 9999, 0) {
		t.Error("unlimited budget must allow anything")
	}
	if CanAllocate(100, 0, 0) {
		t.Error("unlimited plan on finite quota must be refused")
	}
	if !CanAllocate(100, 60, 40) {
		t.Error("exact fit must be allowed")
	}
	if CanAllocate(100, 60, 41) {
		t.Error("over-quota allocation allowed")
	}
	if RemainingGB(0, 50) != -1 || RemainingGB(100, 130) != 0 || RemainingGB(100, 30) != 70 {
		t.Error("RemainingGB wrong")
	}
}

func TestCounterDeltaAndParseBytes(t *testing.T) {
	if got := CounterDelta([]int64{100, 150, 200}); got != 100 {
		t.Errorf("delta = %d, want 100", got)
	}
	if got := CounterDelta([]int64{100, 150, 10, 40}); got != 50+10+30 {
		t.Errorf("delta with reset = %d, want 90", got)
	}
	if got := CounterDelta(nil); got != 0 {
		t.Errorf("empty delta = %d", got)
	}
	cases := map[string]int64{
		"0B": 0, "1.5MB": 1500000, "456kB": 456000,
		"2GiB": 2 << 30, "512KiB": 512 << 10, "3GB": 3000000000,
	}
	for in, want := range cases {
		if got := ParseBytes(in); got != want {
			t.Errorf("ParseBytes(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestBackupCrypto(t *testing.T) {
	plain := []byte("fake zip content")
	enc, err := EncryptBackup(plain, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	if !IsEncryptedBackup(enc) {
		t.Error("encrypted backup not detected")
	}
	dec, err := DecryptBackup(enc, "test-key")
	if err != nil || string(dec) != string(plain) {
		t.Errorf("roundtrip failed: %v %q", err, dec)
	}
	if _, err := DecryptBackup(enc, "wrong-key"); err == nil {
		t.Error("wrong key decrypted successfully")
	}
	if _, err := EncryptBackup(plain, ""); err == nil {
		t.Error("empty key accepted")
	}
}

func TestRedact(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	out := Redact("SECRET=" + secret + " TAG=" + secret)
	if strings.Contains(out, secret) {
		t.Errorf("secret leaked in redacted output: %s", out)
	}
}

func TestRandomSecret(t *testing.T) {
	s, err := NewSecret()
	if err != nil || !ValidHex32(s) {
		t.Errorf("NewSecret = %q, %v", s, err)
	}
}

func TestVerifyLegacyPBKDF2(t *testing.T) {
	// Vector generated with Python hashlib.pbkdf2_hmac("sha256", pw, salt, 200000)
	// salt = b"0123456789abcdef", password = "legacy-pass-123"
	enc := "pbkdf2$MDEyMzQ1Njc4OWFiY2RlZg==$r0zmYSTA1mA/P0uyGDV6/T2PkLMlWCOXCNaVRupqBtY="
	if !VerifyPassword("legacy-pass-123", enc) {
		t.Fatal("legacy pbkdf2 hash must verify")
	}
	if VerifyPassword("wrong", enc) {
		t.Fatal("wrong password must not verify")
	}
}

func TestNormalizeBrandURL(t *testing.T) {
	ok := []string{
		"https://github.com/some-user",
		"https://github.com/some-user/some-repo",
		"github.com/some-user",
		"",
	}
	for _, in := range ok {
		if _, valid := NormalizeBrandURL(in, "github"); !valid {
			t.Errorf("%q rejected", in)
		}
	}
	if got, _ := NormalizeBrandURL("github.com/some-user", "github"); got != "https://github.com/some-user" {
		t.Errorf("bare form normalized to %q", got)
	}
	bad := []string{
		"javascript:alert(1)",
		"http://github.com/some-user",
		"https://evil.example/some-user",
		"https://user:pass@github.com/some-user",
		"https://github.com",
		"https://t.me/some_channel",
	}
	for _, in := range bad {
		if _, valid := NormalizeBrandURL(in, "github"); valid {
			t.Errorf("%q accepted", in)
		}
	}
}
