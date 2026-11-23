// Package sshtunnel reaches a server through an SSH host: it logs in to the SSH
// server once and then dials the real server from there, in this process, so there
// is no local port to pick or to clash with another tunnel. It is the equivalent of
// `ssh -N -L` for the typical case and deliberately no more: a host (or an alias
// from ~/.ssh/config), a user, a key file or the agent, and the host key checked
// against known_hosts. Password login, jump hosts and ProxyCommand are not here.
package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kevinburke/ssh_config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Config says how to reach the SSH server. Host may be an alias from the SSH config
// file; whatever the other fields leave empty is taken from the alias's entry.
type Config struct {
	Host    string // a host name, or an alias from the config file
	Port    int    // 0: the alias's Port, else 22
	User    string // "": the alias's User, else the current user
	KeyFile string // "": the alias's IdentityFile, else the agent

	// ConfigFile and KnownHosts are where to look (empty: ~/.ssh/config and
	// ~/.ssh/known_hosts). Tests point them elsewhere.
	ConfigFile string
	KnownHosts string
	// Timeout bounds opening the SSH connection (0: 10 seconds).
	Timeout time.Duration
}

// Enabled reports whether any tunnel is asked for.
func (c Config) Enabled() bool { return strings.TrimSpace(c.Host) != "" }

// resolved is a Config with the alias applied.
type resolved struct {
	addr           string // host:port of the SSH server
	user           string
	keyFile        string
	identitiesOnly bool
	inConfig       bool   // the config file has a Host entry for what was given
	configPath     string // the config file that was read ("" if there is none)
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(home(), strings.TrimPrefix(p, "~"))
	}
	return p
}

// resolve applies the SSH config file's entry for the alias.
func (c Config) resolve() (resolved, error) {
	host := strings.TrimSpace(c.Host)
	r := resolved{user: c.User, keyFile: expand(c.KeyFile)}
	port := c.Port
	path := c.ConfigFile
	if path == "" {
		path = filepath.Join(home(), ".ssh", "config")
	}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		r.configPath = path
		if cfg, err := ssh_config.Decode(f); err == nil {
			for _, h := range cfg.Hosts {
				if !h.Matches(host) {
					continue
				}
				for _, pat := range h.Patterns {
					if pat.String() != "*" { // "Host *" matches everything: not an entry for this name
						r.inConfig = true
					}
				}
			}
			if hn, _ := cfg.Get(host, "HostName"); hn != "" {
				host = hn
			}
			if r.user == "" {
				r.user, _ = cfg.Get(strings.TrimSpace(c.Host), "User")
			}
			if port == 0 {
				if p, _ := cfg.Get(strings.TrimSpace(c.Host), "Port"); p != "" {
					port, _ = strconv.Atoi(p)
				}
			}
			if r.keyFile == "" {
				if id, _ := cfg.Get(strings.TrimSpace(c.Host), "IdentityFile"); id != "" {
					r.keyFile = expand(id)
				}
			}
			if v, _ := cfg.Get(strings.TrimSpace(c.Host), "IdentitiesOnly"); strings.EqualFold(v, "yes") {
				r.identitiesOnly = true
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return r, fmt.Errorf("ssh config %s: %w", path, err)
	}
	if port == 0 {
		port = 22
	}
	if r.user == "" {
		r.user = os.Getenv("USER")
	}
	if r.user == "" {
		return r, errors.New("no ssh user: set one, or give the alias a User in ~/.ssh/config")
	}
	r.addr = net.JoinHostPort(host, strconv.Itoa(port))
	return r, nil
}

// Tunnel is a lazily opened SSH connection that dials through itself.
type Tunnel struct {
	cfg Config

	mu     sync.Mutex
	client *ssh.Client
}

// New returns a tunnel. Nothing connects until the first Dial.
func New(cfg Config) *Tunnel { return &Tunnel{cfg: cfg} }

// Dial connects to addr (host:port, as the SSH server sees it) through the tunnel.
// It matches http.Transport.DialContext and pgconn's DialFunc.
func (t *Tunnel) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		cl, err := t.connect(ctx)
		if err != nil {
			return nil, err
		}
		conn, err := cl.Dial(network, addr)
		if err == nil {
			return conn, nil
		}
		var open *ssh.OpenChannelError
		if errors.As(err, &open) {
			// The SSH server answered and refused: it cannot reach addr from there.
			return nil, fmt.Errorf("ssh host %s cannot reach %s: %s", t.cfg.Host, addr, open.Message)
		}
		// The connection itself is gone (the server restarted, the network dropped):
		// forget it and try once with a fresh one.
		t.drop(cl)
		if attempt > 0 {
			return nil, fmt.Errorf("ssh host %s: %w", t.cfg.Host, err)
		}
	}
}

func (t *Tunnel) drop(cl *ssh.Client) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client == cl {
		t.client = nil
	}
	cl.Close()
}

// Close ends the SSH connection.
func (t *Tunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client == nil {
		return nil
	}
	err := t.client.Close()
	t.client = nil
	return err
}

func (t *Tunnel) connect(ctx context.Context) (*ssh.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.client != nil {
		return t.client, nil
	}
	r, err := t.cfg.resolve()
	if err != nil {
		return nil, err
	}
	auth, err := authMethods(r)
	if err != nil {
		return nil, err
	}
	hostKey, err := hostKeyCheck(t.cfg.KnownHosts)
	if err != nil {
		return nil, err
	}
	to := t.cfg.Timeout
	if to <= 0 {
		to = 10 * time.Second
	}
	handshake := func(algs []string) (*ssh.Client, error) {
		conf := &ssh.ClientConfig{
			User: r.user, Auth: auth, HostKeyCallback: hostKey, HostKeyAlgorithms: algs, Timeout: to,
			ClientVersion: "SSH-2.0-tql",
		}
		d := net.Dialer{Timeout: to}
		raw, err := d.DialContext(ctx, "tcp", r.addr)
		if err != nil {
			return nil, fmt.Errorf("cannot reach ssh host %s: %w", r.addr, trimNet(err))
		}
		// The handshake has its own deadline: ClientConfig.Timeout only covers the TCP dial.
		_ = raw.SetDeadline(time.Now().Add(to))
		c, chans, reqs, err := ssh.NewClientConn(raw, r.addr, conf)
		if err != nil {
			raw.Close()
			return nil, err
		}
		_ = raw.SetDeadline(time.Time{})
		return ssh.NewClient(c, chans, reqs), nil
	}
	cl, err := handshake(nil)
	var ke *knownhosts.KeyError
	if errors.As(err, &ke) && len(ke.Want) > 0 {
		// known_hosts holds keys of other types for this host than the one the server
		// offered first: ask for the types on file before calling it a changed key.
		var algs []string
		for _, w := range ke.Want {
			algs = append(algs, w.Key.Type())
		}
		if again, err2 := handshake(algs); err2 == nil {
			cl, err = again, nil
		} else {
			err = err2
		}
	}
	if err != nil {
		if strings.HasPrefix(err.Error(), "cannot reach ssh host") {
			var dns *net.DNSError
			if errors.As(err, &dns) && dns.IsNotFound && !r.inConfig && r.configPath != "" {
				// Most likely a mistyped alias: say where it was looked for.
				return nil, fmt.Errorf("%w (%q is not a Host in %s: is the alias spelled right?)", err, t.cfg.Host, tilde(r.configPath))
			}
			return nil, err
		}
		return nil, friendly(err, r)
	}
	t.client = cl
	return t.client, nil
}

// tilde shortens a path under the home directory for a message.
func tilde(p string) string {
	if h := home(); h != "" && strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

func trimNet(err error) error {
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Err != nil {
		return oe.Err
	}
	return err
}

// friendly turns the library's handshake errors into what the user should do.
func friendly(err error, r resolved) error {
	msg := err.Error()
	var ke *knownhosts.KeyError
	switch {
	case errors.As(err, &ke) && len(ke.Want) == 0:
		return fmt.Errorf("the ssh host %s is not in known_hosts: connect to it once with ssh to trust its key", r.addr)
	case errors.As(err, &ke):
		return fmt.Errorf("the ssh host key of %s CHANGED (it does not match known_hosts): not connecting", r.addr)
	case strings.Contains(msg, "unable to authenticate"):
		return fmt.Errorf("ssh login to %s as %s was refused (no key accepted): check the key file, or load the key into ssh-agent", r.addr, r.user)
	}
	return fmt.Errorf("ssh %s: %s", r.addr, msg)
}

// authMethods builds the ways to log in: the key file if there is one (a protected
// key is taken from the agent instead, matched by its .pub file), otherwise every
// key the agent holds.
func authMethods(r resolved) ([]ssh.AuthMethod, error) {
	var signers []ssh.Signer
	var keyProblem error
	if r.keyFile != "" {
		s, err := loadKey(r.keyFile)
		switch {
		case err == nil:
			signers = append(signers, s)
		case errors.Is(err, errProtected):
			keyProblem = err
		default:
			return nil, err
		}
	}
	useAgent := r.keyFile == "" || keyProblem != nil || !r.identitiesOnly
	if useAgent {
		if as, err := agentSigners(); err == nil {
			if r.keyFile != "" && r.identitiesOnly {
				as = onlyMatching(as, r.keyFile)
			}
			signers = append(signers, as...)
		}
	}
	if len(signers) == 0 {
		switch {
		case keyProblem != nil:
			return nil, fmt.Errorf("%w: add it to ssh-agent (ssh-add %s) and try again", keyProblem, r.keyFile)
		case r.keyFile != "":
			return nil, fmt.Errorf("the key %s could not be used and ssh-agent has no matching key", r.keyFile)
		}
		return nil, errors.New("no ssh key: give a key file (or an alias with IdentityFile), or start ssh-agent with a key loaded")
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signers...)}, nil
}

var errProtected = errors.New("the ssh key is protected by a passphrase")

func loadKey(path string) (ssh.Signer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ssh key: %w", trimPath(err))
	}
	s, err := ssh.ParsePrivateKey(b)
	if err != nil {
		var pm *ssh.PassphraseMissingError
		if errors.As(err, &pm) {
			return nil, errProtected
		}
		return nil, fmt.Errorf("ssh key %s: %w", path, err)
	}
	return s, nil
}

func trimPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Path, pe.Err)
	}
	return err
}

func agentSigners() ([]ssh.Signer, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, errors.New("no ssh-agent")
	}
	conn, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return nil, err
	}
	// The connection stays open for as long as the signers are used (one handshake).
	return agent.NewClient(conn).Signers()
}

// onlyMatching keeps the agent keys that are the public half of the key file, as
// IdentitiesOnly does: the .pub file beside it tells which key that is.
func onlyMatching(all []ssh.Signer, keyFile string) []ssh.Signer {
	b, err := os.ReadFile(keyFile + ".pub")
	if err != nil {
		return nil
	}
	want, _, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return nil
	}
	var out []ssh.Signer
	for _, s := range all {
		if string(s.PublicKey().Marshal()) == string(want.Marshal()) {
			out = append(out, s)
		}
	}
	return out
}

// hostKeyCheck verifies the server against known_hosts.
func hostKeyCheck(path string) (ssh.HostKeyCallback, error) {
	if path == "" {
		path = filepath.Join(home(), ".ssh", "known_hosts")
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("there is no known_hosts file (%s): connect to the ssh host once with ssh to trust its key", path)
		}
		return nil, fmt.Errorf("known_hosts: %w", trimPath(err))
	}
	return cb, nil
}
