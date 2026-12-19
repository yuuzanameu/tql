package connection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/typesense"
	"github.com/yuuzanameu/tql/internal/sshtunnel"
)

// KindTypesense is a Typesense server.
const KindTypesense = "typesense"

// TypesenseSettings is what it takes to reach a Typesense server.
type TypesenseSettings struct {
	Name     string // what the sidebar shows; empty means host:port
	Host     string
	Port     int    // 0: 8108
	Protocol string // "http" (default) or "https"
	Path     string // a URL prefix when the server is behind a proxy
	APIKey   string
	// APIKeyEnv names the environment variable the key came from. A connection
	// loaded that way keeps pointing at the variable when it is saved again, rather
	// than writing the secret into the settings file.
	APIKeyEnv string
	// Collections names the collections to list when the API key may search them
	// but not list them (a search-only key). Empty: ask the server.
	Collections []string
	// SSH, if set, reaches the server through an SSH host.
	SSH SSHSettings
}

type tsConn struct {
	s      TypesenseSettings
	client *typesense.Client
	tunnel *sshtunnel.Tunnel
}

// Close ends the SSH connection, if there is one.
func (c *tsConn) Close() error {
	if c.tunnel == nil {
		return nil
	}
	return c.tunnel.Close()
}

// Typesense is a connection to one Typesense server: its collections are the
// objects, each opening as a table. It only ever reads.
func Typesense(s TypesenseSettings) Connection {
	t := s.SSH.tunnel()
	return &tsConn{s: s, tunnel: t, client: typesense.New(typesense.Config{
		Host: s.Host, Port: s.Port, Protocol: s.Protocol, Path: s.Path, APIKey: s.APIKey, Dial: dialer(t),
	})}
}

// Settings makes the connection editable in the Connections view.
func (c *tsConn) TypesenseSettings() TypesenseSettings { return c.s }

func (c *tsConn) Name() string {
	if n := strings.TrimSpace(c.s.Name); n != "" {
		return n
	}
	port := c.s.Port
	if port == 0 {
		port = typesense.DefaultPort
	}
	return net.JoinHostPort(strings.TrimSpace(c.s.Host), strconv.Itoa(port))
}

func (c *tsConn) Kind() string { return KindTypesense }

// Objects lists the collections with their document counts. A key that cannot list
// collections falls back to the names given in the settings, counts unknown.
func (c *tsConn) Objects(ctx context.Context) ([]Object, error) {
	cols, err := c.client.Collections(ctx)
	if err != nil {
		if typesense.Forbidden(err) {
			if len(c.s.Collections) > 0 {
				objs := make([]Object, len(c.s.Collections))
				for i, n := range c.s.Collections {
					objs[i] = Object{Name: n, Count: -1}
				}
				return objs, nil
			}
			return nil, errors.New("this API key cannot list collections (name them in the config: collections = [...])")
		}
		return nil, err
	}
	objs := make([]Object, len(cols))
	for i, col := range cols {
		objs[i] = Object{Name: col.Name, Count: int(col.NumDocuments)}
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].Name < objs[j].Name })
	return objs, nil
}

func (c *tsConn) Open(_ context.Context, o Object) (source.Source, error) {
	if strings.TrimSpace(o.Name) == "" {
		return nil, fmt.Errorf("%s: no collection named", c.Name())
	}
	return typesense.NewSource(c.client, o.Name), nil
}

// TypesenseEditable is implemented by Typesense connections, whose settings can
// be changed in the Connections view.
type TypesenseEditable interface {
	TypesenseSettings() TypesenseSettings
}
