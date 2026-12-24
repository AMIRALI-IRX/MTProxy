package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"
	"mtproxy/internal/models"
	"mtproxy/internal/services"
	"mtproxy/internal/utils"
)

// SSH auto-install: the admin enters the node server's SSH details once;
// the backend connects, installs Docker (if needed) and the agent, hands
// the registration token to the agent over the SSH session, and waits for
// the first heartbeat. The SSH password/key is used only inside the
// install request/job, is never stored in the database, logs, audit or
// API responses, and is wiped from memory when the job ends. Only fixed,
// predefined commands run on the node — never free-form admin input.

type sshCredentials struct {
	Host       string `json:"host"`
	SSHPort    int    `json:"ssh_port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	PrivateKey string `json:"private_key"`
}

func (c *sshCredentials) validate() string {
	c.Host = strings.TrimSpace(c.Host)
	c.Username = strings.TrimSpace(c.Username)
	if c.Host == "" || (net.ParseIP(c.Host) == nil && !utils.ValidDomain(c.Host)) {
		return "host must be an IP address or a valid hostname"
	}
	if c.SSHPort == 0 {
		c.SSHPort = 22
	}
	if c.SSHPort < 1 || c.SSHPort > 65535 {
		return "ssh_port out of range"
	}
	if c.Username == "" {
		c.Username = "root"
	}
	if len(c.Username) > 64 || strings.ContainsAny(c.Username, " \t\n;|&$`\"'") {
		return "invalid ssh username"
	}
	if c.Password == "" && strings.TrimSpace(c.PrivateKey) == "" {
		return "ssh password or private key is required"
	}
	if len(c.Password) > 512 || len(c.PrivateKey) > 16384 {
		return "ssh credential too long"
	}
	return ""
}

func (c *sshCredentials) wipe() {
	c.Password = ""
	c.PrivateKey = ""
}

func hostKeyFingerprint(key ssh.PublicKey) string {
	sum := sha256.Sum256(key.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// dialSSH connects and returns the client plus the server's host key
// fingerprint. When expectedFingerprint is non-empty it must match.
func dialSSH(cred *sshCredentials, expectedFingerprint string) (*ssh.Client, string, error) {
	auth := []ssh.AuthMethod{}
	if strings.TrimSpace(cred.PrivateKey) != "" {
		signer, err := ssh.ParsePrivateKey([]byte(cred.PrivateKey))
		if err != nil {
			return nil, "", fmt.Errorf("private key could not be parsed: %v", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if cred.Password != "" {
		auth = append(auth, ssh.Password(cred.Password))
	}
	fingerprint := ""
	cfg := &ssh.ClientConfig{
		User:    cred.Username,
		Auth:    auth,
		Timeout: 20 * time.Second,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			fingerprint = hostKeyFingerprint(key)
			if expectedFingerprint != "" && fingerprint != expectedFingerprint {
				return fmt.Errorf("host key fingerprint mismatch: server presented %s, expected %s", fingerprint, expectedFingerprint)
			}
			return nil
		},
	}
	addr := net.JoinHostPort(cred.Host, strconv.Itoa(cred.SSHPort))
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, fingerprint, err
	}
	return client, fingerprint, nil
}

const sshOutputCap = 64 * 1024

// runSSH runs one fixed command with a timeout and capped output.
func runSSH(client *ssh.Client, command string, stdin []byte, timeout time.Duration) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	out := &cappedWriter{cap: sshOutputCap}
	session.Stdout = out
	session.Stderr = out
	if stdin != nil {
		session.Stdin = bytes.NewReader(stdin)
	}
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	select {
	case err := <-done:
		return out.String(), err
	case <-time.After(timeout):
		_ = session.Close()
		// The writer is mutex-guarded: the session goroutine may still be
		// writing while we snapshot the output here.
		return out.String(), fmt.Errorf("command timed out after %s", timeout)
	}
}

type cappedWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cap int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len() < w.cap {
		room := w.cap - w.buf.Len()
		if len(p) > room {
			w.buf.Write(p[:room])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func (w *cappedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

type serverProbe struct {
	OS              string
	Arch            string
	DockerAvailable bool
	IsRoot          bool
	HasSudo         bool
	Systemd         bool
}

func probeServer(client *ssh.Client) (*serverProbe, string, error) {
	out, err := runSSH(client,
		`echo "OS=$(. /etc/os-release 2>/dev/null; echo ${PRETTY_NAME:-$(uname -s)})"; echo "ARCH=$(uname -m)"; echo "UID=$(id -u)"; command -v docker >/dev/null && echo DOCKER=yes || echo DOCKER=no; command -v systemctl >/dev/null && echo SYSTEMD=yes || echo SYSTEMD=no; sudo -n true 2>/dev/null && echo SUDO=yes || echo SUDO=no`,
		nil, 30*time.Second)
	if err != nil {
		return nil, out, err
	}
	probe := &serverProbe{}
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "OS":
			probe.OS = v
		case "ARCH":
			probe.Arch = v
		case "UID":
			probe.IsRoot = v == "0"
		case "DOCKER":
			probe.DockerAvailable = v == "yes"
		case "SYSTEMD":
			probe.Systemd = v == "yes"
		case "SUDO":
			probe.HasSudo = v == "yes"
		}
	}
	return probe, out, nil
}

func (h *Handlers) NodeSSHTest(c *gin.Context) {
	var cred sshCredentials
	if err := c.ShouldBindJSON(&cred); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	defer cred.wipe()
	if msg := cred.validate(); msg != "" {
		badRequest(c, msg)
		return
	}
	client, fingerprint, err := dialSSH(&cred, "")
	if err != nil {
		errJSON(c, http.StatusBadGateway, "ssh_failed",
			"SSH connection failed: "+redactSecrets(err.Error(), cred.Password, cred.PrivateKey))
		return
	}
	defer client.Close()
	probe, _, err := probeServer(client)
	if err != nil {
		errJSON(c, http.StatusBadGateway, "ssh_failed", "connected but server probe failed: "+redactSecrets(err.Error(), cred.Password, cred.PrivateKey))
		return
	}
	h.audit(c, "node.ssh_test", cred.Host, "ok")
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "fingerprint": fingerprint,
		"os": probe.OS, "arch": probe.Arch,
		"docker_available": probe.DockerAvailable,
		"is_root":          probe.IsRoot, "has_sudo": probe.HasSudo, "systemd": probe.Systemd,
		"message": "connection OK — confirm the host key fingerprint before installing",
	})
}

func redactSecrets(s string, secrets ...string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		s = strings.ReplaceAll(s, secret, "***")
		// A private key may leak line-by-line (error messages, partial
		// output) without the full PEM text ever appearing verbatim.
		for _, line := range strings.Split(secret, "\n") {
			line = strings.TrimSpace(line)
			if len(line) >= 12 {
				s = strings.ReplaceAll(s, line, "***")
			}
		}
	}
	return utils.Redact(s)
}

// ---------- Install jobs ----------

type installJob struct {
	ID        string    `json:"id"`
	NodeID    int64     `json:"node_id"`
	Status    string    `json:"status"` // running|done|failed
	Stage     string    `json:"stage"`
	Log       string    `json:"log"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`

	mu      sync.Mutex
	secrets []string
}

func (j *installJob) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	line = redactSecrets(line, j.secrets...)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Log = truncateTail(j.Log+line+"\n", sshOutputCap)
}

func (j *installJob) setStage(stage string) {
	j.mu.Lock()
	j.Stage = stage
	j.mu.Unlock()
	j.logf("==> %s", stage)
}

func (j *installJob) fail(stage string, err error) {
	j.mu.Lock()
	j.Status = "failed"
	j.Stage = stage
	j.Error = redactSecrets(err.Error(), j.secrets...)
	j.mu.Unlock()
	j.logf("ERROR (%s): %s", stage, err.Error())
}

func (j *installJob) snapshot() gin.H {
	j.mu.Lock()
	defer j.mu.Unlock()
	return gin.H{
		"id": j.ID, "node_id": j.NodeID, "status": j.Status, "stage": j.Stage,
		"log": j.Log, "error": j.Error, "created_at": j.CreatedAt,
	}
}

var installJobs sync.Map // id -> *installJob

type sshInstallRequest struct {
	nodeRequest
	SSHPort            int    `json:"ssh_port"`
	Username           string `json:"username"`
	Password           string `json:"password"`
	PrivateKey         string `json:"private_key"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	CentralURL         string `json:"central_url"`
}

func (h *Handlers) NodeSSHInstall(c *gin.Context) {
	var req sshInstallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	cred := sshCredentials{
		Host: req.nodeRequest.Host, SSHPort: req.SSHPort, Username: req.Username,
		Password: req.Password, PrivateKey: req.PrivateKey,
	}
	if msg := req.nodeRequest.validate(); msg != "" {
		badRequest(c, msg)
		return
	}
	if msg := cred.validate(); msg != "" {
		badRequest(c, msg)
		return
	}
	req.HostKeyFingerprint = strings.TrimSpace(req.HostKeyFingerprint)
	if req.HostKeyFingerprint == "" {
		badRequest(c, "host_key_fingerprint is required: run the connection test and confirm the fingerprint first")
		return
	}
	if raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(req.HostKeyFingerprint, "SHA256:")); err != nil ||
		!strings.HasPrefix(req.HostKeyFingerprint, "SHA256:") || len(raw) != sha256.Size {
		badRequest(c, "host_key_fingerprint must be the SHA256:... fingerprint from the connection test")
		return
	}
	centralURL := strings.TrimSpace(req.CentralURL)
	if centralURL == "" {
		centralURL = panelBaseURL(c)
	}
	if u, err := url.Parse(centralURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		badRequest(c, "central_url must be a plain http(s)://host[:port] URL the node can reach")
		return
	}
	if h.AgentBinaryPath == "" || h.AgentInstallScriptPath == "" {
		errJSON(c, http.StatusServiceUnavailable, "agent_bundle_missing",
			"agent binary/installer are not bundled with this deployment; use the manual install method")
		return
	}
	ctx := c.Request.Context()
	node := req.nodeRequest.toNode()
	node.Enabled = true
	if node.PublicIP == "" && net.ParseIP(cred.Host) != nil {
		node.PublicIP = cred.Host
	}
	if err := h.DB.CreateNode(ctx, &node); err != nil {
		errJSON(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	token, ok := h.newRegistrationToken(c, node.ID)
	if !ok {
		_ = h.DB.DeleteNode(ctx, node.ID)
		return
	}
	jobID, err := utils.RandomHex(16)
	if err != nil {
		_ = h.DB.DeleteNode(ctx, node.ID)
		errJSON(c, http.StatusInternalServerError, "random_failed", err.Error())
		return
	}
	job := &installJob{
		ID: jobID, NodeID: node.ID, Status: "running", Stage: "connecting",
		CreatedAt: time.Now().UTC(),
		secrets:   []string{cred.Password, cred.PrivateKey, token},
	}
	installJobs.Store(jobID, job)
	h.DB.NodeActivity(ctx, node.ID, actorName(c), "node.ssh_install_start", node.Name)
	h.audit(c, "node.ssh_install", node.Name, "started")
	go h.runSSHInstall(job, &node, cred, req.HostKeyFingerprint, centralURL, token)
	services.DecorateNodeStatus(&node)
	c.JSON(http.StatusAccepted, gin.H{"node": node, "job_id": jobID})
}

func (h *Handlers) NodeInstallJob(c *gin.Context) {
	value, ok := installJobs.Load(c.Param("job"))
	if !ok {
		errJSON(c, http.StatusNotFound, "not_found", "install job not found (jobs are kept in memory; check the node status)")
		return
	}
	c.JSON(http.StatusOK, gin.H{"job": value.(*installJob).snapshot()})
}

func (h *Handlers) runSSHInstall(job *installJob, node *models.Node, cred sshCredentials, fingerprint, centralURL, token string) {
	defer cred.wipe()
	defer func() {
		// SSH password/key and the registration token live only for the
		// install; wipe them from memory and drop the job after a TTL.
		job.mu.Lock()
		for i := range job.secrets {
			job.secrets[i] = ""
		}
		job.secrets = nil
		job.mu.Unlock()
		time.AfterFunc(30*time.Minute, func() { installJobs.Delete(job.ID) })
	}()
	ctx := context.Background()
	fail := func(stage string, err error) {
		job.fail(stage, err)
		h.DB.NodeActivity(ctx, node.ID, "system", "node.ssh_install_failed", stage+": "+redactSecrets(err.Error(), job.secrets...))
	}

	job.setStage("connecting")
	client, _, err := dialSSH(&cred, fingerprint)
	if err != nil {
		fail("connecting", fmt.Errorf("SSH connection failed (check host, port, username and password/key, and the confirmed fingerprint): %v", err))
		return
	}
	defer client.Close()
	h.DB.SetNodeSSHFingerprint(ctx, node.ID, fingerprint)
	job.logf("connected to %s, host key fingerprint verified", cred.Host)

	job.setStage("checking")
	probe, _, err := probeServer(client)
	if err != nil {
		fail("checking", fmt.Errorf("server probe failed: %v", err))
		return
	}
	job.logf("server: %s, arch %s, docker=%v, root=%v, sudo=%v, systemd=%v",
		probe.OS, probe.Arch, probe.DockerAvailable, probe.IsRoot, probe.HasSudo, probe.Systemd)
	if !probe.Systemd {
		fail("checking", fmt.Errorf("systemd is required on the node server"))
		return
	}
	sudo := ""
	if !probe.IsRoot {
		if !probe.HasSudo {
			fail("checking", fmt.Errorf("SSH user %q is not root and has no passwordless sudo; use root or grant passwordless sudo", cred.Username))
			return
		}
		sudo = "sudo -n "
	}
	agentBinary, err := os.ReadFile(h.AgentBinaryPath)
	if err != nil {
		fail("checking", fmt.Errorf("agent binary bundle missing on the central server: %v", err))
		return
	}
	installScript, err := os.ReadFile(h.AgentInstallScriptPath)
	if err != nil {
		fail("checking", fmt.Errorf("agent installer bundle missing on the central server: %v", err))
		return
	}

	job.setStage("prerequisites")
	if !probe.DockerAvailable {
		job.logf("Docker not found — installing (this can take a few minutes)…")
		out, err := runSSH(client, sudo+"sh -c 'curl -fsSL https://get.docker.com | sh'", nil, 10*time.Minute)
		job.logf("%s", tailLines(out, 20))
		if err != nil {
			fail("prerequisites", fmt.Errorf("Docker installation failed: %v", err))
			return
		}
	} else {
		job.logf("Docker already installed")
	}

	job.setStage("installing_agent")
	// Upload into a private mktemp directory (mode 700, owned by the SSH
	// user) instead of predictable /tmp paths: a local user on the node
	// must not be able to pre-plant a symlink/file that the root
	// installer would then execute or that could be swapped mid-install.
	tmpOut, err := runSSH(client, "umask 077 && mktemp -d /tmp/.mtproxy-install.XXXXXXXX", nil, time.Minute)
	tmpDir := strings.TrimSpace(tmpOut)
	if err != nil || !validInstallTmpDir(tmpDir) {
		fail("installing_agent", fmt.Errorf("creating a private install directory on the node failed: %v", err))
		return
	}
	defer runSSH(client, "rm -rf -- "+shellQuote(tmpDir), nil, time.Minute)
	agentPath := tmpDir + "/mtproxy-agent"
	scriptPath := tmpDir + "/install-agent.sh"
	if _, err := runSSH(client, "umask 077 && cat > "+shellQuote(agentPath)+" && chmod 700 "+shellQuote(agentPath), agentBinary, 2*time.Minute); err != nil {
		fail("installing_agent", fmt.Errorf("uploading the agent binary failed: %v", err))
		return
	}
	if _, err := runSSH(client, "umask 077 && cat > "+shellQuote(scriptPath)+" && chmod 700 "+shellQuote(scriptPath), installScript, time.Minute); err != nil {
		fail("installing_agent", fmt.Errorf("uploading the installer failed: %v", err))
		return
	}
	// Token and central URL travel inside the SSH session only; the
	// installer writes them to a mode-600 env file and never prints them.
	installCmd := fmt.Sprintf("%senv CENTRAL_URL=%s REGISTRATION_TOKEN=%s bash %s --binary %s",
		sudo, shellQuote(centralURL), shellQuote(token), shellQuote(scriptPath), shellQuote(agentPath))
	out, err := runSSH(client, installCmd, nil, 10*time.Minute)
	job.logf("%s", tailLines(out, 30))
	if err != nil {
		fail("installing_agent", fmt.Errorf("agent installation failed: %v", err))
		return
	}

	job.setStage("registering")
	deadline := time.Now().Add(2 * time.Minute)
	for {
		fresh, err := h.DB.GetNode(ctx, node.ID)
		if err == nil && fresh.RegisteredAt != nil && fresh.LastHeartbeatAt != nil {
			services.DecorateNodeStatus(fresh)
			job.logf("node registered, agent %s, status %s", fresh.AgentVersion, fresh.Status)
			break
		}
		if time.Now().After(deadline) {
			fail("registering", fmt.Errorf("agent did not register within 2 minutes; check that the node can reach %s over HTTPS and see journalctl -u mtproxy-agent on the node", centralURL))
			return
		}
		time.Sleep(3 * time.Second)
	}

	job.setStage("health_check")
	fresh, _ := h.DB.GetNode(ctx, node.ID)
	if fresh != nil {
		services.DecorateNodeStatus(fresh)
		job.logf("node status: %s", fresh.Status)
		if fresh.Metrics != nil && !fresh.Metrics.DockerAvailable {
			job.logf("warning: agent reports Docker unavailable on the node")
		}
	}
	job.mu.Lock()
	job.Status = "done"
	job.Stage = "done"
	job.mu.Unlock()
	job.logf("node is online and ready — choose it explicitly when creating a proxy")
	h.DB.NodeActivity(ctx, node.ID, "system", "node.ssh_install_done", node.Name)
}

// validInstallTmpDir accepts only the mktemp directory shape we asked the
// node to create, so hostile or garbled remote output can never smuggle a
// different path into later shell commands.
func validInstallTmpDir(dir string) bool {
	const prefix = "/tmp/.mtproxy-install."
	if !strings.HasPrefix(dir, prefix) || len(dir) != len(prefix)+8 {
		return false
	}
	for _, r := range dir[len(prefix):] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
