package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesAndPersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent-state")
	st, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Registered() {
		t.Fatal("fresh state must not be registered")
	}
	pub1, err := st.PublicKeyBase64()
	if err != nil || pub1 == "" {
		t.Fatalf("public key: %q %v", pub1, err)
	}

	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state.json mode = %o, want 600", info.Mode().Perm())
	}

	st.NodeID = "node-1"
	st.AppliedConfigVersion = 7
	st.AppliedConfigHash = "abc"
	st.RememberCommand("cmd-1")
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.NodeID != "node-1" || reloaded.AppliedConfigVersion != 7 || !reloaded.HasCommand("cmd-1") {
		t.Fatalf("reloaded state wrong: %+v", reloaded)
	}
	pub2, _ := reloaded.PublicKeyBase64()
	if pub1 != pub2 {
		t.Fatal("keypair changed across reload")
	}

	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(raw), "registration_token") {
		t.Fatal("state must never contain the registration token")
	}
}

func TestRememberCommandBoundedAndDeduped(t *testing.T) {
	st := &State{}
	for i := 0; i < MaxRememberedCommands+50; i++ {
		st.RememberCommand(string(rune('a')) + string(rune(i)))
	}
	// Re-remembering an existing id must not duplicate it.
	before := len(st.AppliedCommandIDs)
	st.RememberCommand(st.AppliedCommandIDs[before-1])
	if len(st.AppliedCommandIDs) != before {
		t.Fatal("duplicate command id recorded")
	}
	if len(st.AppliedCommandIDs) > MaxRememberedCommands {
		t.Fatalf("list unbounded: %d", len(st.AppliedCommandIDs))
	}
}

func TestPendingKeyRoundTripAndCorruption(t *testing.T) {
	dir := t.TempDir()
	st, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, err := NewKeypair()
	if err != nil {
		t.Fatal(err)
	}
	st.SetPendingKey(priv)
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := reloaded.PendingKey()
	if err != nil || !ok || string(got) != string(priv) {
		t.Fatalf("pending key round-trip: ok=%v err=%v", ok, err)
	}
	reloaded.SetPendingKey(nil)
	if _, ok, _ := reloaded.PendingKey(); ok {
		t.Fatal("pending key not cleared")
	}
	// Corrupt the public half: Load must refuse, not sign garbage.
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	bad := strings.Replace(string(raw), `"private_key": "`, `"private_key": "AAAA`, 1)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("corrupted key accepted")
	}
}

func TestLoadRefusesRootDir(t *testing.T) {
	if _, err := Load("/"); err == nil {
		t.Fatal("STATE_DIR=/ accepted")
	}
}
