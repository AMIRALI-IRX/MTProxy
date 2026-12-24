package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mtproxy-agent/internal/client"
	"mtproxy-agent/internal/docker"
	"mtproxy-agent/internal/metrics"
	"mtproxy-agent/internal/state"
)

const (
	secretA = "0123456789abcdef0123456789abcdef"
	secretB = "fedcba9876543210fedcba9876543210"
)

// fakeDockerMain installs a minimal scripted docker CLI (see docker
// package tests for the full version).
func fakeDockerMain(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
DIR="$FAKE_DOCKER_DIR"
printf '%s\n' "$*" >> "$DIR/calls.log"
cmd="$1"; shift
case "$cmd" in
  ps) for f in "$DIR"/c-*; do [ -e "$f" ] || continue; cat "$f"; echo; done ;;
  image) exit 0 ;;
  pull) echo pulled ;;
  rm) name="$2"; rm -f "$DIR/c-$name"; echo "$name" ;;
  run)
    name=""; envfile=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --name) name="$2"; shift 2 ;;
        --env-file) envfile="$2"; shift 2 ;;
        *) shift ;;
      esac
    done
    [ -n "$envfile" ] && cp "$envfile" "$DIR/last-envfile"
    printf '%s\trunning\ttelegrammessenger/proxy:latest\tmtproxy.agent=managed' "$name" > "$DIR/c-$name"
    echo deadbeef ;;
  inspect) echo "running 0 0 2026-01-01T00:00:00Z" ;;
  restart) echo "$1" ;;
  stats) ;;
  logs) echo "log" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DOCKER_DIR", dir)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func newTestAgent(t *testing.T, centralURL string) *agent {
	t.Helper()
	st, err := state.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.NodeID = "7"
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse(centralURL)
	a := &agent{
		log:               slog.New(slog.NewJSONHandler(io.Discard, nil)),
		st:                st,
		client:            client.New(base, Version),
		engine:            docker.NewEngine("mtproxy-official"),
		collector:         metrics.NewCollector(),
		heartbeatInterval: 15 * time.Second,
		heartbeatWake:     make(chan struct{}, 1),
	}
	key, err := st.Key()
	if err != nil {
		t.Fatal(err)
	}
	a.client.SetIdentity(st.NodeID, key)
	return a
}

func TestPollCoalescesSupersededApply(t *testing.T) {
	dir := fakeDockerMain(t)
	reports := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == client.PathCommands {
			_, _ = w.Write([]byte(`{"commands":[
				{"id":1,"type":"apply_config","config_version":1,"payload":{"ports":{"443":["` + secretA + `"]}},"created_at":"2026-01-01T00:00:00Z"},
				{"id":2,"type":"apply_config","config_version":2,"payload":{"ports":{"443":["` + secretB + `"]}},"created_at":"2026-01-01T00:00:01Z"}
			]}`))
			return
		}
		var body struct {
			Status string `json:"status"`
			Detail string `json:"detail"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		parts := strings.Split(r.URL.Path, "/")
		reports[parts[len(parts)-2]] = body.Status + ":" + body.Detail
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	a := newTestAgent(t, srv.URL)
	if err := a.pollCommands(context.Background()); err != nil {
		t.Fatal(err)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "last-envfile"))
	if !strings.Contains(string(env), secretB) || strings.Contains(string(env), secretA) {
		t.Fatalf("only the newest secret may be applied, env=%s", env)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	if strings.Count(string(calls), "run -d") != 1 {
		t.Fatalf("containers must be built once, calls:\n%s", calls)
	}
	if !strings.HasPrefix(reports["1"], "applied:superseded") || !strings.HasPrefix(reports["2"], "applied:") {
		t.Fatalf("reports = %v", reports)
	}
}

func TestPendingKeyRecoveryOnPoll(t *testing.T) {
	fakeDockerMain(t)
	// Central already accepted the pending key; the old key is rejected.
	pendingPub, pendingPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sig, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Node-Signature"))
		msg := client.CanonicalString(r.Method, r.URL.Path,
			r.Header.Get("X-Node-Timestamp"), r.Header.Get("X-Node-Nonce"), body)
		if !ed25519.Verify(pendingPub, []byte(msg), sig) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad signature"}`))
			return
		}
		_, _ = w.Write([]byte(`{"commands":[]}`))
	}))
	defer srv.Close()

	a := newTestAgent(t, srv.URL)
	a.st.SetPendingKey(pendingPriv)
	if err := a.st.Save(); err != nil {
		t.Fatal(err)
	}
	if err := a.pollCommands(context.Background()); err != nil {
		t.Fatalf("poll with pending-key recovery: %v", err)
	}
	key, err := a.st.Key()
	if err != nil || string(key) != string(pendingPriv) {
		t.Fatal("pending key was not promoted")
	}
	if a.st.PendingPrivateKey != "" {
		t.Fatal("pending key not cleared after promotion")
	}
}

func TestIdempotentApplyRebuildsMissingContainer(t *testing.T) {
	dir := fakeDockerMain(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == client.PathCommands {
			_, _ = w.Write([]byte(`{"commands":[
				{"id":5,"type":"apply_config","config_version":3,"payload":{"ports":{"443":["` + secretA + `"]}},"created_at":"2026-01-01T00:00:00Z"}
			]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	a := newTestAgent(t, srv.URL)
	cfg, err := docker.ParseAndValidateConfig([]byte(`{"ports":{"443":["` + secretA + `"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	// State claims this config is applied, but no container exists.
	a.st.AppliedConfigVersion = 3
	a.st.AppliedConfigHash = cfg.Hash()
	if err := a.pollCommands(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	if !strings.Contains(string(calls), "run -d") {
		t.Fatalf("missing container must be rebuilt, calls:\n%s", calls)
	}
}

func TestSortCommandsNumericID(t *testing.T) {
	cmds := []client.Command{
		{ID: "10", CreatedAt: "2026-01-01T00:00:00Z"},
		{ID: "2", CreatedAt: "2026-01-01T00:00:00.500Z"},
		{ID: "3", CreatedAt: "2026-01-01T00:00:00Z"},
	}
	sortCommands(cmds)
	if cmds[0].ID != "2" || cmds[1].ID != "3" || cmds[2].ID != "10" {
		t.Fatalf("order = %v %v %v", cmds[0].ID, cmds[1].ID, cmds[2].ID)
	}
}

func TestLoadConfigValidation(t *testing.T) {
	t.Setenv("MTPROXY_CONTAINER", "--privileged")
	if _, err := loadConfig(); err == nil {
		t.Fatal("flag-like container base accepted")
	}
	t.Setenv("MTPROXY_CONTAINER", "mtproxy-official")
	t.Setenv("HEARTBEAT_SECONDS", "1")
	if _, err := loadConfig(); err == nil {
		t.Fatal("heartbeat below minimum accepted")
	}
	t.Setenv("HEARTBEAT_SECONDS", "abc")
	if _, err := loadConfig(); err == nil {
		t.Fatal("non-numeric heartbeat accepted")
	}
}

func TestBackoffBounds(t *testing.T) {
	for attempt := 1; attempt < 30; attempt++ {
		d := backoff(attempt)
		if d < 3*time.Second || d > 375*time.Second {
			t.Fatalf("backoff(%d) = %v out of bounds", attempt, d)
		}
	}
}
