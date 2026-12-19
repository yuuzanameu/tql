package connection

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yuuzanameu/tql/internal/sshtunnel/sshtest"
)

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestATypesenseServerIsReachedThroughAnSSHAliasFromTheConfig(t *testing.T) {
	ssh := sshtest.Setup(t)
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 200, `[{"name":"books","num_documents":7,"fields":[]}]`)
	})
	s.SSH = SSHSettings{Host: "tunnel-host"}
	c := Typesense(s)
	defer c.(interface{ Close() error }).Close()
	objs, err := c.Objects(context.Background())
	if err != nil || len(objs) != 1 || objs[0].Count != 7 {
		t.Fatalf("%v %v", objs, err)
	}
	if target := net.JoinHostPort(s.Host, itoa(s.Port)); !contains(ssh.Forwards(), target) {
		t.Errorf("the request went through the SSH host to %s: %v", target, ssh.Forwards())
	}
	if ssh.Logins() != 1 {
		t.Errorf("one login: %d", ssh.Logins())
	}
	if got := c.(TypesenseEditable).TypesenseSettings(); got.SSH.Host != "tunnel-host" {
		t.Errorf("the settings keep the tunnel: %+v", got.SSH)
	}
}

func TestWithoutSSHNothingGoesThroughATunnel(t *testing.T) {
	ssh := sshtest.Setup(t)
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 200, `[]`) })
	if _, err := Typesense(s).Objects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(ssh.Forwards()) != 0 || ssh.Logins() != 0 {
		t.Error("a direct connection never touches SSH")
	}
}

func TestAnSSHProblemShowsAsTheConnectionsError(t *testing.T) {
	sshtest.Setup(t)
	s := tsServer(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 200, `[]`) })
	s.SSH = SSHSettings{Host: "no-such-alias.invalid", Port: 1, User: "u", KeyFile: "~/.ssh/id_test"}
	_, err := Typesense(s).Objects(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ssh host") {
		t.Errorf("%v", err)
	}
}

func TestAPostgresServerIsDialledThroughTheTunnelToo(t *testing.T) {
	ssh := sshtest.Setup(t)
	// Not a Postgres server, just something that accepts: what matters is where the
	// connection was made from.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	for _, c := range p {
		port = port*10 + int(c-'0')
	}
	c := Postgres(PostgresSettings{Host: h, Port: port, Database: "d", SSLMode: "disable", SSH: SSHSettings{Host: "tunnel-host"}})
	defer c.(interface{ Close() error }).Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Objects(ctx); err == nil {
		t.Fatal("the stand-in is not a database")
	}
	if !contains(ssh.Forwards(), ln.Addr().String()) {
		t.Errorf("pgx dialled through the tunnel: %v", ssh.Forwards())
	}
}

func TestPostgresNamesItsDialectForTheEditor(t *testing.T) {
	c := Postgres(PostgresSettings{Host: "h", Database: "d"})
	if l, ok := c.(QueryLanguage); !ok || l.QueryLanguage() != "postgresql" {
		t.Errorf("%v %v", l, ok)
	}
}
