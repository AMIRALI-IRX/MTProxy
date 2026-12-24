package handlers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"net"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// startTestSSHServer runs a minimal local SSH server (password auth, exec
// via sh) so dialSSH/probeServer/host-key verification are tested against
// a real SSH handshake without an external server.
func startTestSSHServer(t *testing.T) (addr string, fingerprint string) {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if meta.User() == "root" && string(password) == "test-ssh-pass" {
				return nil, nil
			}
			return nil, errString("bad password")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleSSHConn(conn, cfg)
		}
	}()
	return ln.Addr().String(), hostKeyFingerprint(signer.PublicKey())
}

func handleSSHConn(nConn net.Conn, cfg *ssh.ServerConfig) {
	serverConn, chans, reqs, err := ssh.NewServerConn(nConn, cfg)
	if err != nil {
		return
	}
	defer serverConn.Close()
	go ssh.DiscardRequests(reqs)
	for chReq := range chans {
		if chReq.ChannelType() != "session" {
			chReq.Reject(ssh.UnknownChannelType, "only session")
			continue
		}
		channel, requests, err := chReq.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer channel.Close()
			for req := range requests {
				if req.Type != "exec" {
					req.Reply(false, nil)
					continue
				}
				var payload struct{ Command string }
				if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
					req.Reply(false, nil)
					continue
				}
				req.Reply(true, nil)
				cmd := exec.Command("sh", "-c", payload.Command)
				cmd.Stdout = channel
				cmd.Stderr = channel.Stderr()
				cmd.Stdin = channel
				status := uint32(0)
				if err := cmd.Run(); err != nil {
					status = 1
				}
				var buf [4]byte
				binary.BigEndian.PutUint32(buf[:], status)
				channel.SendRequest("exit-status", false, buf[:])
				return
			}
		}()
	}
}

func TestSSHInstallAgainstLocalServer(t *testing.T) {
	addr, fingerprint := startTestSSHServer(t)
	host, portStr, _ := net.SplitHostPort(addr)
	var port int
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}
	cred := sshCredentials{Host: host, SSHPort: port, Username: "root", Password: "test-ssh-pass"}

	// TOFU: first connect learns the fingerprint.
	client, gotFP, err := dialSSH(&cred, "")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if gotFP != fingerprint {
		t.Errorf("fingerprint mismatch: got %s want %s", gotFP, fingerprint)
	}
	probe, _, err := probeServer(client)
	client.Close()
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if probe.Arch == "" || probe.OS == "" {
		t.Errorf("probe incomplete: %+v", probe)
	}

	// Confirmed fingerprint connects; wrong fingerprint is refused.
	client, _, err = dialSSH(&cred, fingerprint)
	if err != nil {
		t.Fatalf("dial with confirmed fingerprint: %v", err)
	}
	out, err := runSSH(client, "echo hello-node", nil, 10_000_000_000)
	client.Close()
	if err != nil || !strings.Contains(out, "hello-node") {
		t.Errorf("exec failed: %q %v", out, err)
	}
	if _, _, err := dialSSH(&cred, "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"); err == nil {
		t.Error("wrong host key fingerprint must be refused")
	}
	// Wrong password refused.
	bad := cred
	bad.Password = "wrong"
	if _, _, err := dialSSH(&bad, fingerprint); err == nil {
		t.Error("wrong password must be refused")
	}
}
