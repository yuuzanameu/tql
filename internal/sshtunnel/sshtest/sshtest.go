// Package sshtest is a stand-in SSH server for tests: it accepts one client key
// and forwards direct-tcpip channels the way sshd does for `ssh -L`. Setup also lays
// out a throwaway $HOME with ~/.ssh/config, a key and known_hosts, so code that uses
// the default locations can be tested for real.
package sshtest

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Server is a running SSH server.
type Server struct {
	Addr string

	mu       sync.Mutex
	forwards []string
	logins   int
}

// Forwards lists the targets clients asked to be connected to, as host:port.
func (s *Server) Forwards() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.forwards...)
}

// Logins is how many SSH logins succeeded.
func (s *Server) Logins() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

// Setup starts a server and makes $HOME a directory whose .ssh holds a config with
// the alias "tunnel-host" (HostName, Port, User, IdentityFile, IdentitiesOnly), the
// client key and a known_hosts that trusts the server. It returns the server.
func Setup(t *testing.T) *Server {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows's HOME
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cpriv, csigner := key(t)
	_, host := key(t)
	srv := start(t, csigner.PublicKey(), host)

	blk, err := ssh.MarshalPrivateKey(cpriv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(dir, "id_test")
	write(t, keyFile, pem.EncodeToMemory(blk))
	write(t, filepath.Join(dir, "known_hosts"), []byte(knownhosts.Line([]string{knownhosts.Normalize(srv.Addr)}, host.PublicKey())+"\n"))
	h, p, _ := net.SplitHostPort(srv.Addr)
	write(t, filepath.Join(dir, "config"), []byte(fmt.Sprintf(
		"Host tunnel-host\n    HostName %s\n    Port %s\n    User tester\n    IdentityFile %s\n    IdentitiesOnly yes\n", h, p, keyFile)))
	return srv
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func key(t *testing.T) (crypto.PrivateKey, ssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return priv, s
}

func start(t *testing.T, allowed ssh.PublicKey, hostKey ssh.Signer) *Server {
	t.Helper()
	srv := &Server{}
	conf := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if string(k.Marshal()) == string(allowed.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("unknown key")
	}}
	conf.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.Addr = ln.Addr().String()
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(raw, conf)
		}
	}()
	return srv
}

func (s *Server) serve(raw net.Conn, conf *ssh.ServerConfig) {
	c, chans, reqs, err := ssh.NewServerConn(raw, conf)
	if err != nil {
		raw.Close()
		return
	}
	s.mu.Lock()
	s.logins++
	s.mu.Unlock()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "direct-tcpip" {
			nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		var d struct {
			Host     string
			Port     uint32
			OrigHost string
			OrigPort uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &d); err != nil {
			nc.Reject(ssh.ConnectionFailed, "bad request")
			continue
		}
		target := net.JoinHostPort(d.Host, fmt.Sprint(d.Port))
		s.mu.Lock()
		s.forwards = append(s.forwards, target)
		s.mu.Unlock()
		conn, err := net.Dial("tcp", target)
		if err != nil {
			nc.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		ch, rq, _ := nc.Accept()
		go ssh.DiscardRequests(rq)
		go func() { io.Copy(conn, ch); conn.Close() }()
		go func() { io.Copy(ch, conn); ch.Close() }()
	}
	c.Close()
}
