// Package connection is what the sidebar needs from a data source: a name, a
// list of the things that can be opened (with counts), and a way to open one.
//
// Only two kinds exist, a file and a generated-rows connection used for
// development; a Typesense server joins them later. A connection is just
// settings plus a way to list and open its objects. There is no "connect" step:
// whatever has to happen (parsing a file, an HTTP request) happens when objects
// are listed or opened, and failures come back as errors the sidebar shows.
package connection

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/sshtunnel"
)

// Object is one thing a connection offers to open: a file's table, a
// Typesense collection.
type Object struct {
	Name  string // unique within the connection (a Postgres table is "schema.table")
	Count int    // number of rows, or -1 when unknown
	// Group is the heading the sidebar nests the object under (a Postgres schema);
	// empty for a connection whose objects are one flat list. Label is what the
	// sidebar shows for the object inside its group ("" shows Name).
	Group string
	Label string
}

// Display is the text the sidebar shows for the object.
func (o Object) Display() string {
	if o.Label != "" {
		return o.Label
	}
	return o.Name
}

// Connection is one entry in the sidebar.
type Connection interface {
	// Name is what the sidebar shows for the connection.
	Name() string
	// Kind is KindFile or KindGenerated for now; a server adds its own.
	Kind() string
	// Objects lists what can be opened. It may do real work (read a file, ask a
	// server), so callers run it off the UI thread. A failure is returned, not
	// remembered: calling Objects again retries.
	Objects(ctx context.Context) ([]Object, error)
	// Open returns the data of one object.
	Open(ctx context.Context, o Object) (source.Source, error)
}

// The kinds of connection.
const (
	KindFile      = "file"
	KindGenerated = "generated"
)

// OneOff reports whether c is a file (or the generated rows) opened for a quick
// look, as opposed to a saved connection to a server. A one-off has exactly one
// thing to open, so the sidebar shows it as a single entry, not a tree, and lists
// it after the saved connections.
func OneOff(c Connection) bool {
	k := c.Kind()
	return k == KindFile || k == KindGenerated
}

// Title is the label for a tab showing object o: its own name. Two objects with the
// same name from different connections get the same label (the tab bar is narrow, and
// a long connection name would crowd the object's name out); the tab's tooltip and the
// sidebar say which is which.
func Title(_ Connection, o Object) string { return o.Name }

// single is a connection with exactly one object, named like the connection.
type single struct {
	name, kind string
	count      int
	src        source.Source
}

// FromSource wraps an existing source as a connection with one object of the
// same name. count is the row count, or -1 if unknown.
func FromSource(name, kind string, count int, src source.Source) Connection {
	return &single{name: name, kind: kind, count: count, src: src}
}

func (s *single) Name() string { return s.name }
func (s *single) Kind() string { return s.kind }

func (s *single) Objects(context.Context) ([]Object, error) {
	return []Object{{Name: s.name, Count: s.count}}, nil
}

func (s *single) Open(_ context.Context, o Object) (source.Source, error) {
	if o.Name != s.name {
		return nil, fmt.Errorf("%s has no object %q", s.name, o.Name)
	}
	return s.src, nil
}

// Editable is implemented by connections whose settings can be changed in the
// Connections view. A file has a path and a format; the generated rows have
// nothing to edit and do not implement it.
type Editable interface {
	// Settings returns the file path and the explicit format ("" for by extension).
	Settings() (path, format string)
}

// Settings is what a saved connection is made from: the settings file holds one per
// [[connection]] table. TypesenseSettings and PostgresSettings are the two.
type Settings interface{ settingsKind() string }

func (TypesenseSettings) settingsKind() string { return KindTypesense }
func (PostgresSettings) settingsKind() string  { return KindPostgres }

// SettingsOf returns the saved settings a connection was built from, if it is a
// saved kind (a server) rather than a file.
func SettingsOf(c Connection) (Settings, bool) {
	switch e := c.(type) {
	case TypesenseEditable:
		return e.TypesenseSettings(), true
	case PostgresEditable:
		return e.PostgresSettings(), true
	}
	return nil, false
}

// PostgresEditable is implemented by Postgres connections, whose settings can be
// changed in the Connections view.
type PostgresEditable interface {
	PostgresSettings() PostgresSettings
}

// SSHSettings asks for a server to be reached through an SSH host (see package
// sshtunnel). Host is a name or an alias from ~/.ssh/config; the rest may be left
// empty when the alias says it. A connection with no Host is reached directly.
type SSHSettings struct {
	Host    string
	Port    int
	User    string
	KeyFile string
}

// Enabled reports whether a tunnel is asked for.
func (s SSHSettings) Enabled() bool { return strings.TrimSpace(s.Host) != "" }

// tunnel makes the tunnel for these settings, or nil when there is none.
func (s SSHSettings) tunnel() *sshtunnel.Tunnel {
	if !s.Enabled() {
		return nil
	}
	return sshtunnel.New(sshtunnel.Config{Host: s.Host, Port: s.Port, User: s.User, KeyFile: s.KeyFile})
}

// dialer is the tunnel's Dial, or nil.
func dialer(t *sshtunnel.Tunnel) func(context.Context, string, string) (net.Conn, error) {
	if t == nil {
		return nil
	}
	return t.Dial
}

// Querier is implemented by a connection that can run text the user writes (SQL, or
// another text language one day). It is separate from everything the interface does
// for the UI, which only ever reads: what this runs is the user's own business, and a
// DROP TABLE they type is run. A connection with no such language (Typesense, a file)
// does not implement it, and there is no query editor for it.
type Querier interface {
	RunQuery(ctx context.Context, text string) (source.QueryResult, error)
}

// QueryLanguage is optionally implemented by a Querier to say which dialect it speaks,
// by the name of a syntax lexer ("postgresql", "mysql", "sqlite"...), so that the
// editor colours the text the right way. Without it the editor uses generic SQL.
type QueryLanguage interface {
	QueryLanguage() string
}

// MaxQueryRows is how many rows of a result are kept.
const MaxQueryRows = 1000

// Databases is a server holding several databases, one of which this connection
// is for. Another one is reached with a sibling connection: the same server and
// login, its own pool, never saved.
//
// One that also has a Rest method is asked to let go of its database when the
// user switches away from it (so that it can be dropped, say).
type Databases interface {
	Databases(context.Context) ([]string, error)
	Database() string
	Sibling(database string) Connection
}

// Resting is a connection that can drop what it holds open and pick it up later.
type Resting interface{ Rest() }
