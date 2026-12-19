package sshtunnel

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// ---- a stand-in SSH server -------------------------------------------------------

type sshServer struct {
	addr     string
	hostKeys []ssh.Signer
	logins   atomic.Int64
	ln       net.Listener
}

func newKey(t *testing.T) (crypto.PrivateKey, ssh.Signer) {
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

func writeKey(t *testing.T, dir, name string, priv crypto.PrivateKey, pass string) string {
	t.Helper()
	var blk *pem.Block
	var err error
	if pass == "" {
		blk, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		blk, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(pass))
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(blk), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// startServer runs an SSH server that accepts the one client key and forwards
// direct-tcpip channels, as sshd does for `ssh -L`.
func startServer(t *testing.T, allowed ssh.PublicKey, hostKeys ...ssh.Signer) *sshServer {
	t.Helper()
	srv := &sshServer{hostKeys: hostKeys}
	conf := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if string(k.Marshal()) == string(allowed.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("unknown key")
		},
	}
	for _, k := range hostKeys {
		conf.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.ln, srv.addr = ln, ln.Addr().String()
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				c, chans, reqs, err := ssh.NewServerConn(raw, conf)
				if err != nil {
					raw.Close()
					return
				}
				srv.logins.Add(1)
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
					target, err := net.Dial("tcp", net.JoinHostPort(d.Host, fmt.Sprint(d.Port)))
					if err != nil {
						nc.Reject(ssh.ConnectionFailed, err.Error())
						continue
					}
					ch, rq, _ := nc.Accept()
					go ssh.DiscardRequests(rq)
					go func() { io.Copy(target, ch); target.Close() }()
					go func() { io.Copy(ch, target); ch.Close() }()
				}
				c.Close()
			}()
		}
	}()
	return srv
}

// env is a server, a client key on disk and a known_hosts that trusts the server.
type env struct {
	srv     *sshServer
	dir     string
	keyFile string
	known   string
	cfg     Config
}

func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	cpriv, csigner := newKey(t)
	_, host := newKey(t)
	srv := startServer(t, csigner.PublicKey(), host)
	e := &env{srv: srv, dir: dir, keyFile: writeKey(t, dir, "id", cpriv, "")}
	e.known = filepath.Join(dir, "known_hosts")
	e.trust(t, host.PublicKey())
	h, p, _ := net.SplitHostPort(srv.addr)
	port := 0
	fmt.Sscan(p, &port)
	e.cfg = Config{Host: h, Port: port, User: "tester", KeyFile: e.keyFile, ConfigFile: filepath.Join(dir, "none"), KnownHosts: e.known, Timeout: 5 * time.Second}
	return e
}

func (e *env) trust(t *testing.T, keys ...ssh.PublicKey) {
	t.Helper()
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(knownhosts.Line([]string{knownhosts.Normalize(e.srv.addr)}, k) + "\n")
	}
	if err := os.WriteFile(e.known, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return c
}

// ---- tests ---------------------------------------------------------------------------

func TestAnHTTPServerIsReachedThroughTheTunnel(t *testing.T) {
	e := setup(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello via ssh") }))
	defer web.Close()
	tun := New(e.cfg)
	defer tun.Close()
	cl := &http.Client{Transport: &http.Transport{DialContext: tun.Dial}, Timeout: 5 * time.Second}
	for i := 0; i < 3; i++ { // several requests share one login
		resp, err := cl.Get(web.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "hello via ssh" {
			t.Errorf("body %q", b)
		}
	}
	if n := e.srv.logins.Load(); n != 1 {
		t.Errorf("one SSH login for every request: %d", n)
	}
}

func TestAnAliasFromTheSSHConfigSuppliesHostUserAndKey(t *testing.T) {
	e := setup(t)
	h, p, _ := net.SplitHostPort(e.srv.addr)
	conf := filepath.Join(e.dir, "config")
	os.WriteFile(conf, []byte(fmt.Sprintf("Host horizon-dev\n    HostName %s\n    Port %s\n    User tester\n    IdentityFile %s\n    IdentitiesOnly yes\n", h, p, e.keyFile)), 0o600)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer web.Close()
	tun := New(Config{Host: "horizon-dev", ConfigFile: conf, KnownHosts: e.known, Timeout: 5 * time.Second})
	defer tun.Close()
	conn, err := tun.Dial(ctx(t), "tcp", strings.TrimPrefix(web.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	r, err := Config{Host: "horizon-dev", ConfigFile: conf}.resolve()
	if err != nil || r.user != "tester" || r.keyFile != e.keyFile || !r.identitiesOnly || r.addr != e.srv.addr {
		t.Errorf("resolved %+v %v", r, err)
	}
	// What is given explicitly wins over the alias.
	r, _ = Config{Host: "horizon-dev", ConfigFile: conf, User: "other", Port: 2222}.resolve()
	if r.user != "other" || !strings.HasSuffix(r.addr, ":2222") {
		t.Errorf("explicit settings win: %+v", r)
	}
}

func TestAHostThatIsNotInKnownHostsIsRefusedWithAWayOut(t *testing.T) {
	e := setup(t)
	os.WriteFile(e.known, nil, 0o600)
	_, err := New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "not in known_hosts") {
		t.Errorf("%v", err)
	}
	if e.srv.logins.Load() != 0 {
		t.Error("nothing is sent to a host that was not trusted")
	}
	e.cfg.KnownHosts = filepath.Join(e.dir, "missing")
	if _, err = New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "no known_hosts file") {
		t.Errorf("%v", err)
	}
}

func TestAChangedHostKeyIsRefused(t *testing.T) {
	e := setup(t)
	_, other := newKey(t)
	e.trust(t, other.PublicKey())
	_, err := New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "CHANGED") {
		t.Errorf("%v", err)
	}
}

func TestKnownHostsHoldingAnotherKeyTypeStillWorks(t *testing.T) {
	// The server has an ed25519 and an ECDSA host key; known_hosts has only the ECDSA
	// one. The client's first choice is ed25519, which is not on file: it must ask
	// for the type that is, not report a changed key.
	dir := t.TempDir()
	cpriv, csigner := newKey(t)
	_, ed := newKey(t)
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ec, _ := ssh.NewSignerFromKey(ecPriv)
	srv := startServer(t, csigner.PublicKey(), ed, ec)
	e := &env{srv: srv, dir: dir, keyFile: writeKey(t, dir, "id", cpriv, ""), known: filepath.Join(dir, "known_hosts")}
	e.trust(t, ec.PublicKey())
	h, p, _ := net.SplitHostPort(srv.addr)
	port := 0
	fmt.Sscan(p, &port)
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	tun := New(Config{Host: h, Port: port, User: "u", KeyFile: e.keyFile, ConfigFile: filepath.Join(dir, "none"), KnownHosts: e.known, Timeout: 5 * time.Second})
	defer tun.Close()
	conn, err := tun.Dial(ctx(t), "tcp", strings.TrimPrefix(web.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestAKeyTheServerDoesNotKnowIsExplained(t *testing.T) {
	e := setup(t)
	wrong, _ := newKey(t)
	e.cfg.KeyFile = writeKey(t, e.dir, "wrong", wrong, "")
	_, err := New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "ssh-agent") {
		t.Errorf("%v", err)
	}
}

func TestAProtectedKeyPointsToTheAgent(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	e := setup(t)
	priv, _ := newKey(t)
	e.cfg.KeyFile = writeKey(t, e.dir, "locked", priv, "pw")
	_, err := New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "passphrase") || !strings.Contains(err.Error(), "ssh-add") {
		t.Errorf("%v", err)
	}
	e.cfg.KeyFile = filepath.Join(e.dir, "nope")
	if _, err = New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a missing key file is named: %v", err)
	}
}

func TestATargetTheSSHHostCannotReachSaysSo(t *testing.T) {
	e := setup(t)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	tun := New(e.cfg)
	defer tun.Close()
	_, err := tun.Dial(ctx(t), "tcp", dead)
	if err == nil || !strings.Contains(err.Error(), "cannot reach "+dead) {
		t.Errorf("%v", err)
	}
	// The login is still good: a reachable target works afterwards.
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	conn, err := tun.Dial(ctx(t), "tcp", strings.TrimPrefix(web.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if e.srv.logins.Load() != 1 {
		t.Errorf("logins %d", e.srv.logins.Load())
	}
}

func TestAnUnreachableSSHHostIsOneLine(t *testing.T) {
	e := setup(t)
	e.cfg.Host, e.cfg.Port = "127.0.0.1", 1
	_, err := New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "cannot reach ssh host") || strings.Contains(err.Error(), "\n") {
		t.Errorf("%v", err)
	}
}

func TestAfterAClosedTunnelTheNextDialLogsInAgain(t *testing.T) {
	e := setup(t)
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	addr := strings.TrimPrefix(web.URL, "http://")
	tun := New(e.cfg)
	c, err := tun.Dial(ctx(t), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	tun.Close()
	if c, err = tun.Dial(ctx(t), "tcp", addr); err != nil {
		t.Fatal(err)
	}
	c.Close()
	tun.Close()
	if e.srv.logins.Load() != 2 {
		t.Errorf("logins %d", e.srv.logins.Load())
	}
}

func TestNoUserIsAnError(t *testing.T) {
	t.Setenv("USER", "")
	t.Setenv("USERNAME", "") // Windows's name for it
	if _, err := (Config{Host: "h", ConfigFile: filepath.Join(t.TempDir(), "none")}).resolve(); err == nil {
		t.Error("a user is needed")
	}
}

// startAgent serves an in-memory ssh-agent holding priv on a unix socket.
func startAgent(t *testing.T, privs ...crypto.PrivateKey) {
	t.Helper()
	kr := agent.NewKeyring()
	for _, p := range privs {
		if err := kr.Add(agent.AddedKey{PrivateKey: p}); err != nil {
			t.Fatal(err)
		}
	}
	// A socket's path is limited to about 104 bytes (macOS), and t.TempDir, which
	// holds the test's name, is longer than that there.
	dir, err := os.MkdirTemp("", "ag")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(kr, c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
}

func TestTheAgentLogsInWhenThereIsNoKeyFile(t *testing.T) {
	dir := t.TempDir()
	cpriv, csigner := newKey(t)
	_, host := newKey(t)
	srv := startServer(t, csigner.PublicKey(), host)
	e := &env{srv: srv, dir: dir, known: filepath.Join(dir, "known_hosts")}
	e.trust(t, host.PublicKey())
	startAgent(t, cpriv)
	h, p, _ := net.SplitHostPort(srv.addr)
	port := 0
	fmt.Sscan(p, &port)
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	tun := New(Config{Host: h, Port: port, User: "u", ConfigFile: filepath.Join(dir, "none"), KnownHosts: e.known, Timeout: 5 * time.Second})
	defer tun.Close()
	c, err := tun.Dial(ctx(t), "tcp", strings.TrimPrefix(web.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestAProtectedKeyIsUsedThroughTheAgentMatchedByItsPubFile(t *testing.T) {
	dir := t.TempDir()
	cpriv, csigner := newKey(t)
	otherPriv, _ := newKey(t)
	_, host := newKey(t)
	srv := startServer(t, csigner.PublicKey(), host)
	e := &env{srv: srv, dir: dir, known: filepath.Join(dir, "known_hosts")}
	e.trust(t, host.PublicKey())
	locked := writeKey(t, dir, "locked", cpriv, "pw")
	os.WriteFile(locked+".pub", ssh.MarshalAuthorizedKey(csigner.PublicKey()), 0o644)
	startAgent(t, otherPriv, cpriv) // an unrelated key first, as in a busy agent
	h, p, _ := net.SplitHostPort(srv.addr)
	port := 0
	fmt.Sscan(p, &port)
	conf := filepath.Join(dir, "config")
	os.WriteFile(conf, []byte(fmt.Sprintf("Host a\n  HostName %s\n  Port %d\n  User u\n  IdentityFile %s\n  IdentitiesOnly yes\n", h, port, locked)), 0o600)
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	tun := New(Config{Host: "a", ConfigFile: conf, KnownHosts: e.known, Timeout: 5 * time.Second})
	defer tun.Close()
	c, err := tun.Dial(ctx(t), "tcp", strings.TrimPrefix(web.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestAMistypedAliasSaysWhereItWasLookedFor(t *testing.T) {
	e := setup(t)
	conf := filepath.Join(e.dir, "config")
	os.WriteFile(conf, []byte("Host horizon-dev\n    HostName 127.0.0.1\n    User u\n"), 0o600)
	_, err := New(Config{Host: "horizon_dev.invalid", ConfigFile: conf, KnownHosts: e.known, KeyFile: e.keyFile, Timeout: 3 * time.Second}).Dial(ctx(t), "tcp", "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "is not a Host in") || !strings.Contains(err.Error(), "spelled right") {
		t.Errorf("%v", err)
	}
	// A host the config does list is never blamed.
	e.cfg.Host, e.cfg.Port = "horizon-dev", 1
	e.cfg.ConfigFile = conf
	if _, err = New(e.cfg).Dial(ctx(t), "tcp", "127.0.0.1:1"); err == nil || strings.Contains(err.Error(), "spelled right") {
		t.Errorf("a listed alias that refuses is not a typo: %v", err)
	}
}
