package docker

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	secretA = "0123456789abcdef0123456789abcdef"
	secretB = "fedcba9876543210fedcba9876543210"
	tagA    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func TestParseAndValidateConfigValid(t *testing.T) {
	cfg, err := ParseAndValidateConfig(json.RawMessage(
		`{"ports":{"443":["` + secretB + `","` + secretA + `","` + secretA + `"],"8443":[]},"tag":"` + tagA + `"}`))
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if len(cfg.Ports[443]) != 2 {
		t.Fatalf("secrets not de-duplicated: %v", cfg.Ports[443])
	}
	if cfg.Ports[443][0] != secretA {
		t.Fatalf("secrets not sorted: %v", cfg.Ports[443])
	}
	if cfg.Tag != tagA {
		t.Fatalf("tag = %q", cfg.Tag)
	}
	// Empty ports object = stop everything, valid. Empty tag valid.
	if _, err := ParseAndValidateConfig(json.RawMessage(`{"ports":{},"tag":""}`)); err != nil {
		t.Fatalf("empty config rejected: %v", err)
	}
	// Uppercase hex is normalized.
	cfg, err = ParseAndValidateConfig(json.RawMessage(`{"ports":{"443":["0123456789ABCDEF0123456789ABCDEF"]}}`))
	if err != nil || cfg.Ports[443][0] != secretA {
		t.Fatalf("uppercase secret: cfg=%+v err=%v", cfg, err)
	}
}

func TestParseAndValidateConfigInvalid(t *testing.T) {
	seventeen := make([]string, 17)
	for i := range seventeen {
		seventeen[i] = fmt.Sprintf("%032x", i+1)
	}
	seventeenJSON, _ := json.Marshal(map[string]any{"ports": map[string][]string{"443": seventeen}})

	cases := []struct {
		name    string
		payload string
	}{
		{"empty", ``},
		{"null", `null`},
		{"not json", `{nope`},
		{"no ports", `{"tag":""}`},
		{"port 80", `{"ports":{"80":["` + secretA + `"]}}`},
		{"port 1023", `{"ports":{"1023":["` + secretA + `"]}}`},
		{"port 65536", `{"ports":{"65536":["` + secretA + `"]}}`},
		{"port not numeric", `{"ports":{"https":["` + secretA + `"]}}`},
		{"port shell injection", `{"ports":{"443; rm -rf /":["` + secretA + `"]}}`},
		{"secret too short", `{"ports":{"443":["abc123"]}}`},
		{"secret non-hex", `{"ports":{"443":["zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"]}}`},
		{"secret dd-prefixed", `{"ports":{"443":["dd` + secretA + `"]}}`},
		{"tag too short", `{"ports":{},"tag":"abc"}`},
		{"tag non-hex", `{"ports":{},"tag":"gggggggggggggggggggggggggggggggg"}`},
		{"17 secrets", string(seventeenJSON)},
	}
	for _, tc := range cases {
		_, err := ParseAndValidateConfig(json.RawMessage(tc.payload))
		if err == nil {
			t.Errorf("%s: expected rejection, got nil", tc.name)
		}
		if err != nil && strings.Contains(err.Error(), secretA) {
			t.Errorf("%s: error leaks secret value: %v", tc.name, err)
		}
	}
}

func TestConfigHashIdempotency(t *testing.T) {
	a, err := ParseAndValidateConfig(json.RawMessage(
		`{"ports":{"443":["` + secretA + `","` + secretB + `"],"8443":["` + secretA + `"]},"tag":"` + tagA + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	// Same config, different secret order in payload.
	b, err := ParseAndValidateConfig(json.RawMessage(
		`{"ports":{"8443":["` + secretA + `"],"443":["` + secretB + `","` + secretA + `"]},"tag":"` + tagA + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if a.Hash() != b.Hash() {
		t.Fatalf("same config hashed differently: %s vs %s", a.Hash(), b.Hash())
	}
	// Any real change changes the hash.
	changed, _ := ParseAndValidateConfig(json.RawMessage(
		`{"ports":{"443":["` + secretA + `"]},"tag":"` + tagA + `"}`))
	if changed.Hash() == a.Hash() {
		t.Fatal("changed config kept same hash")
	}
	noTag, _ := ParseAndValidateConfig(json.RawMessage(
		`{"ports":{"443":["` + secretA + `","` + secretB + `"],"8443":["` + secretA + `"]},"tag":""}`))
	if noTag.Hash() == a.Hash() {
		t.Fatal("tag change kept same hash")
	}
	empty, _ := ParseAndValidateConfig(json.RawMessage(`{"ports":{},"tag":""}`))
	if empty.Hash() == "" || empty.Hash() == a.Hash() {
		t.Fatal("empty config hash wrong")
	}
}

func TestRedact(t *testing.T) {
	in := "SECRET=" + secretA + " TAG=" + tagA + " link dd" + secretB + " port 443 ok"
	out := Redact(in)
	for _, leak := range []string{secretA, secretB, tagA} {
		if strings.Contains(out, leak) {
			t.Fatalf("redact leaked %s in %q", leak, out)
		}
	}
	if !strings.Contains(out, "port 443 ok") {
		t.Fatalf("redact mangled normal text: %q", out)
	}
}

func TestTailLines(t *testing.T) {
	var lines []string
	for i := 1; i <= 150; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	out := TailLines(strings.Join(lines, "\n"), MaxLogLines)
	got := strings.Split(out, "\n")
	if len(got) != 100 {
		t.Fatalf("tail has %d lines, want 100", len(got))
	}
	if got[0] != "line 51" || got[99] != "line 150" {
		t.Fatalf("tail range wrong: %q .. %q", got[0], got[99])
	}
	if TailLines("", 100) != "" {
		t.Fatal("empty input must stay empty")
	}
}

func TestParseBytes(t *testing.T) {
	cases := map[string]int64{
		"0B": 0, "100B": 100, "1.5kB": 1500, "2MB": 2000000,
		"1KiB": 1024, "1.5MiB": 1572864, "1GiB": 1 << 30, "": 0, "junk": 0,
	}
	for in, want := range cases {
		if got := ParseBytes(in); got != want {
			t.Errorf("ParseBytes(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestContainerNamingAndOwnership(t *testing.T) {
	e := NewEngine("mtproxy-official")
	if e.ContainerName(443) != "mtproxy-official-443" {
		t.Fatalf("name = %s", e.ContainerName(443))
	}
	ours := containerInfo{Name: "mtproxy-official-8443", Image: ProxyImage}
	foreign := containerInfo{Name: "mtproxy-official-8443", Image: "nginx:latest"}
	leadingZero := containerInfo{Name: "mtproxy-official-0443", Image: ProxyImage}
	labelled := containerInfo{Name: "mtproxy-official-8443", Image: "sha256:abc", Labels: ManagedLabel}
	if !e.isOurs(ours) || e.isOurs(foreign) || e.isOurs(leadingZero) || !e.isOurs(labelled) {
		t.Fatal("ownership check wrong")
	}
	if e.portOf("mtproxy-official-8443") != 8443 || e.portOf("mtproxy-official") != 0 {
		t.Fatal("port extraction wrong")
	}
}
