package docker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDocker installs a scripted `docker` CLI on PATH. State lives in
// $FAKE_DOCKER_DIR: one file per container "name|state|image|labels",
// plus calls.log recording every argv (to prove secrets never appear).
func fakeDocker(t *testing.T, containers map[string]string) string {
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
  ps)
    for f in "$DIR"/c-*; do [ -e "$f" ] || continue; cat "$f"; echo; done
    ;;
  image) [ -f "$DIR/image-present" ] && exit 0 || exit 1 ;;
  pull) touch "$DIR/image-present"; echo pulled ;;
  rm)
    # rm -f NAME
    name="$2"
    if [ -f "$DIR/c-$name" ]; then rm -f "$DIR/c-$name"; echo "$name"; else echo "No such container" >&2; exit 1; fi
    ;;
  run)
    name=""; envfile=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --name) name="$2"; shift 2 ;;
        --env-file) envfile="$2"; shift 2 ;;
        *) shift ;;
      esac
    done
    [ -n "$envfile" ] && cp "$envfile" "$DIR/last-envfile" && stat -c %a "$envfile" > "$DIR/last-envfile-mode"
    state="running"; [ -f "$DIR/run-exits" ] && state="exited"
    printf '%s\t%s\ttelegrammessenger/proxy:latest\t%s' "$name" "$state" "mtproxy.agent=managed" > "$DIR/c-$name"
    echo deadbeef
    ;;
  inspect)
    # inspect --format FMT NAME
    name="$3"
    if [ ! -f "$DIR/c-$name" ]; then echo "No such object" >&2; exit 1; fi
    state="$(cut -f2 "$DIR/c-$name")"
    echo "$state 0 0 2026-01-01T00:00:00Z"
    ;;
  restart)
    name="$1"
    [ -f "$DIR/c-$name" ] || exit 1
    if [ -f "$DIR/run-exits" ]; then
      awk -F'\t' 'BEGIN{OFS="\t"}{$2="exited";print}' "$DIR/c-$name" > "$DIR/tmp" && mv "$DIR/tmp" "$DIR/c-$name"
    fi
    echo "$name"
    ;;
  stats) ;;
  logs) echo "proxy log line" ;;
  *) echo "unknown fake docker command: $cmd" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, row := range containers {
		if err := os.WriteFile(filepath.Join(dir, "c-"+name), []byte(row), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_DOCKER_DIR", dir)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func testEngine() *Engine {
	e := NewEngine("mtproxy-official")
	e.verifyWindow = 2 * time.Second
	return e
}

func row(name, state, image, labels string) string {
	return name + "\t" + state + "\t" + image + "\t" + labels
}

func TestApplyNeverDeletesForeignContainer(t *testing.T) {
	dir := fakeDocker(t, map[string]string{
		"mtproxy-official-443":  row("mtproxy-official-443", "running", "nginx:latest", ""),
		"mtproxy-official-8443": row("mtproxy-official-8443", "running", ProxyImage, ""),
		"other-443":             row("other-443", "running", "nginx:latest", ""),
	})
	// Image already present so apply proceeds to the foreign-name check.
	if err := os.WriteFile(filepath.Join(dir, "image-present"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Ports: map[int][]string{443: {secretA}}}
	res := testEngine().Apply(context.Background(), cfg)
	if res.Applied {
		t.Fatalf("apply over foreign container must fail: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "c-mtproxy-official-443")); err != nil {
		t.Fatal("foreign container was deleted")
	}
	// Stale container of ours (8443, official image) is removed: revocation.
	if _, err := os.Stat(filepath.Join(dir, "c-mtproxy-official-8443")); !os.IsNotExist(err) {
		t.Fatal("stale own container was not removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "c-other-443")); err != nil {
		t.Fatal("unrelated container was deleted")
	}
}

func TestApplySecretsNotInArgvAndLogRotation(t *testing.T) {
	dir := fakeDocker(t, nil)
	cfg := Config{Ports: map[int][]string{443: {secretA, secretB}}, Tag: tagA}
	res := testEngine().Apply(context.Background(), cfg)
	if !res.Applied {
		t.Fatalf("apply failed: %+v", res)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	for _, leak := range []string{secretA, secretB, tagA} {
		if strings.Contains(string(calls), leak) {
			t.Fatalf("secret/tag leaked into docker argv:\n%s", calls)
		}
	}
	if !strings.Contains(string(calls), "--env-file") || !strings.Contains(string(calls), "max-size=10m") ||
		!strings.Contains(string(calls), "--label "+ManagedLabel) {
		t.Fatalf("run args missing env-file/log-rotation/label:\n%s", calls)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "last-envfile"))
	if !strings.Contains(string(env), "SECRET="+secretA+","+secretB) || !strings.Contains(string(env), "TAG="+tagA) {
		t.Fatalf("env file wrong: %s", env)
	}
	mode, _ := os.ReadFile(filepath.Join(dir, "last-envfile-mode"))
	if strings.TrimSpace(string(mode)) != "600" {
		t.Fatalf("env file mode = %s, want 600", mode)
	}
	// Pull happened before run (image was absent).
	if strings.Index(string(calls), "pull") > strings.Index(string(calls), "run") {
		t.Fatalf("image pull must precede container creation:\n%s", calls)
	}
}

func TestApplyContainerExitsImmediatelyIsFailure(t *testing.T) {
	dir := fakeDocker(t, nil)
	if err := os.WriteFile(filepath.Join(dir, "run-exits"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Ports: map[int][]string{443: {secretA}}}
	res := testEngine().Apply(context.Background(), cfg)
	if res.Applied {
		t.Fatalf("immediately-exiting container must not be applied: %+v", res)
	}
}

func TestMatchesConfigRequiresLiveContainers(t *testing.T) {
	fakeDocker(t, map[string]string{
		"mtproxy-official-443": row("mtproxy-official-443", "running", ProxyImage, ManagedLabel),
	})
	e := testEngine()
	cfg := Config{Ports: map[int][]string{443: {secretA}}}
	if !e.MatchesConfig(context.Background(), cfg) {
		t.Fatal("running desired container should match")
	}
	// Extra desired port missing -> no match (idempotent skip forbidden).
	cfg2 := Config{Ports: map[int][]string{443: {secretA}, 8443: {secretB}}}
	if e.MatchesConfig(context.Background(), cfg2) {
		t.Fatal("missing container must not match")
	}
	// Empty config with a live container -> no match.
	if e.MatchesConfig(context.Background(), Config{Ports: map[int][]string{}}) {
		t.Fatal("live container must not match empty config")
	}
}

func TestStopAndRestartOnlyOurs(t *testing.T) {
	dir := fakeDocker(t, map[string]string{
		"mtproxy-official-443": row("mtproxy-official-443", "running", ProxyImage, ""),
		"mtproxy-official":     row("mtproxy-official", "running", "nginx:latest", ""),
	})
	e := testEngine()
	if _, err := e.RestartAll(context.Background()); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if _, err := e.StopAll(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "c-mtproxy-official")); err != nil {
		t.Fatal("foreign base-name container was removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "c-mtproxy-official-443")); !os.IsNotExist(err) {
		t.Fatal("own container was not removed")
	}
}

func TestRedactGluedAndLongHex(t *testing.T) {
	in := "x" + secretA + "y dd" + strings.ToUpper(secretB) + " hash " + strings.Repeat("ab", 32)
	out := Redact(in)
	for _, leak := range []string{secretA, strings.ToUpper(secretB), strings.Repeat("ab", 32)} {
		if strings.Contains(out, leak) {
			t.Fatalf("redact leaked in %q", out)
		}
	}
}

func TestParseConfigTrailingAndNullAndLimits(t *testing.T) {
	for name, payload := range map[string]string{
		"trailing": `{"ports":{}} {"ports":{"443":[]}}`,
		"null":     `{"ports":{"443":null}}`,
	} {
		if _, err := ParseAndValidateConfig([]byte(payload)); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	// 17 entries but only 16 unique secrets: within the image limit.
	secrets := make([]string, 0, 17)
	for i := 0; i < 16; i++ {
		secrets = append(secrets, strings.Repeat("0", 30)+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	secrets = append(secrets, secrets[0])
	payload := `{"ports":{"443":["` + strings.Join(secrets, `","`) + `"]}}`
	if _, err := ParseAndValidateConfig([]byte(payload)); err != nil {
		t.Fatalf("16 unique secrets rejected: %v", err)
	}
}

func TestValidContainerBase(t *testing.T) {
	for _, bad := range []string{"--privileged", "-x", "a b", "a/b", "", strings.Repeat("a", 64)} {
		if ValidContainerBase(bad) {
			t.Errorf("base %q accepted", bad)
		}
	}
	if !ValidContainerBase("mtproxy-official") {
		t.Error("normal base rejected")
	}
}
