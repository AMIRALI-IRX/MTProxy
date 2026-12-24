// mtproxy-agent: node agent for the MTProxy panel (multi-node, v0.0.1).
//
// Registers once with a one-time token, then heartbeats with real host
// metrics + proxy status and polls for the only three commands it will
// ever execute: apply_config, restart_proxy, stop_proxy. There is no
// free-form shell or arbitrary command execution path. All post-register
// requests are Ed25519-signed; the key rotates automatically every 24h.
//
// Configuration is environment-only (see node/agent/README.md). Logs are
// structured JSON on stdout and never contain tokens, keys or secrets.
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mtproxy-agent/internal/client"
	"mtproxy-agent/internal/docker"
	"mtproxy-agent/internal/metrics"
	"mtproxy-agent/internal/state"
)

const Version = "0.0.1"

const (
	commandPollInterval = 5 * time.Second
	keyRotationInterval = 24 * time.Hour
	rotationRetryDelay  = time.Hour
	maxBackoff          = 5 * time.Minute
)

type config struct {
	centralURLRaw    string
	allowInsecure    bool
	registrationTok  string
	stateDir         string
	containerBase    string
	heartbeatSeconds int
}

func loadConfig() (config, error) {
	cfg := config{
		centralURLRaw:    os.Getenv("CENTRAL_URL"),
		allowInsecure:    strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_INSECURE_HTTP")), "true"),
		registrationTok:  os.Getenv("REGISTRATION_TOKEN"),
		stateDir:         envOr("STATE_DIR", "/var/lib/mtproxy-agent"),
		containerBase:    envOr("MTPROXY_CONTAINER", "mtproxy-official"),
		heartbeatSeconds: 15,
	}
	if !docker.ValidContainerBase(cfg.containerBase) {
		return cfg, fmt.Errorf("MTPROXY_CONTAINER %q is not a valid container name base", cfg.containerBase)
	}
	if raw := strings.TrimSpace(os.Getenv("HEARTBEAT_SECONDS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 5 || n > 3600 {
			return cfg, fmt.Errorf("HEARTBEAT_SECONDS %q is invalid (allowed: 5-3600)", raw)
		}
		cfg.heartbeatSeconds = n
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type agent struct {
	log       *slog.Logger
	cfg       config
	st        *state.State
	client    *client.Client
	engine    *docker.Engine
	collector *metrics.Collector

	heartbeatInterval time.Duration
	// heartbeatWake interrupts heartbeat backoff after an identity
	// change (key promotion), so recovery is not delayed by backoff
	// accumulated while the old key was being rejected.
	heartbeatWake chan struct{}
}

func main() {
	// --version lets installers verify the binary runs on this arch
	// before wiring it into systemd. Unknown arguments are an error:
	// silently starting the agent on a typo'd flag hides mistakes.
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--version", "-version", "version":
			fmt.Println("mtproxy-agent", Version)
			return
		case "--help", "-h", "help":
			fmt.Println("mtproxy-agent", Version)
			fmt.Println("usage: mtproxy-agent [--version]  (configuration is environment-only; see node/agent/README.md)")
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown argument %q (try --help)\n", arg)
			os.Exit(2)
		}
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("agent stopped with error", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	centralURL, err := client.ValidateCentralURL(cfg.centralURLRaw, cfg.allowInsecure)
	if err != nil {
		return err
	}
	st, err := state.Load(cfg.stateDir)
	if err != nil {
		return err
	}
	a := &agent{
		log:               log,
		cfg:               cfg,
		st:                st,
		client:            client.New(centralURL, Version),
		engine:            docker.NewEngine(cfg.containerBase),
		collector:         metrics.NewCollector(),
		heartbeatInterval: time.Duration(cfg.heartbeatSeconds) * time.Second,
		heartbeatWake:     make(chan struct{}, 1),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	log.Info("mtproxy-agent starting",
		"version", Version,
		"central", centralURL.Scheme+"://"+centralURL.Host,
		"state_dir", cfg.stateDir,
		"container_base", cfg.containerBase,
		"registered", st.Registered(),
	)

	if !st.Registered() {
		if err := a.register(ctx); err != nil {
			if errors.Is(err, context.Canceled) {
				log.Info("shutdown during registration")
				return nil
			}
			return err
		}
	}
	key, err := st.Key()
	if err != nil {
		return err
	}
	a.client.SetIdentity(st.NodeID, key)
	if st.LastKeyRotationUnix == 0 {
		st.LastKeyRotationUnix = time.Now().Unix()
		if err := st.Save(); err != nil {
			log.Warn("could not persist key rotation timestamp", "error", err.Error())
		}
	}
	log.Info("agent registered", "node_id", st.NodeID, "node_name", st.NodeName,
		"heartbeat_seconds", int(a.heartbeatInterval.Seconds()))

	a.loop(ctx)
	log.Info("agent shut down gracefully")
	return nil
}

// register retries with exponential backoff + jitter until the central
// panel accepts the one-time token (or shutdown). A rejected/used token
// therefore never causes a crash loop; it logs a clear error and waits.
func (a *agent) register(ctx context.Context) error {
	pub, err := a.st.PublicKeyBase64()
	if err != nil {
		return err
	}
	hostname, _ := os.Hostname()
	if strings.TrimSpace(a.cfg.registrationTok) == "" {
		// Environment cannot change without a restart, so retrying
		// forever would only look "running" while never registering.
		return fmt.Errorf("not registered and REGISTRATION_TOKEN is empty; create a node in the central panel, set REGISTRATION_TOKEN, then restart the agent")
	}
	attempt := 0
	for {
		{
			resp, err := a.client.Register(ctx, client.RegisterRequest{
				RegistrationToken: a.cfg.registrationTok,
				AgentVersion:      Version,
				OS:                runtime.GOOS + "/" + runtime.GOARCH,
				Hostname:          hostname,
				PublicKey:         pub,
			})
			if err == nil {
				a.st.NodeID = resp.NodeID.String()
				a.st.NodeName = resp.NodeName
				a.st.LastKeyRotationUnix = time.Now().Unix()
				if resp.HeartbeatIntervalSeconds >= 5 && resp.HeartbeatIntervalSeconds <= 3600 {
					a.heartbeatInterval = time.Duration(resp.HeartbeatIntervalSeconds) * time.Second
				}
				if resp.MinAgentVersion != "" && versionLess(Version, resp.MinAgentVersion) {
					a.log.Warn("agent version is below the central minimum; upgrade the agent",
						"agent_version", Version, "min_agent_version", resp.MinAgentVersion)
				}
				if err := a.st.Save(); err != nil {
					return err
				}
				// Token is one-time and is never persisted; drop it from memory.
				a.cfg.registrationTok = ""
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			a.log.Error("registration failed; will retry with backoff (token may be used/invalid — issue a new one in the central panel if this persists)",
				"error", err.Error(), "attempt", attempt+1)
		}
		attempt++
		if err := sleepCtx(ctx, backoff(attempt)); err != nil {
			return err
		}
	}
}

// loop runs heartbeat in its own goroutine: applying a config can take
// minutes (image pull, many ports) and must not starve heartbeats —
// the panel marks a node offline after ~45s without one. Command
// execution and key rotation stay on the main goroutine, so state-file
// writes never race; the client and metrics collector are internally
// synchronised, and docker CLI calls are safe concurrently.
func (a *agent) loop(ctx context.Context) {
	notify := make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.heartbeatLoop(ctx, notify)
	}()
	defer wg.Wait()

	pollTimer := time.NewTimer(0)
	defer pollTimer.Stop()
	rotationTimer := time.NewTimer(time.Until(a.nextRotationTime()))
	defer rotationTimer.Stop()
	pollFailures := 0

	resetTimer := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-notify:
			// Heartbeat says commands are pending: poll now, unless a
			// poll is already due imminently (timer will fire anyway).
			resetTimer(pollTimer, 0)
		case <-pollTimer.C:
			lastRotation := a.st.LastKeyRotationUnix
			err := a.pollCommands(ctx)
			if ctx.Err() != nil {
				return
			}
			if a.st.LastKeyRotationUnix != lastRotation {
				// Pending-key promotion during poll moved the rotation
				// deadline; do not rotate again an hour later.
				resetTimer(rotationTimer, time.Until(a.nextRotationTime()))
			}
			if err != nil {
				pollFailures++
				delay := backoff(pollFailures)
				a.log.Warn("command poll failed; backing off", "error", err.Error(),
					"retry_in_seconds", int(delay.Seconds()))
				resetTimer(pollTimer, delay)
			} else {
				pollFailures = 0
				resetTimer(pollTimer, commandPollInterval)
			}
		case <-rotationTimer.C:
			if a.rotateKey(ctx) {
				resetTimer(rotationTimer, time.Until(a.nextRotationTime()))
			} else {
				if ctx.Err() != nil {
					return
				}
				resetTimer(rotationTimer, rotationRetryDelay)
			}
		}
	}
}

// heartbeatLoop sends heartbeats forever, backing off (from completion
// time, not start time — a 30s timeout must not make the retry
// immediate) on failure.
func (a *agent) heartbeatLoop(ctx context.Context, notify chan<- struct{}) {
	failures := 0
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.heartbeatWake:
			failures = 0
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(0)
			continue
		case <-timer.C:
		}
		pending, err := a.heartbeat(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			failures++
			delay := backoff(failures)
			a.log.Warn("heartbeat failed; backing off", "error", err.Error(),
				"retry_in_seconds", int(delay.Seconds()))
			timer.Reset(delay)
			continue
		}
		failures = 0
		if pending > 0 {
			select {
			case notify <- struct{}{}:
			default:
			}
		}
		timer.Reset(a.heartbeatInterval)
	}
}

func (a *agent) heartbeat(ctx context.Context) (commandsPending int, err error) {
	resp, err := a.client.Heartbeat(ctx, client.HeartbeatRequest{
		AgentVersion: Version,
		Metrics:      a.collector.Collect(),
		Proxy:        a.engine.Status(ctx),
	})
	if err != nil {
		return 0, err
	}
	return resp.CommandsPending, nil
}

// setIdentity swaps the signing key and wakes the heartbeat loop so it
// retries immediately instead of sitting in accumulated backoff.
func (a *agent) setIdentity(key ed25519.PrivateKey) {
	a.client.SetIdentity(a.st.NodeID, key)
	if a.heartbeatWake != nil {
		select {
		case a.heartbeatWake <- struct{}{}:
		default:
		}
	}
}

// pollCommands fetches and executes pending commands, resolving a
// pending rotation key if the current key is rejected.
func (a *agent) pollCommands(ctx context.Context) error {
	err := a.pollOnce(ctx)
	if err == nil {
		// Current key proven good: a stored pending key was never
		// accepted by central (crash before the rotate call landed),
		// so it can be discarded.
		if a.st.PendingPrivateKey != "" {
			a.st.SetPendingKey(nil)
			a.saveState(a.log)
			a.log.Info("discarded pending key; current key still accepted")
		}
		return nil
	}
	if !client.IsUnauthorized(err) {
		return err
	}
	pending, ok, kerr := a.st.PendingKey()
	if kerr != nil || !ok {
		return err
	}
	// Central may have accepted the rotation while the response (or
	// this process) was lost. Try the pending key once.
	a.log.Warn("current key rejected; trying pending rotation key")
	a.setIdentity(pending)
	if err2 := a.pollOnce(ctx); err2 != nil {
		if old, kerr2 := a.st.Key(); kerr2 == nil {
			a.setIdentity(old)
		}
		return err2
	}
	a.st.SetKey(pending)
	a.st.SetPendingKey(nil)
	a.st.LastKeyRotationUnix = time.Now().Unix()
	a.saveState(a.log)
	a.log.Info("pending rotation key promoted; credential recovered")
	return nil
}

func (a *agent) pollOnce(ctx context.Context) error {
	commands, err := a.client.Commands(ctx)
	if err != nil {
		return err
	}
	sortCommands(commands)

	// Coalesce: a later valid apply_config supersedes every earlier
	// apply/stop/restart in the same batch (e.g. queued while the node
	// was offline). Executing the stale ones first would briefly
	// revive revoked secrets and rebuild containers repeatedly.
	lastApply := -1
	for i, cmd := range commands {
		if cmd.Type == client.CommandApplyConfig && cmd.ID.String() != "" {
			if _, err := docker.ParseAndValidateConfig(cmd.Payload); err == nil {
				lastApply = i
			}
		}
	}

	var superseded []client.Command
	for i, cmd := range commands {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if cmd.ID.String() == "" {
			a.log.Warn("command with empty id skipped", "command_type", cmd.Type)
			continue
		}
		if i < lastApply && isSupersedable(cmd.Type) &&
			!a.st.HasCommand(cmd.ID.String()) && !a.st.HasFailedCommand(cmd.ID.String()) {
			superseded = append(superseded, cmd)
			continue
		}
		status, _ := a.execute(ctx, cmd)
		if i == lastApply && len(superseded) > 0 {
			for _, old := range superseded {
				if status == "applied" {
					a.st.RememberCommand(old.ID.String())
					a.report(ctx, old, "applied",
						"superseded by newer apply_config "+cmd.ID.String(), a.st.AppliedConfigVersion)
				} else {
					// Remembered as terminally failed so a redelivery
					// never re-executes the stale config.
					a.st.RememberFailedCommand(old.ID.String())
					a.report(ctx, old, "failed",
						"superseded by newer apply_config "+cmd.ID.String()+" which failed",
						a.st.AppliedConfigVersion)
				}
			}
			a.saveState(a.log)
			superseded = nil
		}
	}
	return nil
}

func isSupersedable(cmdType string) bool {
	switch cmdType {
	case client.CommandApplyConfig, client.CommandRestartProxy, client.CommandStopProxy:
		return true
	}
	return false
}

// sortCommands orders by numeric command id (monotonic in the panel DB)
// when available, falling back to parsed creation time. Lexical
// timestamp sorting misorders fractional-second RFC3339 values.
func sortCommands(commands []client.Command) {
	sort.SliceStable(commands, func(i, j int) bool {
		idi, erri := strconv.ParseInt(commands[i].ID.String(), 10, 64)
		idj, errj := strconv.ParseInt(commands[j].ID.String(), 10, 64)
		if erri == nil && errj == nil {
			return idi < idj
		}
		ti, erri := time.Parse(time.RFC3339Nano, commands[i].CreatedAt)
		tj, errj := time.Parse(time.RFC3339Nano, commands[j].CreatedAt)
		if erri == nil && errj == nil {
			return ti.Before(tj)
		}
		return commands[i].CreatedAt < commands[j].CreatedAt
	})
}

// execute runs one allow-listed command, always reports its result,
// and returns the outcome ("applied"/"failed", detail).
func (a *agent) execute(ctx context.Context, cmd client.Command) (string, string) {
	id := cmd.ID.String()
	log := a.log.With("command_id", id, "command_type", cmd.Type, "config_version", cmd.ConfigVersion)

	// Terminally failed before (superseded/invalid): re-report the
	// failure, never re-execute — a stale config must not revive.
	if a.st.HasFailedCommand(id) {
		log.Info("command already terminally failed; re-reporting result")
		a.report(ctx, cmd, "failed", "already failed (terminal)", a.st.AppliedConfigVersion)
		return "failed", "already failed (terminal)"
	}

	// Already applied earlier (e.g. result report was lost): re-report
	// success — but only if live containers still match that outcome.
	// State alone does not prove containers exist (docker prune, host
	// rebuild, manual removal); if they do not match, fall through and
	// actually reconcile.
	if a.st.HasCommand(id) && a.outcomeStillLive(ctx, cmd) {
		log.Info("command already applied; re-reporting result")
		a.report(ctx, cmd, "applied", "already applied (idempotent)", a.st.AppliedConfigVersion)
		return "applied", "already applied (idempotent)"
	}

	switch cmd.Type {
	case client.CommandApplyConfig:
		if cmd.ConfigVersion < 0 {
			log.Warn("apply_config with negative config_version rejected")
			a.st.RememberFailedCommand(id)
			a.saveState(log)
			a.report(ctx, cmd, "failed", "invalid config_version", a.st.AppliedConfigVersion)
			return "failed", "invalid config_version"
		}
		cfg, err := docker.ParseAndValidateConfig(cmd.Payload)
		if err != nil {
			log.Warn("apply_config payload rejected", "error", err.Error())
			a.st.RememberFailedCommand(id)
			a.saveState(log)
			a.report(ctx, cmd, "failed", "invalid config: "+err.Error(), a.st.AppliedConfigVersion)
			return "failed", "invalid config: " + err.Error()
		}
		hash := cfg.Hash()
		if a.st.AppliedConfigHash != "" && hash == a.st.AppliedConfigHash &&
			a.engine.MatchesConfig(ctx, cfg) {
			// Same desired state already live (any version): skip the
			// rebuild, just advance the recorded version.
			log.Info("apply_config identical to live config; skipping container rebuild")
			a.st.AppliedConfigVersion = cmd.ConfigVersion
			a.st.RememberCommand(id)
			a.saveState(log)
			a.report(ctx, cmd, "applied", "config already applied (idempotent)", cmd.ConfigVersion)
			return "applied", "config already applied (idempotent)"
		}
		result := a.engine.Apply(ctx, cfg)
		if !result.Applied {
			log.Error("apply_config failed", "detail", result.Detail)
			a.report(ctx, cmd, "failed", result.Detail, a.st.AppliedConfigVersion)
			return "failed", result.Detail
		}
		a.st.AppliedConfigVersion = cmd.ConfigVersion
		a.st.AppliedConfigHash = hash
		a.st.RememberCommand(id)
		a.saveState(log)
		log.Info("apply_config applied", "ports", len(cfg.Ports))
		a.report(ctx, cmd, "applied", result.Detail, cmd.ConfigVersion)
		return "applied", result.Detail

	case client.CommandRestartProxy:
		detail, err := a.engine.RestartAll(ctx)
		if err != nil {
			log.Error("restart_proxy failed", "error", err.Error())
			a.report(ctx, cmd, "failed", err.Error(), a.st.AppliedConfigVersion)
			return "failed", err.Error()
		}
		a.st.RememberCommand(id)
		a.saveState(log)
		log.Info("restart_proxy applied")
		a.report(ctx, cmd, "applied", detail, a.st.AppliedConfigVersion)
		return "applied", detail

	case client.CommandStopProxy:
		detail, err := a.engine.StopAll(ctx)
		if err != nil {
			log.Error("stop_proxy failed", "error", err.Error())
			a.report(ctx, cmd, "failed", err.Error(), a.st.AppliedConfigVersion)
			return "failed", err.Error()
		}
		// Containers are gone: forget the applied hash so a later
		// apply_config (even with the same version) rebuilds them.
		a.st.AppliedConfigHash = ""
		a.st.RememberCommand(id)
		a.saveState(log)
		log.Info("stop_proxy applied")
		a.report(ctx, cmd, "applied", detail, a.st.AppliedConfigVersion)
		return "applied", detail

	default:
		log.Warn("unsupported command type rejected")
		a.st.RememberFailedCommand(id)
		a.saveState(log)
		a.report(ctx, cmd, "failed", "unsupported command type", a.st.AppliedConfigVersion)
		return "failed", "unsupported command type"
	}
}

// outcomeStillLive verifies a previously applied command's outcome
// against live containers before re-reporting success on redelivery.
func (a *agent) outcomeStillLive(ctx context.Context, cmd client.Command) bool {
	switch cmd.Type {
	case client.CommandApplyConfig:
		cfg, err := docker.ParseAndValidateConfig(cmd.Payload)
		if err != nil {
			return true // was applied before; payload unchanged
		}
		// Only trust it if this config is still the recorded applied
		// one and its containers are actually running. An older
		// apply redelivered after a newer one must not rebuild the
		// old config: report applied (superseded in effect) instead.
		if cfg.Hash() != a.st.AppliedConfigHash {
			return true
		}
		return a.engine.MatchesConfig(ctx, cfg)
	case client.CommandStopProxy:
		// Live only if no container of ours exists anymore. If a
		// newer config was applied after the stop, hash is set and
		// containers are desired — do not stop them again.
		if a.st.AppliedConfigHash != "" {
			return true
		}
		return a.engine.MatchesConfig(ctx, docker.Config{Ports: map[int][]string{}})
	default:
		return true
	}
}

func (a *agent) report(ctx context.Context, cmd client.Command, status, detail string, appliedVersion int64) {
	err := a.client.ReportResult(ctx, cmd.ID.String(), client.CommandResultRequest{
		Status:               status,
		Detail:               docker.Redact(detail),
		AppliedConfigVersion: appliedVersion,
	})
	if err != nil && ctx.Err() == nil {
		// The command will be redelivered; idempotency makes that safe.
		a.log.Warn("reporting command result failed; central will redeliver",
			"command_id", cmd.ID.String(), "error", err.Error())
	}
}

func (a *agent) saveState(log *slog.Logger) {
	if err := a.st.Save(); err != nil {
		log.Error("could not persist state", "error", err.Error())
	}
}

func (a *agent) nextRotationTime() time.Time {
	now := time.Now()
	last := time.Unix(a.st.LastKeyRotationUnix, 0)
	if a.st.LastKeyRotationUnix == 0 || last.After(now.Add(5*time.Minute)) {
		// Never recorded, or clock moved backwards: rotate soon
		// instead of waiting out a bogus future deadline.
		return now.Add(time.Minute)
	}
	next := last.Add(keyRotationInterval)
	if next.Before(now) {
		// Overdue (e.g. agent was offline): rotate soon, not in a burst
		// at the exact startup instant.
		return now.Add(time.Minute)
	}
	return next
}

// rotateKey performs the 24h credential rotation. The candidate key
// is persisted as pending BEFORE central is asked to accept it: if the
// response is lost or the process dies after central swapped keys, the
// next poll recovers by authenticating with the pending key (see
// pollCommands). On a clean failure the pending key is resolved the
// same way — proven or discarded — never silently trusted.
func (a *agent) rotateKey(ctx context.Context) bool {
	pub, priv, err := state.NewKeypair()
	if err != nil {
		a.log.Error("key rotation: generate keypair failed", "error", err.Error())
		return false
	}
	a.st.SetPendingKey(priv)
	if err := a.st.Save(); err != nil {
		a.log.Error("key rotation: could not persist pending key; not asking central", "error", err.Error())
		a.st.SetPendingKey(nil)
		return false
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	if err := a.client.RotateCredential(ctx, pubB64); err != nil {
		if ctx.Err() == nil {
			a.log.Error("key rotation failed; pending key kept for poll-time resolution", "error", err.Error())
		}
		return false
	}
	// Central accepted the new key: promote locally and persist. If
	// this save fails, the pending key is already on disk, so a
	// restart still recovers via poll-time promotion.
	a.st.SetKey(priv)
	a.st.SetPendingKey(nil)
	a.st.LastKeyRotationUnix = time.Now().Unix()
	if err := a.st.Save(); err != nil {
		a.log.Error("key rotation succeeded but state save failed; pending-key recovery will heal on restart", "error", err.Error())
	}
	a.setIdentity(ed25519.PrivateKey(priv))
	a.log.Info("credential rotated")
	return true
}

// backoff: 5s, 10s, 20s, … capped at 5min, with ±25% jitter.
func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := 5 * time.Second << min(attempt-1, 6) // up to 320s, capped below
	if d > maxBackoff {
		d = maxBackoff
	}
	// ±25% jitter.
	return d + time.Duration(float64(d)*(rand.Float64()*0.5-0.25))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// versionLess compares dotted numeric versions ("1.1.0" < "1.2.0").
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na != nb {
			return na < nb
		}
	}
	return false
}
