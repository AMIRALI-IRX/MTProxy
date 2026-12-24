// Package docker reconciles official MTProxy containers on this node:
// one telegrammessenger/proxy:latest container per port named
// "<base>-<port>", carrying exactly the active secret set, TAG when set,
// stale containers of ours removed, at most 16 secrets per port. Without
// Docker the result is applied:false with the real error — success is
// never faked.
//
// Ownership is deliberately strict: a container is only ever removed,
// restarted or reported as ours when its name is canonical
// ("<base>" or "<base>-<valid port>", no leading zeros) AND it carries
// our label or runs the official image (legacy containers created before
// labels existed). A foreign container that merely shares the name is
// never deleted; apply fails honestly for that port instead.
//
// Only allow-listed, constructed docker CLI arguments are executed;
// nothing from the central panel is ever passed to a shell. Proxy
// secrets travel in a mode-600 env file, never in argv (visible in ps).
package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ProxyImage = "telegrammessenger/proxy:latest"

// ManagedLabel marks containers created by this agent.
const ManagedLabel = "mtproxy.agent=managed"

// MaxSecretsPerPort is the official image limit.
const MaxSecretsPerPort = 16

// MaxPorts bounds an apply_config payload. Distinct proxy ports on one
// node are few in practice (subscriptions share a port, max 16 secrets
// each); this stops a malformed/hostile payload from asking the agent
// to create thousands of containers.
const MaxPorts = 256

// MaxLogLines caps logs_tail in the heartbeat.
const MaxLogLines = 100

// maxLogBytes additionally caps logs_tail size (very long lines).
const maxLogBytes = 32 * 1024

var hex32Re = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// containerBaseRe is the docker container-name charset, conservative:
// must start alphanumeric, then alphanumerics, '_', '.', '-'.
var containerBaseRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// ValidContainerBase reports whether base is safe as a container-name
// prefix (also rejects flag-like values such as "--privileged").
func ValidContainerBase(base string) bool { return containerBaseRe.MatchString(base) }

// ValidProxyPort: 443 or 1024–65535 (same rule as the central panel).
func ValidProxyPort(p int) bool { return p == 443 || (p >= 1024 && p <= 65535) }

// Config is a validated apply_config payload: port -> secrets, plus TAG.
type Config struct {
	Ports map[int][]string
	Tag   string
}

// applyPayload is the wire form: {"ports":{"443":["secret",...]},"tag":"..."}.
type applyPayload struct {
	Ports map[string][]string `json:"ports"`
	Tag   string              `json:"tag"`
}

// ParseAndValidateConfig validates an apply_config payload strictly.
// Error messages never echo secret or tag values.
func ParseAndValidateConfig(payload json.RawMessage) (Config, error) {
	cfg := Config{Ports: map[int][]string{}}
	if len(payload) == 0 || string(payload) == "null" {
		return cfg, fmt.Errorf("apply_config payload is empty")
	}
	var wire applyPayload
	dec := json.NewDecoder(strings.NewReader(string(payload)))
	if err := dec.Decode(&wire); err != nil {
		return cfg, fmt.Errorf("apply_config payload is not valid JSON: %v", err)
	}
	// Reject trailing data after the JSON object: exactly one payload.
	if dec.More() {
		return cfg, fmt.Errorf("apply_config payload has trailing data")
	}
	if wire.Ports == nil {
		return cfg, fmt.Errorf("apply_config payload has no ports object")
	}
	if len(wire.Ports) > MaxPorts {
		return cfg, fmt.Errorf("apply_config payload has %d ports, limit is %d", len(wire.Ports), MaxPorts)
	}
	tag := strings.ToLower(strings.TrimSpace(wire.Tag))
	if tag != "" && !hex32Re.MatchString(tag) {
		return cfg, fmt.Errorf("tag must be empty or 32 hex characters")
	}
	cfg.Tag = tag
	for portStr, secrets := range wire.Ports {
		port, err := strconv.Atoi(strings.TrimSpace(portStr))
		if err != nil || !ValidProxyPort(port) {
			return cfg, fmt.Errorf("invalid proxy port %q (allowed: 443 or 1024-65535)", portStr)
		}
		if _, dup := cfg.Ports[port]; dup {
			return cfg, fmt.Errorf("duplicate proxy port %d", port)
		}
		if secrets == nil {
			return cfg, fmt.Errorf("port %d: secret list is null", port)
		}
		seen := map[string]bool{}
		clean := make([]string, 0, len(secrets))
		for _, secret := range secrets {
			s := strings.ToLower(strings.TrimSpace(secret))
			if !hex32Re.MatchString(s) {
				return cfg, fmt.Errorf("port %d: a secret is not 32 hex characters", port)
			}
			if !seen[s] {
				seen[s] = true
				clean = append(clean, s)
			}
		}
		// The image limit applies to the unique secret set actually used.
		if len(clean) > MaxSecretsPerPort {
			return cfg, fmt.Errorf("port %d: %d secrets exceeds official image limit of %d", port, len(clean), MaxSecretsPerPort)
		}
		sort.Strings(clean)
		cfg.Ports[port] = clean
	}
	return cfg, nil
}

// Hash is the canonical idempotency hash of a validated config: independent
// of map iteration order and secret order, sensitive to any real change.
func (c Config) Hash() string {
	var b strings.Builder
	ports := make([]int, 0, len(c.Ports))
	for p := range c.Ports {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	for _, p := range ports {
		secrets := append([]string(nil), c.Ports[p]...)
		sort.Strings(secrets)
		fmt.Fprintf(&b, "%d=%s;", p, strings.Join(secrets, ","))
	}
	fmt.Fprintf(&b, "tag=%s", c.Tag)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// --- secret redaction -------------------------------------------------------

// Any run of >=32 hex chars is redacted whole, even when glued to other
// word characters (no \b anchors: "x<secret>y" must not leak). An
// optional dd prefix (secure-link form) is redacted with it.
var hexRunRe = regexp.MustCompile(`(?i)(?:dd)?[0-9a-f]{32,}`)

// Redact removes proxy secrets and tags (any >=32-hex run, optionally
// dd-prefixed) from text destined for logs or the central panel.
func Redact(s string) string {
	return hexRunRe.ReplaceAllString(s, "••••••••")
}

// --- engine -----------------------------------------------------------------

// Engine shells out to the docker CLI with constructed arguments only.
type Engine struct {
	Base string // e.g. mtproxy-official
	mu   sync.Mutex
	// verifyWindow bounds how long Apply/RestartAll wait for a started
	// container to prove it stays running (docker run -d alone succeeds
	// even when the proxy exits a second later).
	verifyWindow time.Duration
}

func NewEngine(base string) *Engine {
	if base == "" {
		base = "mtproxy-official"
	}
	return &Engine{Base: base, verifyWindow: 3 * time.Second}
}

func (e *Engine) ContainerName(port int) string {
	return fmt.Sprintf("%s-%d", e.Base, port)
}

// Available reports whether the docker CLI exists on this host.
func (e *Engine) Available() bool {
	_, err := exec.LookPath("docker")
	return err == nil
}

func runDocker(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "docker", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// containerInfo is one row of `docker ps -a`.
type containerInfo struct {
	Name    string
	State   string
	Image   string
	Labels  string
	Running bool
}

// isOfficialImage accepts the official image reference (with or without
// tag/digest). A bare image ID is not accepted: it cannot be told apart
// from a foreign image, and labelled containers are recognised anyway.
func isOfficialImage(image string) bool {
	image = strings.TrimSpace(image)
	return image == "telegrammessenger/proxy" ||
		strings.HasPrefix(image, "telegrammessenger/proxy:") ||
		strings.HasPrefix(image, "telegrammessenger/proxy@")
}

func (c containerInfo) hasManagedLabel() bool {
	for _, label := range strings.Split(c.Labels, ",") {
		if strings.TrimSpace(label) == ManagedLabel {
			return true
		}
	}
	return false
}

// canonicalName reports whether name is exactly the base or
// base-<valid port> with no leading zeros or other decoration.
func (e *Engine) canonicalName(name string) bool {
	if name == e.Base {
		return true
	}
	port := e.portOf(name)
	return ValidProxyPort(port) && name == e.ContainerName(port)
}

// isOurs reports whether a container belongs to this agent and may be
// removed/restarted/reported: canonical name AND (our label OR the
// official image, for pre-label legacy containers).
func (e *Engine) isOurs(c containerInfo) bool {
	return e.canonicalName(c.Name) && (c.hasManagedLabel() || isOfficialImage(c.Image))
}

// portOf extracts the port suffix from one of our container names (0 if none).
func (e *Engine) portOf(name string) int {
	if strings.HasPrefix(name, e.Base+"-") {
		port, err := strconv.Atoi(strings.TrimPrefix(name, e.Base+"-"))
		if err == nil {
			return port
		}
	}
	return 0
}

// listContainers returns every container (running or not) with the fields
// ownership decisions need.
func (e *Engine) listContainers(ctx context.Context) ([]containerInfo, error) {
	out, err := runDocker(ctx, 15*time.Second, "ps", "-a",
		"--format", "{{.Names}}\t{{.State}}\t{{.Image}}\t{{.Labels}}")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Redact(out), err)
	}
	containers := []containerInfo{}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		c := containerInfo{Name: strings.TrimSpace(parts[0])}
		if len(parts) > 1 {
			c.State = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			c.Image = strings.TrimSpace(parts[2])
		}
		if len(parts) > 3 {
			c.Labels = strings.TrimSpace(parts[3])
		}
		c.Running = c.State == "running"
		containers = append(containers, c)
	}
	sort.Slice(containers, func(i, j int) bool { return containers[i].Name < containers[j].Name })
	return containers, nil
}

// listOurContainers returns only containers we own (see isOurs).
func (e *Engine) listOurContainers(ctx context.Context) ([]containerInfo, error) {
	all, err := e.listContainers(ctx)
	if err != nil {
		return nil, err
	}
	ours := []containerInfo{}
	for _, c := range all {
		if e.isOurs(c) {
			ours = append(ours, c)
		}
	}
	return ours, nil
}

// MatchesConfig reports whether the live containers already are exactly
// the desired set: every desired port has our container running, and no
// other container of ours exists (running or stopped). Used to make
// idempotent re-apply honest: state alone never proves containers exist.
func (e *Engine) MatchesConfig(ctx context.Context, cfg Config) bool {
	if !e.Available() {
		return false
	}
	ours, err := e.listOurContainers(ctx)
	if err != nil {
		return false
	}
	desired := map[string]bool{}
	for port, secrets := range cfg.Ports {
		if len(secrets) > 0 {
			desired[e.ContainerName(port)] = true
		}
	}
	if len(ours) != len(desired) {
		return false
	}
	for _, c := range ours {
		if !desired[c.Name] || !c.Running {
			return false
		}
	}
	return true
}

// ensureImage makes sure the official image is present BEFORE any
// existing container is touched, so a slow/failed first pull never
// takes a working proxy down. An already-present image is used as-is
// (no surprise update on every apply).
func (e *Engine) ensureImage(ctx context.Context) error {
	if _, err := runDocker(ctx, 15*time.Second, "image", "inspect", ProxyImage); err == nil {
		return nil
	}
	out, err := runDocker(ctx, 10*time.Minute, "pull", ProxyImage)
	if err != nil {
		return fmt.Errorf("pull %s: %s (%w)", ProxyImage, Redact(out), err)
	}
	return nil
}

// writeEnvFile writes SECRET/TAG to a mode-600 temp file for
// `docker run --env-file`, keeping secrets out of argv/ps. Caller removes.
func writeEnvFile(secrets []string, tag string) (string, error) {
	f, err := os.CreateTemp("", "mtproxy-agent-env-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	fail := func(err error) (string, error) {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := fmt.Fprintf(f, "SECRET=%s\n", strings.Join(secrets, ",")); err != nil {
		return fail(err)
	}
	if tag != "" {
		if _, err := fmt.Fprintf(f, "TAG=%s\n", tag); err != nil {
			return fail(err)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

// verifyRunning waits until the container is running and proves it
// stays up (same StartedAt/RestartCount across a re-check), or proves
// it exited. A container still "created"/"restarting" at the deadline
// is a failure, not a success: applied must mean actually serving.
func (e *Engine) verifyRunning(ctx context.Context, name string) error {
	deadline := time.Now().Add(e.verifyWindow)
	var firstRunning string
	for {
		out, err := runDocker(ctx, 15*time.Second, "inspect",
			"--format", "{{.State.Status}} {{.State.ExitCode}} {{.RestartCount}} {{.State.StartedAt}}", name)
		if err != nil {
			return fmt.Errorf("inspect %s: %s (%w)", name, Redact(out), err)
		}
		fields := strings.Fields(out)
		status := ""
		if len(fields) > 0 {
			status = fields[0]
		}
		switch status {
		case "running":
			if firstRunning == "" {
				firstRunning = out
			} else if out == firstRunning {
				return nil // same start, still running after a re-check
			} else {
				firstRunning = out // restarted under us; re-verify
			}
		case "exited", "dead":
			logs, _ := runDocker(ctx, 15*time.Second, "logs", "--tail", "20", name)
			detail := fmt.Sprintf("container %s %s (%s)", name, status, out)
			if tail := TailLines(Redact(logs), 5); tail != "" {
				detail += ": " + strings.ReplaceAll(tail, "\n", " | ")
			}
			return fmt.Errorf("%s", detail)
		}
		if !time.Now().Before(deadline) {
			if status == "running" {
				return nil
			}
			return fmt.Errorf("container %s did not reach running state (status %q)", name, status)
		}
		wait := 250 * time.Millisecond
		if status == "running" {
			wait = 750 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// ApplyResult mirrors the backend result shape.
type ApplyResult struct {
	Applied     bool
	FailedPorts []int
	Detail      string
}

// Apply reconciles containers to the desired config. Ports with zero
// secrets get no container; stale containers of ours are removed.
func (e *Engine) Apply(ctx context.Context, cfg Config) ApplyResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := ApplyResult{Applied: true, FailedPorts: []int{}}
	if !e.Available() {
		return ApplyResult{Applied: false, FailedPorts: portsOf(cfg.Ports),
			Detail: "docker CLI not found on this host; proxy containers were not changed"}
	}
	details := []string{}

	all, err := e.listContainers(ctx)
	if err != nil {
		res.Applied = false
		res.Detail = "docker ps failed: " + Redact(err.Error())
		return res
	}
	byName := map[string]containerInfo{}
	for _, c := range all {
		byName[c.Name] = c
	}
	desiredNames := map[string]bool{}
	for port, secrets := range cfg.Ports {
		if len(secrets) > 0 {
			desiredNames[e.ContainerName(port)] = true
		}
	}

	// A foreign container squatting on a desired name is never deleted:
	// that port fails honestly, other ports still reconcile.
	blocked := map[int]bool{}
	for _, port := range portsOf(cfg.Ports) {
		if len(cfg.Ports[port]) == 0 {
			continue
		}
		if existing, ok := byName[e.ContainerName(port)]; ok && !e.isOurs(existing) {
			blocked[port] = true
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf(
				"port %d: container name %s is taken by a foreign container (image %s); refusing to delete it",
				port, existing.Name, existing.Image))
		}
	}

	// Pull first: never remove a working proxy for an image we cannot get.
	if len(desiredNames) > len(blocked) {
		if err := e.ensureImage(ctx); err != nil {
			res.Applied = false
			res.Detail = Redact(err.Error()) + "; existing containers were not changed"
			return res
		}
	}

	// Remove stale containers of ours (real secret revocation).
	for _, c := range all {
		if !e.isOurs(c) || desiredNames[c.Name] {
			continue
		}
		if out, err := runDocker(ctx, 30*time.Second, "rm", "-f", c.Name); err != nil {
			res.Applied = false
			details = append(details, fmt.Sprintf("remove %s: %s %v", c.Name, Redact(out), err))
		}
	}

	for _, port := range portsOf(cfg.Ports) {
		secrets := cfg.Ports[port]
		if len(secrets) == 0 || blocked[port] {
			continue
		}
		if err := ctx.Err(); err != nil {
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf("port %d: %v", port, err))
			continue
		}
		if len(secrets) > MaxSecretsPerPort {
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf("port %d: %d secrets exceeds official image limit of %d", port, len(secrets), MaxSecretsPerPort))
			continue
		}
		name := e.ContainerName(port)
		// Recreate from scratch so the secret set is exact (real revocation).
		if existing, ok := byName[name]; ok && e.isOurs(existing) {
			if out, err := runDocker(ctx, 30*time.Second, "rm", "-f", name); err != nil {
				res.Applied = false
				res.FailedPorts = append(res.FailedPorts, port)
				details = append(details, fmt.Sprintf("port %d: remove old container: %s (%v)", port, Redact(out), err))
				continue
			}
		}
		envFile, err := writeEnvFile(secrets, cfg.Tag)
		if err != nil {
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf("port %d: write env file: %v", port, err))
			continue
		}
		args := []string{
			"run", "-d",
			"--name", name,
			"--label", ManagedLabel,
			"--restart", "unless-stopped",
			// Bounded logs: an unbounded json-file log fills the node disk.
			"--log-driver", "json-file",
			"--log-opt", "max-size=10m",
			"--log-opt", "max-file=3",
			"-p", fmt.Sprintf("%d:443", port),
			"--env-file", envFile,
			ProxyImage,
		}
		out, runErr := runDocker(ctx, 120*time.Second, args...)
		os.Remove(envFile)
		if runErr != nil {
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf("port %d: %s (%v)", port, Redact(out), runErr))
			continue
		}
		if err := e.verifyRunning(ctx, name); err != nil {
			res.Applied = false
			res.FailedPorts = append(res.FailedPorts, port)
			details = append(details, fmt.Sprintf("port %d: %s", port, Redact(err.Error())))
		}
	}
	if len(details) == 0 {
		if len(desiredNames) == 0 {
			res.Detail = "no active proxies; no container running (idle by design)"
		} else {
			res.Detail = "containers reconciled with active secret set"
		}
	} else {
		res.Detail = strings.Join(details, "; ")
	}
	return res
}

func portsOf(m map[int][]string) []int {
	ports := make([]int, 0, len(m))
	for p := range m {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}

// StopAll removes all our containers.
func (e *Engine) StopAll(ctx context.Context) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.Available() {
		return "", fmt.Errorf("docker CLI not found; nothing was stopped")
	}
	ours, err := e.listOurContainers(ctx)
	if err != nil {
		return "", err
	}
	removed := []string{}
	for _, c := range ours {
		out, err := runDocker(ctx, 30*time.Second, "rm", "-f", c.Name)
		if err != nil {
			return strings.Join(removed, "; "), fmt.Errorf("remove %s: %s (%w)", c.Name, Redact(out), err)
		}
		removed = append(removed, c.Name+" removed")
	}
	if len(removed) == 0 {
		return "no proxy container was running", nil
	}
	return strings.Join(removed, "; "), nil
}

// RestartAll restarts our existing containers and verifies each one is
// actually running afterwards. The agent deliberately does not persist
// proxy secrets, so with no container present there is nothing to
// restart and that is reported as a real failure, not faked.
func (e *Engine) RestartAll(ctx context.Context) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.Available() {
		return "", fmt.Errorf("docker CLI not found; nothing was restarted")
	}
	ours, err := e.listOurContainers(ctx)
	if err != nil {
		return "", err
	}
	if len(ours) == 0 {
		return "", fmt.Errorf("no proxy container exists to restart; apply a config first")
	}
	restarted := []string{}
	for _, c := range ours {
		out, err := runDocker(ctx, 60*time.Second, "restart", c.Name)
		if err != nil {
			return strings.Join(restarted, "; "), fmt.Errorf("restart %s: %s (%w)", c.Name, Redact(out), err)
		}
		if err := e.verifyRunning(ctx, c.Name); err != nil {
			return strings.Join(restarted, "; "), fmt.Errorf("restart %s: %s", c.Name, Redact(err.Error()))
		}
		restarted = append(restarted, c.Name+" restarted")
	}
	return strings.Join(restarted, "; "), nil
}

// --- heartbeat status -------------------------------------------------------

// ContainerStatus is one entry of proxy.containers.
type ContainerStatus struct {
	Name    string `json:"name"`
	Port    int    `json:"port"`
	Running bool   `json:"running"`
}

// PortTraffic is one entry of proxy.port_traffic.
type PortTraffic struct {
	Port   int     `json:"port"`
	NetIn  int64   `json:"net_in"`
	NetOut int64   `json:"net_out"`
	CPU    float64 `json:"cpu"`
	Mem    float64 `json:"mem"`
}

// Status is the heartbeat proxy object.
type Status struct {
	DockerAvailable bool              `json:"docker_available"`
	Running         bool              `json:"running"`
	Containers      []ContainerStatus `json:"containers"`
	PortTraffic     []PortTraffic     `json:"port_traffic"`
	LogsTail        string            `json:"logs_tail"`
}

// Status collects container state, per-port traffic and the redacted log
// tail in one container listing. Without Docker (or with no running
// container) logs_tail is "".
func (e *Engine) Status(ctx context.Context) Status {
	st := Status{
		DockerAvailable: false,
		Containers:      []ContainerStatus{},
		PortTraffic:     []PortTraffic{},
		LogsTail:        "",
	}
	if !e.Available() {
		return st
	}

	// docker_available must mean the daemon answers, not just that the CLI
	// exists: a dead daemon reports unavailable so the node turns unhealthy.
	all, err := e.listContainers(ctx)
	if err != nil {
		return st
	}
	st.DockerAvailable = true
	ours := []containerInfo{}
	for _, c := range all {
		if !e.isOurs(c) {
			continue
		}
		ours = append(ours, c)
		st.Containers = append(st.Containers, ContainerStatus{
			Name: c.Name, Port: e.portOf(c.Name), Running: c.Running,
		})
		if c.Running {
			st.Running = true
		}
	}

	if traffic, err := e.portTraffic(ctx, ours); err == nil {
		st.PortTraffic = traffic
	}
	st.LogsTail = e.logsTail(ctx, ours)
	return st
}

type dockerStatsJSON struct {
	Name    string `json:"Name"`
	CPUPerc string `json:"CPUPerc"`
	MemPerc string `json:"MemPerc"`
	NetIO   string `json:"NetIO"`
}

func (e *Engine) portTraffic(ctx context.Context, ours []containerInfo) ([]PortTraffic, error) {
	allowed := map[string]bool{}
	for _, c := range ours {
		allowed[c.Name] = true
	}
	if len(allowed) == 0 {
		return []PortTraffic{}, nil
	}
	out, err := runDocker(ctx, 20*time.Second, "stats", "--no-stream", "--format", "{{json .}}")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Redact(out), err)
	}
	traffic := []PortTraffic{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw dockerStatsJSON
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		if !allowed[raw.Name] {
			continue
		}
		pt := PortTraffic{
			Port: e.portOf(raw.Name),
			CPU:  parsePercent(raw.CPUPerc),
			Mem:  parsePercent(raw.MemPerc),
		}
		if parts := strings.Split(raw.NetIO, "/"); len(parts) == 2 {
			pt.NetIn = ParseBytes(strings.TrimSpace(parts[0]))
			pt.NetOut = ParseBytes(strings.TrimSpace(parts[1]))
		}
		traffic = append(traffic, pt)
	}
	sort.Slice(traffic, func(i, j int) bool { return traffic[i].Port < traffic[j].Port })
	return traffic, nil
}

// logsTail returns the last MaxLogLines lines of the first running proxy
// container (by name), secrets redacted; "" when none is running.
func (e *Engine) logsTail(ctx context.Context, ours []containerInfo) string {
	names := []string{}
	for _, c := range ours {
		if c.Running {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	logs, err := runDocker(ctx, 15*time.Second, "logs", "--tail", strconv.Itoa(MaxLogLines), names[0])
	if err != nil && logs == "" {
		return ""
	}
	return TailLines(Redact(logs), MaxLogLines)
}

// TailLines keeps at most the last n lines and caps total size.
func TailLines(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxLogBytes {
		out = out[len(out)-maxLogBytes:]
		if idx := strings.Index(out, "\n"); idx >= 0 {
			out = out[idx+1:]
		}
		// Never split a UTF-8 rune at the cut point.
		out = strings.ToValidUTF8(out, "")
	}
	return out
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

// ParseBytes parses docker's human sizes ("1.2kB", "3.4MiB", "0B").
// Negative, non-finite or overflowing values yield 0, never a wrapped
// negative counter.
func ParseBytes(s string) int64 {
	if s == "" {
		return 0
	}
	units := []struct {
		suffix string
		mult   float64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if len(s) > len(u.suffix) && strings.HasSuffix(s, u.suffix) {
			v, err := strconv.ParseFloat(s[:len(s)-len(u.suffix)], 64)
			if err != nil {
				return 0
			}
			return clampBytes(v * u.mult)
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return clampBytes(v)
}

func clampBytes(v float64) int64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	if v >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(v)
}
