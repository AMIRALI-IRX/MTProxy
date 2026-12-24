package client

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCanonicalStringExact(t *testing.T) {
	body := []byte(`{"a":1}`)
	sum := sha256.Sum256(body)
	want := "POST\n/api/v1/agent/heartbeat\n1700000000\n0123456789abcdef0123456789abcdef\n" + hex.EncodeToString(sum[:])
	got := CanonicalString("POST", "/api/v1/agent/heartbeat", "1700000000", "0123456789abcdef0123456789abcdef", body)
	if got != want {
		t.Fatalf("canonical string mismatch:\n got %q\nwant %q", got, want)
	}
	// Empty body (GET) hashes the empty string.
	empty := sha256.Sum256(nil)
	wantGet := "GET\n/api/v1/agent/commands\n1700000000\nabcd\n" + hex.EncodeToString(empty[:])
	if got := CanonicalString("GET", "/api/v1/agent/commands", "1700000000", "abcd", nil); got != wantGet {
		t.Fatalf("GET canonical mismatch:\n got %q\nwant %q", got, wantGet)
	}
}

func TestSignVerifies(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"agent_version":"1.1.0"}`)
	sigB64 := Sign(priv, "POST", PathHeartbeat, "1700000000", "ff00ff00ff00ff00ff00ff00ff00ff00", body)
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		t.Fatalf("signature is not standard base64: %v", err)
	}
	msg := CanonicalString("POST", PathHeartbeat, "1700000000", "ff00ff00ff00ff00ff00ff00ff00ff00", body)
	if !ed25519.Verify(pub, []byte(msg), sig) {
		t.Fatal("signature does not verify")
	}
	// Tampered body must not verify.
	tampered := CanonicalString("POST", PathHeartbeat, "1700000000", "ff00ff00ff00ff00ff00ff00ff00ff00", []byte(`{}`))
	if ed25519.Verify(pub, []byte(tampered), sig) {
		t.Fatal("signature verified against tampered body")
	}
}

func TestValidateCentralURL(t *testing.T) {
	cases := []struct {
		raw           string
		allowInsecure bool
		wantErr       bool
	}{
		{"https://panel.example.com", false, false},
		{"https://panel.example.com:8443", false, false},
		{"http://panel.example.com", false, true},
		{"http://panel.example.com", true, true}, // public host: still rejected
		{"http://8.8.8.8", true, true},
		{"http://localhost:8080", true, false},
		{"http://localhost:8080", false, true},
		{"http://127.0.0.1:8080", true, false},
		{"http://10.0.0.5", true, false},
		{"http://172.16.1.2", true, false},
		{"http://192.168.1.10", true, false},
		{"http://[::1]:8080", true, false},
		{"http://backend:8080", true, false}, // internal service name
		{"http://central.internal", true, false},
		{"http://panel.local", true, false},
		{"", false, true},
		{"panel.example.com", false, true},
		{"ftp://panel.example.com", false, true},
		{"https://user:pass@panel.example.com", false, true},
	}
	for _, tc := range cases {
		_, err := ValidateCentralURL(tc.raw, tc.allowInsecure)
		if tc.wantErr && err == nil {
			t.Errorf("ValidateCentralURL(%q, %v): expected error, got nil", tc.raw, tc.allowInsecure)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("ValidateCentralURL(%q, %v): unexpected error %v", tc.raw, tc.allowInsecure, err)
		}
	}
}

// TestSignedRequestHeaders runs a fake central that verifies the signature
// exactly as the contract specifies.
func TestSignedRequestHeaders(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	var seenPath, seenMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath, seenMethod = r.URL.Path, r.Method
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Node-ID") != "node-42" {
			t.Errorf("X-Node-ID = %q", r.Header.Get("X-Node-ID"))
		}
		nonce := r.Header.Get("X-Node-Nonce")
		if len(nonce) != 32 {
			t.Errorf("nonce %q is not 16 bytes hex", nonce)
		}
		if _, err := hex.DecodeString(nonce); err != nil {
			t.Errorf("nonce not hex: %v", err)
		}
		sig, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Node-Signature"))
		if err != nil {
			t.Errorf("signature not base64: %v", err)
		}
		msg := CanonicalString(r.Method, r.URL.Path, r.Header.Get("X-Node-Timestamp"), nonce, body)
		if !ed25519.Verify(pub, []byte(msg), sig) {
			t.Errorf("server-side signature verification failed for %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case PathHeartbeat:
			_, _ = w.Write([]byte(`{"ok":true,"server_time":1700000000,"commands_pending":2}`))
		case PathCommands:
			_, _ = w.Write([]byte(`{"commands":[{"id":7,"type":"stop_proxy","deployment_id":3,"config_version":5,"payload":{},"created_at":"2026-12-24T00:00:00Z"}]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	base, _ := url.Parse(srv.URL)
	c := New(base, "1.1.0")
	c.SetIdentity("node-42", priv)

	hb, err := c.Heartbeat(context.Background(), HeartbeatRequest{AgentVersion: "1.1.0"})
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if !hb.OK || hb.CommandsPending != 2 {
		t.Fatalf("heartbeat response = %+v", hb)
	}
	if seenMethod != "POST" || seenPath != PathHeartbeat {
		t.Fatalf("saw %s %s", seenMethod, seenPath)
	}

	cmds, err := c.Commands(context.Background())
	if err != nil {
		t.Fatalf("commands: %v", err)
	}
	if len(cmds) != 1 || cmds[0].ID.String() != "7" || cmds[0].Type != CommandStopProxy || cmds[0].ConfigVersion != 5 {
		t.Fatalf("commands = %+v", cmds)
	}

	if err := c.ReportResult(context.Background(), "7", CommandResultRequest{Status: "applied", Detail: "ok", AppliedConfigVersion: 5}); err != nil {
		t.Fatalf("report: %v", err)
	}
	if seenPath != "/api/v1/agent/commands/7/result" {
		t.Fatalf("result path = %s", seenPath)
	}
}

func TestRegisterRequestShape(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PathRegister {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("X-Node-Signature") != "" {
			t.Error("register must not be signed")
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"node_id":"n1","node_name":"node-1","heartbeat_interval_seconds":15,"server_time":1700000000,"min_agent_version":"1.1.0"}`))
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := New(base, "1.1.0")
	pub, _, _ := ed25519.GenerateKey(nil)
	resp, err := c.Register(context.Background(), RegisterRequest{
		RegistrationToken: "one-time-token",
		AgentVersion:      "1.1.0",
		OS:                "linux/amd64",
		Hostname:          "vps-1",
		PublicKey:         base64.StdEncoding.EncodeToString(pub),
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if resp.NodeID != "n1" || resp.HeartbeatIntervalSeconds != 15 {
		t.Fatalf("resp = %+v", resp)
	}
	for _, field := range []string{"registration_token", "agent_version", "os", "hostname", "public_key"} {
		if _, ok := got[field]; !ok {
			t.Errorf("register payload missing %q (got %v)", field, got)
		}
	}
	if strings.Contains(got["public_key"].(string), "-") || strings.Contains(got["public_key"].(string), "_") {
		t.Error("public_key must be standard base64, not URL-safe")
	}
}

func TestHTTPErrorRedactsSecrets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("bad secret 0123456789abcdef0123456789abcdef rejected"))
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := New(base, "1.1.0")
	_, priv, _ := ed25519.GenerateKey(nil)
	c.SetIdentity("n1", priv)
	_, err := c.Commands(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "0123456789abcdef") {
		t.Fatalf("error leaks secret: %v", err)
	}
}

func TestRedirectNotFollowedWithToken(t *testing.T) {
	leaked := false
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = true
		_, _ = w.Write([]byte(`{"node_id":"x"}`))
	}))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := New(base, "1.2.0")
	if _, err := c.Register(context.Background(), RegisterRequest{RegistrationToken: "secret-token"}); err == nil {
		t.Fatal("redirect response must be an error, not followed")
	}
	if leaked {
		t.Fatal("registration token was resent to the redirect target")
	}
}

func TestClockOffsetLearnedFromServerTime(t *testing.T) {
	// Central clock is 1h ahead of the node: after register, signed
	// timestamps must use central time or every request is rejected.
	var seenTS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenTS = r.Header.Get("X-Node-Timestamp")
		serverTime := time.Now().Add(time.Hour).Unix()
		if r.URL.Path == PathRegister {
			_, _ = w.Write([]byte(`{"node_id":"n1","server_time":` + strconv.FormatInt(serverTime, 10) + `}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"server_time":` + strconv.FormatInt(serverTime, 10) + `,"commands_pending":0}`))
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := New(base, "1.2.0")
	if _, err := c.Register(context.Background(), RegisterRequest{RegistrationToken: "t"}); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(nil)
	c.SetIdentity("n1", priv)
	if _, err := c.Heartbeat(context.Background(), HeartbeatRequest{}); err != nil {
		t.Fatal(err)
	}
	ts, err := strconv.ParseInt(seenTS, 10, 64)
	if err != nil {
		t.Fatalf("timestamp %q: %v", seenTS, err)
	}
	if skew := ts - time.Now().Unix(); skew < 3500 || skew > 3700 {
		t.Fatalf("signed timestamp skew = %ds, want ~3600s", skew)
	}
}

func TestValidateCentralURLRejectsQueryFragment(t *testing.T) {
	for _, raw := range []string{
		"https://panel.example.com?x=1",
		"https://panel.example.com#frag",
		"https://panel.example.com/prefix?x=1",
	} {
		if _, err := ValidateCentralURL(raw, false); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
	if _, err := ValidateCentralURL("https://panel.example.com/prefix", false); err != nil {
		t.Errorf("path prefix rejected: %v", err)
	}
}

func TestFlexFieldsAcceptNull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"server_time":null,"commands_pending":0}`))
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := New(base, "1.2.0")
	_, priv, _ := ed25519.GenerateKey(nil)
	c.SetIdentity("n1", priv)
	if _, err := c.Heartbeat(context.Background(), HeartbeatRequest{}); err != nil {
		t.Fatalf("null server_time must not break heartbeat: %v", err)
	}
}
