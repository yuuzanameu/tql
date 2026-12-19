package connection

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"tql/internal/source"
	"tql/internal/source/postgres"
	"tql/internal/sshtunnel"
)

// KindPostgres is a PostgreSQL server (one database).
const KindPostgres = "postgres"

// PostgresSettings is what it takes to reach a database.
type PostgresSettings struct {
	Name     string // what the sidebar shows; empty means database@host:port
	Host     string
	Port     int // 0: 5432
	User     string
	Password string
	// PasswordEnv names the variable the password came from (see TypesenseSettings.APIKeyEnv).
	PasswordEnv string
	Database    string
	SSLMode     string // "" lets the driver pick (prefer)
	// SSH, if set, reaches the server through an SSH host.
	SSH SSHSettings
}

type pgConn struct {
	s PostgresSettings

	// root is set on a sibling: the connection it was made from, whose name it
	// carries with its own database after it.
	root   *pgConn
	mu     sync.Mutex
	client *postgres.Client
	tunnel *sshtunnel.Tunnel
}

// Close ends the pool and the SSH connection, if any.
func (c *pgConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		c.client.Close()
		c.client = nil
	}
	if c.tunnel != nil {
		return c.tunnel.Close()
	}
	return nil
}

// Rest drops the idle connections to this database (see postgres.Client.Rest).
func (c *pgConn) Rest() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		c.client.Rest()
	}
}

// Postgres is a connection to one database: its schemas are headings in the
// sidebar and their tables, views and materialized views the objects. It only
// ever reads.
func Postgres(s PostgresSettings) Connection { return &pgConn{s: s, tunnel: s.SSH.tunnel()} }

// PostgresSettings makes the connection recognisable to the settings code.
func (c *pgConn) PostgresSettings() PostgresSettings { return c.s }

func (c *pgConn) Name() string {
	if c.root != nil {
		return c.root.Name() + "/" + c.s.Database
	}
	if n := strings.TrimSpace(c.s.Name); n != "" {
		return n
	}
	port := c.s.Port
	if port == 0 {
		port = postgres.DefaultPort
	}
	host := net.JoinHostPort(strings.TrimSpace(c.s.Host), strconv.Itoa(port))
	if c.s.Database == "" {
		return host
	}
	return c.s.Database + "@" + host
}

func (c *pgConn) Kind() string { return KindPostgres }

// db opens the pool the first time it is needed. A failure to connect shows up on
// the first query, not here, and is not remembered, so retrying works.
func (c *pgConn) db() (*postgres.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		return c.client, nil
	}
	cl, err := postgres.New(postgres.Config{
		Host: c.s.Host, Port: c.s.Port, User: c.s.User, Password: c.s.Password,
		Database: c.s.Database, SSLMode: c.s.SSLMode, Dial: dialer(c.tunnel),
	})
	if err != nil {
		return nil, err
	}
	c.client = cl
	return cl, nil
}

// Objects lists the tables, grouped by schema. The count is the server's
// estimate (pg_class.reltuples), absent for views and for tables it has not
// counted yet.
func (c *pgConn) Objects(ctx context.Context) ([]Object, error) {
	cl, err := c.db()
	if err != nil {
		return nil, err
	}
	tables, err := cl.Tables(ctx)
	if err != nil {
		return nil, err
	}
	objs := make([]Object, len(tables))
	for i, t := range tables {
		n := -1
		if t.Estimate > 0 && t.Kind != "view" {
			n = int(t.Estimate)
		}
		objs[i] = Object{Name: t.Schema + "." + t.Name, Group: t.Schema, Label: t.Name, Count: n}
	}
	return objs, nil
}

func (c *pgConn) Open(_ context.Context, o Object) (source.Source, error) {
	schema, name := o.Group, o.Label
	if schema == "" || name == "" {
		var ok bool
		if schema, name, ok = strings.Cut(o.Name, "."); !ok {
			return nil, fmt.Errorf("%s: %q is not schema.table", c.Name(), o.Name)
		}
	}
	cl, err := c.db()
	if err != nil {
		return nil, err
	}
	est := int64(0)
	if o.Count > 0 {
		est = int64(o.Count)
	}
	return postgres.NewSource(cl, postgres.Table{Schema: schema, Name: name, Estimate: est}), nil
}

var _ Querier = (*pgConn)(nil)

// RunQuery runs text as typed, over a connection that is allowed to write.
func (c *pgConn) RunQuery(ctx context.Context, text string) (source.QueryResult, error) {
	cl, err := c.db()
	if err != nil {
		return source.QueryResult{}, err
	}
	return cl.Run(ctx, text, MaxQueryRows)
}

// QueryLanguage is PostgreSQL's own dialect.
func (c *pgConn) QueryLanguage() string { return "postgresql" }

var _ Databases = (*pgConn)(nil)

// Database is the database this connection is for.
func (c *pgConn) Database() string { return c.s.Database }

// Databases lists the server's databases that can be connected to.
func (c *pgConn) Databases(ctx context.Context) ([]string, error) {
	cl, err := c.db()
	if err != nil {
		return nil, err
	}
	return cl.Databases(ctx)
}

// Sibling is a connection to another database of the same server. It is named
// after the one the family started from, with its database.
func (c *pgConn) Sibling(database string) Connection {
	root := c
	if c.root != nil {
		root = c.root
	}
	s := root.s
	s.Database = database
	sib := &pgConn{s: s, tunnel: s.SSH.tunnel()}
	if database != root.s.Database {
		sib.root = root
	} else if strings.TrimSpace(s.Name) == "" {
		sib.s.Name = root.Name()
	}
	return sib
}
