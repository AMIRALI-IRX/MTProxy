package handlers

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestSSHCredentialValidation(t *testing.T) {
	ok := sshCredentials{Host: "203.0.113.5", Password: "secret"}
	if msg := ok.validate(); msg != "" {
		t.Errorf("valid credentials rejected: %s", msg)
	}
	if ok.SSHPort != 22 || ok.Username != "root" {
		t.Errorf("defaults not applied: %+v", ok)
	}
	for _, bad := range []sshCredentials{
		{Host: "", Password: "x"},
		{Host: "bad host!", Password: "x"},
		{Host: "203.0.113.5"}, // no password or key
		{Host: "203.0.113.5", Password: "x", Username: "root;rm -rf /"},
		{Host: "203.0.113.5", Password: "x", SSHPort: 70000},
	} {
		if msg := bad.validate(); msg == "" {
			t.Errorf("invalid credentials accepted: %+v", bad)
		}
	}
}

func TestSSHSecretsNeverInLogs(t *testing.T) {
	job := &installJob{secrets: []string{"hunter2-password", "token-abc"}}
	job.logf("connecting with hunter2-password and token-abc")
	job.fail("connecting", errString("auth failed for hunter2-password"))
	snap := job.snapshot()
	log := snap["log"].(string)
	if strings.Contains(log, "hunter2-password") || strings.Contains(log, "token-abc") {
		t.Errorf("secret leaked into job log: %s", log)
	}
	if strings.Contains(snap["error"].(string), "hunter2-password") {
		t.Errorf("secret leaked into job error: %s", snap["error"])
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestHostKeyFingerprint(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	fp := hostKeyFingerprint(sshPub)
	if !strings.HasPrefix(fp, "SHA256:") || len(fp) < 20 {
		t.Errorf("unexpected fingerprint format: %s", fp)
	}
	if fp != hostKeyFingerprint(sshPub) {
		t.Error("fingerprint must be deterministic")
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote("https://panel.example.com"); got != "'https://panel.example.com'" {
		t.Errorf("shellQuote wrong: %s", got)
	}
	if strings.Contains(shellQuote("a'b;rm -rf /"), "';") {
		t.Error("shellQuote must neutralize quotes")
	}
}

func TestValidInstallTmpDir(t *testing.T) {
	if !validInstallTmpDir("/tmp/.mtproxy-install.AbC123xY") {
		t.Fatal("valid mktemp dir rejected")
	}
	for _, bad := range []string{
		"/tmp/mtproxy-agent.new", "/tmp/.mtproxy-install.", "/tmp/.mtproxy-install.short",
		"/tmp/.mtproxy-install.AbC123xY/evil", "/tmp/.mtproxy-install.AbC123x;rm -rf /",
		"relative/.mtproxy-install.AbC123xY", "",
	} {
		if validInstallTmpDir(bad) {
			t.Fatalf("invalid dir accepted: %q", bad)
		}
	}
}
