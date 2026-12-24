// Package client speaks the central-panel agent API.
//
// Registration is a single POST with a one-time token. Every later request
// is signed with the node's Ed25519 key:
//
//	X-Node-ID, X-Node-Timestamp (unix seconds), X-Node-Nonce (16 random
//	bytes, hex), X-Node-Signature (base64 Ed25519 over
//	METHOD + "\n" + PATH + "\n" + TIMESTAMP + "\n" + NONCE + "\n" +
//	hex(sha256(body)))
//
// PATH is the path only, without query. GET requests sign an empty body.
package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mtproxy-agent/internal/docker"
	"mtproxy-agent/internal/metrics"
)

// API paths (exact contract).
const (
	PathRegister  = "/api/v1/agent/register"
	PathHeartbeat = "/api/v1/agent/heartbeat"
	PathCommands  = "/api/v1/agent/commands"
	PathRotate    = "/api/v1/agent/rotate-credential"
)

// PathCommandResult builds the result path for a command id.
func PathCommandResult(id string) string {
	return "/api/v1/agent/commands/" + url.PathEscape(id) + "/result"
}

// ValidateCentralURL enforces https. Plain http is allowed only when
// allowInsecure is true AND the host is localhost, a private/loopback IP,
// or an internal service name (single label, .local or .internal).
func ValidateCentralURL(raw string, allowInsecure bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("CENTRAL_URL is required (e.g. https://panel.example.com)")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("CENTRAL_URL is not a valid URL: %v", err)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("CENTRAL_URL must include a host (e.g. https://panel.example.com)")
	}
	if u.User != nil {
		return nil, fmt.Errorf("CENTRAL_URL must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		// A query/fragment would corrupt every request URL built as
		// base+path and desync the signed path from the real one.
		return nil, fmt.Errorf("CENTRAL_URL must not contain a query string or fragment")
	}
	switch u.Scheme {
	case "https":
		return u, nil
	case "http":
		if !allowInsecure {
			return nil, fmt.Errorf("CENTRAL_URL uses http; https is required (set ALLOW_INSECURE_HTTP=true only for localhost/private/internal hosts)")
		}
		if !isInternalHost(u.Hostname()) {
			return nil, fmt.Errorf("CENTRAL_URL uses http with public host %q; https is required even with ALLOW_INSECURE_HTTP=true", u.Hostname())
		}
		return u, nil
	default:
		return nil, fmt.Errorf("CENTRAL_URL scheme %q is not supported; use https", u.Scheme)
	}
}

// isInternalHost reports whether host is localhost, a private/loopback IP,
// or an internal service name.
func isInternalHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	// Single-label name = internal service name (e.g. docker-compose service).
	return !strings.Contains(host, ".")
}

// CanonicalString builds the exact string that is signed.
func CanonicalString(method, path, timestamp, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	return method + "\n" + path + "\n" + timestamp + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])
}

// Sign returns the base64 Ed25519 signature for a request.
func Sign(key ed25519.PrivateKey, method, path, timestamp, nonce string, body []byte) string {
	msg := CanonicalString(method, path, timestamp, nonce, body)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(msg)))
}

func newNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HTTPError is a non-2xx response from the central panel.
type HTTPError struct {
	StatusCode int
	Body       string // truncated, redacted
}

func (e *HTTPError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("central returned HTTP %d: %s", e.StatusCode, e.Body)
	}
	return fmt.Sprintf("central returned HTTP %d", e.StatusCode)
}

// IsUnauthorized reports whether err is a central HTTP 401 (signature
// rejected, credential unknown/revoked, or clock outside the window).
func IsUnauthorized(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.StatusCode == http.StatusUnauthorized
}

// Client is a signed HTTP client for one node identity. Safe for
// concurrent use: heartbeat runs in its own goroutine while the main
// loop polls commands and rotates the credential.
type Client struct {
	base    string // scheme://host[:port][/prefix], no trailing slash
	http    *http.Client
	version string

	mu     sync.RWMutex
	nodeID string
	key    ed25519.PrivateKey
	// clockOffset = central server time - local time, learned from
	// register/heartbeat server_time. A node with a skewed clock would
	// otherwise be rejected forever (5-minute signature window) with
	// no way to recover.
	clockOffset time.Duration
}

// New creates a client. base must already be validated.
func New(base *url.URL, version string) *Client {
	trimmed := strings.TrimRight(base.String(), "/")
	return &Client{
		base:    trimmed,
		version: version,
		http: &http.Client{
			Timeout: 30 * time.Second,
			// Never follow redirects: a 307/308 would resend the
			// registration token / signed body to the redirect target,
			// and the agent API has no legitimate redirect. A 3xx is
			// surfaced as an error so a misconfigured CENTRAL_URL
			// (e.g. http->https bounce) is visible, not silent.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// SetIdentity sets the node id and signing key used for signed requests.
func (c *Client) SetIdentity(nodeID string, key ed25519.PrivateKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nodeID = nodeID
	c.key = key
}

// learnClockOffset records central-vs-local skew from a server_time
// value (RFC3339 or unix seconds). Implausible values are ignored.
func (c *Client) learnClockOffset(serverTime FlexString) {
	raw := strings.TrimSpace(string(serverTime))
	if raw == "" {
		return
	}
	var serverUnix int64
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		serverUnix = t.Unix()
	} else if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		serverUnix = n
	} else {
		return
	}
	offset := time.Unix(serverUnix, 0).Sub(time.Now())
	// A reset RTC can be years off; a bogus server_time must not push
	// signatures absurdly far. +/-10 years covers real clock failures.
	if offset > 10*365*24*time.Hour || offset < -10*365*24*time.Hour {
		return
	}
	c.mu.Lock()
	c.clockOffset = offset
	c.mu.Unlock()
}

// ClockOffset returns the learned central-vs-local clock skew.
func (c *Client) ClockOffset() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.clockOffset
}

// --- wire types -------------------------------------------------------------

type RegisterRequest struct {
	RegistrationToken string `json:"registration_token"`
	AgentVersion      string `json:"agent_version"`
	OS                string `json:"os"`
	Hostname          string `json:"hostname"`
	PublicKey         string `json:"public_key"`
}

type RegisterResponse struct {
	NodeID                   CommandID  `json:"node_id"`
	NodeName                 string     `json:"node_name"`
	HeartbeatIntervalSeconds int        `json:"heartbeat_interval_seconds"`
	ServerTime               FlexString `json:"server_time"`
	MinAgentVersion          string     `json:"min_agent_version"`
}

type HeartbeatRequest struct {
	AgentVersion string           `json:"agent_version"`
	Metrics      metrics.Snapshot `json:"metrics"`
	Proxy        docker.Status    `json:"proxy"`
}

type HeartbeatResponse struct {
	OK              bool       `json:"ok"`
	ServerTime      FlexString `json:"server_time"`
	CommandsPending int        `json:"commands_pending"`
}

// FlexString accepts a JSON string or number (server_time may be either).
type FlexString string

func (f *FlexString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err == nil {
		*f = FlexString(n.String())
		return nil
	}
	return fmt.Errorf("value is neither string nor number")
}

// CommandID accepts a JSON string or number id from the central panel.
type CommandID string

func (id *CommandID) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*id = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*id = CommandID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err == nil {
		*id = CommandID(n.String())
		return nil
	}
	return fmt.Errorf("command id is neither string nor number")
}

func (id CommandID) String() string { return string(id) }

// Command types (the only operations the agent will ever perform).
const (
	CommandApplyConfig  = "apply_config"
	CommandRestartProxy = "restart_proxy"
	CommandStopProxy    = "stop_proxy"
)

type Command struct {
	ID            CommandID       `json:"id"`
	Type          string          `json:"type"`
	DeploymentID  json.RawMessage `json:"deployment_id,omitempty"`
	ConfigVersion int64           `json:"config_version"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	CreatedAt     string          `json:"created_at,omitempty"`
}

type CommandsResponse struct {
	Commands []Command `json:"commands"`
}

type CommandResultRequest struct {
	Status               string `json:"status"` // "applied" | "failed"
	Detail               string `json:"detail"`
	AppliedConfigVersion int64  `json:"applied_config_version"`
}

type RotateRequest struct {
	PublicKey string `json:"public_key"`
}

// --- calls ------------------------------------------------------------------

// Register performs the one-time registration. The token is sent only here
// and never stored by the agent.
func (c *Client) Register(ctx context.Context, req RegisterRequest) (*RegisterResponse, error) {
	var resp RegisterResponse
	if err := c.do(ctx, http.MethodPost, PathRegister, req, false, &resp); err != nil {
		return nil, err
	}
	if resp.NodeID == "" {
		return nil, fmt.Errorf("central registration response has no node_id")
	}
	c.learnClockOffset(resp.ServerTime)
	return &resp, nil
}

// Heartbeat sends metrics + proxy status.
func (c *Client) Heartbeat(ctx context.Context, req HeartbeatRequest) (*HeartbeatResponse, error) {
	var resp HeartbeatResponse
	if err := c.do(ctx, http.MethodPost, PathHeartbeat, req, true, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("central heartbeat response ok=false")
	}
	c.learnClockOffset(resp.ServerTime)
	return &resp, nil
}

// Commands polls pending commands (signed GET, empty body).
func (c *Client) Commands(ctx context.Context) ([]Command, error) {
	var resp CommandsResponse
	if err := c.do(ctx, http.MethodGet, PathCommands, nil, true, &resp); err != nil {
		return nil, err
	}
	if resp.Commands == nil {
		resp.Commands = []Command{}
	}
	return resp.Commands, nil
}

// ReportResult reports a command outcome.
func (c *Client) ReportResult(ctx context.Context, commandID string, req CommandResultRequest) error {
	return c.do(ctx, http.MethodPost, PathCommandResult(commandID), req, true, nil)
}

// RotateCredential registers a new public key, signed with the current
// (old) key. The caller swaps keys only after this succeeds.
func (c *Client) RotateCredential(ctx context.Context, newPublicKeyBase64 string) error {
	return c.do(ctx, http.MethodPost, PathRotate, RotateRequest{PublicKey: newPublicKeyBase64}, true, nil)
}

func (c *Client) do(ctx context.Context, method, path string, payload any, signed bool, out any) error {
	var body []byte
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = encoded
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "mtproxy-agent/"+c.version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if signed {
		c.mu.RLock()
		nodeID, key, offset := c.nodeID, c.key, c.clockOffset
		c.mu.RUnlock()
		if nodeID == "" || key == nil {
			return fmt.Errorf("agent is not registered yet; cannot sign %s %s", method, path)
		}
		nonce, err := newNonce()
		if err != nil {
			return fmt.Errorf("generate nonce: %w", err)
		}
		timestamp := strconv.FormatInt(time.Now().Add(offset).Unix(), 10)
		req.Header.Set("X-Node-ID", nodeID)
		req.Header.Set("X-Node-Timestamp", timestamp)
		req.Header.Set("X-Node-Nonce", nonce)
		req.Header.Set("X-Node-Signature", Sign(key, method, path, timestamp, nonce, body))
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Includes 3xx: redirects are not followed (see New).
		return &HTTPError{StatusCode: resp.StatusCode, Body: truncate(docker.Redact(strings.TrimSpace(string(respBody))), 300)}
	}
	if out != nil && len(bytes.TrimSpace(respBody)) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("decode %s %s response: %w", method, path, err)
		}
	}
	return nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s + "…"
}
