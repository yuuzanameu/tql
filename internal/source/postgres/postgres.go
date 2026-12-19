// Package postgres is a read-only PostgreSQL client and a source.Source over one
// table, view or materialized view. Every session is opened with
// default_transaction_read_only, so even a bug here cannot write.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultPort is PostgreSQL's own default.
const DefaultPort = 5432

// Config says where a server is and how to log in.
type Config struct {
	Host     string
	Port     int // 0: DefaultPort
	User     string
	Password string
	Database string
	SSLMode  string // disable, allow, prefer (default), require, verify-ca, verify-full

	// Dial, if set, opens every connection (to reach the server through an SSH tunnel).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	// ConnectTimeout bounds opening a connection (0: 5 seconds).
	ConnectTimeout time.Duration
}

// Client holds the pool of connections to one database. The pool is read-only and
// is what the interface uses (listing, schema, pages of rows). A second, writable
// pool is made only if the user runs a query of their own.
type Client struct {
	cfg  Config
	pool *pgxpool.Pool

	mu     sync.Mutex
	writer *pgxpool.Pool
	wcfg   *pgxpool.Config
}

// New returns a client. Nothing connects until the first query.
func New(cfg Config) (*Client, error) {
	pc, err := pgxpool.ParseConfig(cfg.url())
	if err != nil {
		return nil, fmt.Errorf("bad connection settings: %w", errors.Unwrap(err))
	}
	to := cfg.ConnectTimeout
	if to <= 0 {
		to = 5 * time.Second
	}
	pc.ConnConfig.ConnectTimeout = to
	if cfg.Dial != nil {
		pc.ConnConfig.DialFunc = cfg.Dial
	}
	pc.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pc.ConnConfig.RuntimeParams["application_name"] = "tql"
	pc.MaxConns = 4
	pc.MinConns = 0
	pool, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		return nil, err
	}
	// What the user's own queries run on: the same server and login, but allowed to write.
	wc := pc.Copy()
	wc.ConnConfig.RuntimeParams = map[string]string{"application_name": "tql query"}
	wc.MaxConns = 2
	return &Client{cfg: cfg, pool: pool, wcfg: wc}, nil
}

// Rest drops the connections that are not in use, and those in use once they are
// done, so that nothing keeps the database busy. The next use connects again.
func (c *Client) Rest() {
	c.pool.Reset()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writer != nil {
		c.writer.Reset()
	}
}

// Close ends every connection.
func (c *Client) Close() {
	c.pool.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writer != nil {
		c.writer.Close()
		c.writer = nil
	}
}

func (cfg Config) url() string {
	port := cfg.Port
	if port == 0 {
		port = DefaultPort
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "localhost"
	}
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: "/" + cfg.Database}
	switch {
	case cfg.User != "" && cfg.Password != "":
		u.User = url.UserPassword(cfg.User, cfg.Password)
	case cfg.User != "":
		u.User = url.User(cfg.User)
	}
	if m := strings.TrimSpace(cfg.SSLMode); m != "" {
		u.RawQuery = url.Values{"sslmode": {m}}.Encode()
	}
	return u.String()
}

// Table names one relation.
type Table struct {
	Schema, Name string
	Kind         string // "table", "view", "materialized view", "foreign table", "partitioned table"
	Estimate     int64  // pg_class.reltuples; <= 0 when the server has not counted
}

// ident quotes a schema-qualified name for use in SQL.
func (t Table) ident() string { return pgx.Identifier{t.Schema, t.Name}.Sanitize() }

const listSQL = `
SELECT n.nspname, c.relname, c.relkind::text, c.reltuples::bigint
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r','p','v','m','f')
  AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
  AND NOT c.relispartition
ORDER BY n.nspname, c.relname`

var relkinds = map[string]string{
	"r": "table", "p": "partitioned table", "v": "view", "m": "materialized view", "f": "foreign table",
}

// Tables lists what can be browsed, by schema and name. Partitions are left out
// (their parent shows them all) and so are the system schemas.
func (c *Client) Tables(ctx context.Context) ([]Table, error) {
	rows, err := c.pool.Query(ctx, listSQL)
	if err != nil {
		return nil, tidy(err)
	}
	defer rows.Close()
	var out []Table
	for rows.Next() {
		var t Table
		var kind string
		if err := rows.Scan(&t.Schema, &t.Name, &kind, &t.Estimate); err != nil {
			return nil, tidy(err)
		}
		t.Kind = relkinds[kind]
		out = append(out, t)
	}
	return out, tidy(rows.Err())
}

// Databases lists the databases that accept connections, templates left out.
func (c *Client) Databases(ctx context.Context) ([]string, error) {
	rows, err := c.pool.Query(ctx, `SELECT datname FROM pg_database WHERE datallowconn AND NOT datistemplate ORDER BY datname`)
	if err != nil {
		return nil, tidy(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, tidy(err)
		}
		out = append(out, name)
	}
	return out, tidy(rows.Err())
}

// tidy turns the driver's error into one line a sidebar row can show.
func tidy(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("the server did not answer in time")
	case errors.Is(err, context.Canceled):
		return err
	}
	if i := strings.Index(msg, "\n"); i >= 0 {
		msg = msg[:i]
	}
	return errors.New(msg)
}
