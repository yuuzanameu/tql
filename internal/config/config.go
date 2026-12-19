// Package config reads and edits tql's settings files, which have one format:
// config.toml holds what applies everywhere ([keys.*], [format]) and each
// workspace's workspace.toml its connections, colour and protected.
//
//	# $XDG_CONFIG_HOME/tql/config.toml  (or ~/.config/tql/config.toml)
//
//	[keys.table]                        # optional: change what keys do (tql -print-keys
//	page_next = "n"                     # lists every action and its keys)
//	retry = []                          # an empty list unbinds an action
//
//	# $XDG_CONFIG_HOME/tql/workspaces/default/workspace.toml
//
//	colour = "red"                      # optional
//	protected = true                    # ask before a destructive query
//
//	[[connection]]
//	name = "prod"                       # what the sidebar shows (default host:port)
//	kind = "typesense"
//	host = "search.example.com"
//	port = 443                          # default 8108
//	protocol = "https"                  # default http
//	api_key_env = "TYPESENSE_API_KEY"   # or: api_key = "..."
//	collections = ["books"]             # only if the key cannot list collections
//	# path = "/typesense"               # when the server is behind a proxy
//
//	[[connection]]
//	name = "app db"                     # default database@host:port
//	kind = "postgres"
//	host = "localhost"
//	port = 5432                         # default 5432
//	user = "reader"
//	password_env = "PGPASSWORD"         # or: password = "..."; may be left out
//	database = "app"
//	sslmode = "prefer"                  # disable, allow, prefer, require, verify-ca, verify-full
//
// Any connection can be reached through an SSH host (the equivalent of
// ssh -N -L): ssh is a host name or an alias from ~/.ssh/config, which supplies the
// user and key file too; host and port are then as that SSH host sees the server.
//
//	ssh = "horizon-dev"
//	# ssh_user = "me"  ssh_port = 22  ssh_key = "~/.ssh/id_ed25519"   # all optional
//
// The host key is checked against ~/.ssh/known_hosts (connect once with ssh to add it).
// Keys protected by a passphrase are used through ssh-agent.
//
// Give tql a read-only key: one allowed collections:list, collections:get and
// documents:search is enough. The file holds the key if it says api_key, so keep it
// private.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"tql/internal/connection"
	"tql/internal/keymap"
)

// Connection is one [[connection]] table.
type Connection struct {
	Name        string   `toml:"name"`
	Kind        string   `toml:"kind"`
	Host        string   `toml:"host"`
	Port        int      `toml:"port"`
	Protocol    string   `toml:"protocol"`
	Path        string   `toml:"path"`
	APIKey      string   `toml:"api_key"`
	APIKeyEnv   string   `toml:"api_key_env"`
	Collections []string `toml:"collections"`

	// postgres
	User        string `toml:"user"`
	Password    string `toml:"password"`
	PasswordEnv string `toml:"password_env"`
	Database    string `toml:"database"`
	SSLMode     string `toml:"sslmode"`

	// ssh: reach the server through an SSH host (any kind)
	SSH        string `toml:"ssh"`
	SSHPort    int    `toml:"ssh_port"`
	SSHUser    string `toml:"ssh_user"`
	SSHKeyFile string `toml:"ssh_key"`
}

func (c *Connection) sshSettings() connection.SSHSettings {
	return connection.SSHSettings{Host: strings.TrimSpace(c.SSH), Port: c.SSHPort, User: c.SSHUser, KeyFile: c.SSHKeyFile}
}

// checkSSH validates the ssh settings, which any kind may carry.
func (c *Connection) checkSSH() error {
	if strings.TrimSpace(c.SSH) == "" {
		if c.SSHPort != 0 || c.SSHUser != "" || c.SSHKeyFile != "" {
			return errors.New("ssh_port, ssh_user and ssh_key need ssh = \"host or alias\"")
		}
		return nil
	}
	if c.SSHPort < 0 || c.SSHPort > 65535 {
		return fmt.Errorf("ssh_port %d is not a port", c.SSHPort)
	}
	return nil
}

// Config is the whole file.
type Config struct {
	Entries []Connection `toml:"connection"`

	// The workspace's own settings: in a workspace.toml, or in config.toml for the
	// default workspace. See Tint.
	Colour    string `toml:"colour"`
	Color     string `toml:"color"`
	Protected bool   `toml:"protected"`

	// Queries names the pool of saved queries a workspace uses (see package
	// queries); "" until one is chosen.
	Queries string `toml:"queries"`

	// Format says how the query editor formats SQL: a program that reads the text on
	// standard input and writes the result on standard output.
	Format Format `toml:"format"`

	// Keys are the [keys.*] tables: for each context, action name to the key or keys.
	// Read loosely and checked in Keymap, since the toml package ignores a value of
	// the wrong kind where a table is expected.
	Keys any `toml:"keys"`
}

// Keymap is the key map the file asks for: the defaults with its [keys.*] settings
// applied, or the first mistake in them.
func (c Config) Keymap() (keymap.Map, error) {
	o, err := overrides(c.Keys)
	if err != nil {
		return keymap.Map{}, err
	}
	return keymap.Default().With(o)
}

// overrides turns the loosely read [keys] value into the tables it must be.
func overrides(raw any) (keymap.Overrides, error) {
	if raw == nil {
		return nil, nil
	}
	top, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("keys must be tables such as [keys.table], not a %T", raw)
	}
	out := keymap.Overrides{}
	for ctx, v := range top {
		inner, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("keys.%s must be a table of actions (up = [\"up\", \"k\"]), not a %T", ctx, v)
		}
		out[ctx] = inner
	}
	return out, nil
}

// DefaultPath is where the file is looked for: $XDG_CONFIG_HOME/tql/config.toml,
// or ~/.config/tql/config.toml.
func DefaultPath() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "tql", "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "tql", "config.toml")
}

// Load reads and checks the file at path. A file that is not there is an empty
// configuration unless mustExist (the user named it).
func Load(path string, mustExist bool) (Config, error) {
	if path == "" {
		return Config{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && !mustExist {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("%s: %w", path, unwrapPath(err))
	}
	cfg, err := Parse(string(data), os.Getenv)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// Parse reads the text of a configuration. getenv resolves api_key_env.
func Parse(text string, getenv func(string) string) (Config, error) {
	var cfg Config
	md, err := toml.Decode(text, &cfg)
	if err != nil {
		return Config{}, err
	}
	// A misspelt setting must not be silently ignored: api_kye would leave a
	// connection with no key and a confusing 401 later.
	for _, key := range md.Undecoded() {
		if key[0] == "keys" {
			continue // [keys.*] is read loosely above and checked by Keymap
		}
		return Config{}, fmt.Errorf("unknown setting %s", key)
	}
	if _, err := cfg.Keymap(); err != nil {
		return Config{}, err
	}
	if _, err := cfg.Tint(); err != nil {
		return Config{}, err
	}
	seen := map[string]bool{}
	for i := range cfg.Entries {
		c := &cfg.Entries[i]
		label := fmt.Sprintf("connection #%d", i+1)
		if c.Name != "" {
			label = fmt.Sprintf("connection %q", c.Name)
		}
		if err := c.check(getenv); err != nil {
			return Config{}, fmt.Errorf("%s: %w", label, err)
		}
		name := c.displayName()
		if seen[name] {
			return Config{}, fmt.Errorf("%s: another connection is already called %q", label, name)
		}
		seen[name] = true
	}
	return cfg, nil
}

func (c *Connection) displayName() string {
	if c.isPostgres() {
		return connection.Postgres(c.pgSettings("")).Name()
	}
	return connection.Typesense(c.settings("")).Name()
}

func (c *Connection) isPostgres() bool {
	return strings.ToLower(strings.TrimSpace(c.Kind)) == connection.KindPostgres
}

func (c *Connection) pgSettings(password string) connection.PostgresSettings {
	return connection.PostgresSettings{
		Name: c.Name, Host: c.Host, Port: c.Port, User: c.User, Password: password,
		PasswordEnv: c.PasswordEnv, Database: c.Database, SSLMode: strings.ToLower(strings.TrimSpace(c.SSLMode)),
		SSH: c.sshSettings(),
	}
}

// checkPostgres validates a kind = "postgres" connection.
func (c *Connection) checkPostgres(getenv func(string) string) error {
	if strings.TrimSpace(c.Host) == "" {
		return errors.New("needs a host")
	}
	if strings.TrimSpace(c.Database) == "" {
		return errors.New("needs a database")
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("port %d is not a port", c.Port)
	}
	switch c.pgSettings("").SSLMode {
	case "", "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return fmt.Errorf("sslmode must be disable, allow, prefer, require, verify-ca or verify-full, not %q", c.SSLMode)
	}
	switch {
	case c.Password != "" && c.PasswordEnv != "":
		return errors.New("give password or password_env, not both")
	case c.PasswordEnv != "" && getenv(c.PasswordEnv) == "":
		return fmt.Errorf("password_env %s is not set", c.PasswordEnv)
	}
	return nil
}

func (c *Connection) check(getenv func(string) string) error {
	if err := c.checkSSH(); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(c.Kind)) {
	case connection.KindTypesense:
	case connection.KindPostgres:
		return c.checkPostgres(getenv)
	case "":
		return errors.New(`needs a kind (kind = "typesense" or "postgres")`)
	default:
		return fmt.Errorf("unknown kind %q (use %q or %q)", c.Kind, connection.KindTypesense, connection.KindPostgres)
	}
	if strings.TrimSpace(c.Host) == "" {
		return errors.New("needs a host")
	}
	switch strings.ToLower(strings.TrimSpace(c.Protocol)) {
	case "", "http", "https":
	default:
		return fmt.Errorf("protocol must be http or https, not %q", c.Protocol)
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("port %d is not a port", c.Port)
	}
	switch {
	case c.APIKey != "" && c.APIKeyEnv != "":
		return errors.New("give api_key or api_key_env, not both")
	case c.APIKey == "" && c.APIKeyEnv == "":
		return errors.New("needs an API key (api_key = \"...\" or api_key_env = \"NAME\")")
	case c.APIKeyEnv != "" && getenv(c.APIKeyEnv) == "":
		return fmt.Errorf("api_key_env %s is not set", c.APIKeyEnv)
	}
	return nil
}

func (c *Connection) settings(key string) connection.TypesenseSettings {
	return connection.TypesenseSettings{
		Name: c.Name, Host: c.Host, Port: c.Port, Protocol: strings.ToLower(strings.TrimSpace(c.Protocol)),
		Path: c.Path, APIKey: key, APIKeyEnv: c.APIKeyEnv, Collections: c.Collections, SSH: c.sshSettings(),
	}
}

// Connections builds the saved connections, in file order. getenv resolves
// api_key_env.
func (c Config) Connections(getenv func(string) string) []connection.Connection {
	out := make([]connection.Connection, 0, len(c.Entries))
	for _, x := range c.Entries {
		if x.isPostgres() {
			pw := x.Password
			if x.PasswordEnv != "" {
				pw = getenv(x.PasswordEnv)
			}
			out = append(out, connection.Postgres(x.pgSettings(pw)))
			continue
		}
		key := x.APIKey
		if x.APIKeyEnv != "" {
			key = getenv(x.APIKeyEnv)
		}
		out = append(out, connection.Typesense(x.settings(key)))
	}
	return out
}

// Format is the [format] table: command = ["sqlfluff", "format", "--dialect", "{dialect}", "-"].
// {dialect} becomes the connection's dialect (postgres, mysql, sqlite, ansi). Without a
// command a default (sqlfluff) is used.
type Format struct {
	Command []string `toml:"command"`
}
