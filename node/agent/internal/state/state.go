// Package state persists the agent identity and applied-config bookkeeping
// in a single JSON file (mode 600) inside STATE_DIR. The registration token
// and proxy secrets are never stored here.
package state

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// MaxRememberedCommands bounds the idempotency list kept in state.
const MaxRememberedCommands = 200

type State struct {
	NodeID     string `json:"node_id,omitempty"`
	NodeName   string `json:"node_name,omitempty"`
	PrivateKey string `json:"private_key"` // base64 Ed25519 private key
	// PendingPrivateKey is a rotation candidate persisted BEFORE the
	// central panel is asked to accept it. If the agent crashes (or the
	// response is lost) after central swapped keys but before the new
	// key was promoted locally, the next poll can still authenticate
	// with the pending key and promote it — instead of being locked
	// out forever with the old key. Cleared once either key is proven.
	PendingPrivateKey    string   `json:"pending_private_key,omitempty"`
	AppliedConfigVersion int64    `json:"applied_config_version"`
	AppliedConfigHash    string   `json:"applied_config_hash,omitempty"`
	AppliedCommandIDs    []string `json:"applied_command_ids,omitempty"`
	// FailedCommandIDs remembers terminal failures that must never be
	// re-executed on redelivery (superseded configs, invalid payloads):
	// re-running them could revive revoked secrets.
	FailedCommandIDs []string `json:"failed_command_ids,omitempty"`
	// LastKeyRotationUnix is when the current keypair was established
	// (registration or last successful rotation); drives 24h rotation.
	LastKeyRotationUnix int64 `json:"last_key_rotation_unix,omitempty"`

	dir string
	mu  sync.Mutex
}

// Dir returns the state directory.
func (s *State) Dir() string { return s.dir }

// Path returns the state file path.
func (s *State) Path() string { return filepath.Join(s.dir, "state.json") }

// Registered reports whether registration with the central panel completed.
func (s *State) Registered() bool { return s.NodeID != "" }

// Key returns the Ed25519 private key.
func (s *State) Key() (ed25519.PrivateKey, error) {
	return decodeKey(s.PrivateKey, "private key")
}

// PendingKey returns the pending rotation key, if one is stored.
func (s *State) PendingKey() (ed25519.PrivateKey, bool, error) {
	if s.PendingPrivateKey == "" {
		return nil, false, nil
	}
	key, err := decodeKey(s.PendingPrivateKey, "pending private key")
	return key, err == nil, err
}

func decodeKey(encoded, what string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("state %s is not valid base64: %w", what, err)
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("state %s has wrong length %d", what, len(raw))
	}
	key := ed25519.PrivateKey(raw)
	// The public half embedded in the private key must match the seed:
	// a corrupted second half signs with a public key central does not
	// have, failing every request with no local explanation.
	if !bytes.Equal(key.Public().(ed25519.PublicKey), raw[ed25519.SeedSize:]) {
		return nil, fmt.Errorf("state %s is corrupted (public half does not match seed)", what)
	}
	return key, nil
}

// PublicKeyBase64 returns the base64 standard-encoded public key.
func (s *State) PublicKeyBase64() (string, error) {
	key, err := s.Key()
	if err != nil {
		return "", err
	}
	pub := key.Public().(ed25519.PublicKey)
	return base64.StdEncoding.EncodeToString(pub), nil
}

// SetKey replaces the stored keypair (after a successful rotation).
func (s *State) SetKey(key ed25519.PrivateKey) {
	s.PrivateKey = base64.StdEncoding.EncodeToString(key)
}

// SetPendingKey stores (or clears, with nil) the rotation candidate.
func (s *State) SetPendingKey(key ed25519.PrivateKey) {
	if key == nil {
		s.PendingPrivateKey = ""
		return
	}
	s.PendingPrivateKey = base64.StdEncoding.EncodeToString(key)
}

// NewKeypair generates a fresh Ed25519 keypair.
func NewKeypair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

// RememberCommand records a successfully applied command id (bounded,
// de-duplicated, oldest dropped first).
func (s *State) RememberCommand(id string) {
	if id == "" || s.HasCommand(id) {
		return
	}
	s.AppliedCommandIDs = append(s.AppliedCommandIDs, id)
	if len(s.AppliedCommandIDs) > MaxRememberedCommands {
		s.AppliedCommandIDs = s.AppliedCommandIDs[len(s.AppliedCommandIDs)-MaxRememberedCommands:]
	}
}

// HasCommand reports whether the command id was already applied.
func (s *State) HasCommand(id string) bool {
	return contains(s.AppliedCommandIDs, id)
}

// RememberFailedCommand records a terminally failed command id.
func (s *State) RememberFailedCommand(id string) {
	if id == "" || s.HasFailedCommand(id) {
		return
	}
	s.FailedCommandIDs = append(s.FailedCommandIDs, id)
	if len(s.FailedCommandIDs) > MaxRememberedCommands {
		s.FailedCommandIDs = s.FailedCommandIDs[len(s.FailedCommandIDs)-MaxRememberedCommands:]
	}
}

// HasFailedCommand reports whether the command id terminally failed.
func (s *State) HasFailedCommand(id string) bool {
	return contains(s.FailedCommandIDs, id)
}

func contains(ids []string, id string) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

func boundIDs(ids []string) []string {
	seen := map[string]bool{}
	out := ids[:0]
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) > MaxRememberedCommands {
		out = out[len(out)-MaxRememberedCommands:]
	}
	return out
}

// Load reads state.json from dir. If it does not exist, a fresh state with a
// new keypair is created and saved immediately, so the key is stable across
// registration retries and restarts.
func Load(dir string) (*State, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("state dir: %w", err)
	}
	if abs == string(filepath.Separator) {
		// STATE_DIR=/ would chmod the filesystem root and scatter
		// state.json there. Refuse loudly instead.
		return nil, fmt.Errorf("STATE_DIR must not be the filesystem root")
	}
	dir = abs
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	// Tighten permissions only on a directory we own: chmod-ing a
	// shared/pre-existing directory (misconfigured STATE_DIR) to 700
	// could break other services on the host.
	if info, err := os.Stat(dir); err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Geteuid() {
			_ = os.Chmod(dir, 0o700)
		}
	}

	s := &State{dir: dir}
	data, err := os.ReadFile(s.Path())
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read state: %w", err)
		}
		_, priv, kerr := NewKeypair()
		if kerr != nil {
			return nil, fmt.Errorf("generate keypair: %w", kerr)
		}
		s.SetKey(priv)
		if err := s.Save(); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parse state file %s: %w", s.Path(), err)
	}
	if _, err := s.Key(); err != nil {
		return nil, err
	}
	if _, _, err := s.PendingKey(); err != nil {
		return nil, err
	}
	s.NodeID = strings.TrimSpace(s.NodeID)
	// Bound + de-duplicate the idempotency lists even if the file was
	// hand-edited or written by a buggy version.
	s.AppliedCommandIDs = boundIDs(s.AppliedCommandIDs)
	s.FailedCommandIDs = boundIDs(s.FailedCommandIDs)
	// Enforce 600 even if the file was created with looser permissions.
	_ = os.Chmod(s.Path(), 0o600)
	return s, nil
}

// Save writes state atomically (temp file + rename) with mode 600.
func (s *State) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp state file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close state: %w", err)
	}
	if err := os.Rename(tmpName, s.Path()); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	if err := os.Chmod(s.Path(), 0o600); err != nil {
		return err
	}
	// fsync the directory so the rename itself survives power loss;
	// without it a crash can resurrect the previous state file (e.g.
	// the pre-rotation key central no longer accepts).
	if d, err := os.Open(s.dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
