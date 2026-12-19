package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const good = `
[[connection]]
name = "prod"
kind = "typesense"
host = "search.example.com"
port = 443
protocol = "https"
api_key = "secret"
collections = ["books", "authors"]
path = "/ts"

[[connection]]
kind = "Typesense"
host = "localhost"
api_key_env = "TS_KEY"
`

func TestParsingAGoodFile(t *testing.T) {
	cfg, err := Parse(good, env(map[string]string{"TS_KEY": "from-env"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Entries) != 2 {
		t.Fatalf("%d connections", len(cfg.Entries))
	}
	conns := cfg.Connections(env(map[string]string{"TS_KEY": "from-env"}))
	if conns[0].Name() != "prod" || conns[1].Name() != "localhost:8108" {
		t.Errorf("names: %q %q (the second defaults to host:port)", conns[0].Name(), conns[1].Name())
	}
	for _, c := range conns {
		if c.Kind() != connection.KindTypesense || connection.OneOff(c) {
			t.Error("saved Typesense connections, not one-offs")
		}
	}
	s := conns[0].(connection.TypesenseEditable).TypesenseSettings()
	if s.Host != "search.example.com" || s.Port != 443 || s.Protocol != "https" || s.APIKey != "secret" || s.Path != "/ts" || len(s.Collections) != 2 {
		t.Errorf("settings %+v", s)
	}
	if k := conns[1].(connection.TypesenseEditable).TypesenseSettings().APIKey; k != "from-env" {
		t.Errorf("the key is read from the environment: %q", k)
	}
}

func TestAnEmptyFileIsNoConnections(t *testing.T) {
	cfg, err := Parse("", env(nil))
	if err != nil || len(cfg.Entries) != 0 {
		t.Errorf("%v %v", cfg, err)
	}
	if got := cfg.Connections(env(nil)); len(got) != 0 {
		t.Error("none")
	}
}

func TestMistakesAreNamedPrecisely(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"no kind", "[[connection]]\nhost='h'\napi_key='k'", `connection #1: needs a kind`},
		{"unknown kind", "[[connection]]\nname='x'\nkind='mysql'\nhost='h'\napi_key='k'", `connection "x": unknown kind "mysql"`},
		{"no host", "[[connection]]\nkind='typesense'\napi_key='k'", "needs a host"},
		{"bad protocol", "[[connection]]\nkind='typesense'\nhost='h'\nprotocol='ftp'\napi_key='k'", `protocol must be http or https, not "ftp"`},
		{"bad port", "[[connection]]\nkind='typesense'\nhost='h'\nport=70000\napi_key='k'", "port 70000 is not a port"},
		{"no key", "[[connection]]\nkind='typesense'\nhost='h'", "needs an API key"},
		{"both keys", "[[connection]]\nkind='typesense'\nhost='h'\napi_key='k'\napi_key_env='X'", "not both"},
		{"env unset", "[[connection]]\nkind='typesense'\nhost='h'\napi_key_env='NOPE'", "api_key_env NOPE is not set"},
		{"typo", "[[connection]]\nkind='typesense'\nhost='h'\napi_kye='k'", "unknown setting connection.api_kye"},
		{"typo at the top", "colr='red'", "unknown setting colr"},
		{"duplicate", "[[connection]]\nname='a'\nkind='typesense'\nhost='h'\napi_key='k'\n[[connection]]\nname='a'\nkind='typesense'\nhost='h2'\napi_key='k'", `another connection is already called "a"`},
		{"duplicate default names", "[[connection]]\nkind='typesense'\nhost='h'\napi_key='k'\n[[connection]]\nkind='typesense'\nhost='h'\napi_key='k2'", `already called "h:8108"`},
		{"postgres without a database", "[[connection]]\nkind='postgres'\nhost='h'", "needs a database"},
		{"postgres bad sslmode", "[[connection]]\nkind='postgres'\nhost='h'\ndatabase='d'\nsslmode='sometimes'", "sslmode"},
		{"postgres both passwords", "[[connection]]\nkind='postgres'\nhost='h'\ndatabase='d'\npassword='p'\npassword_env='X'", "not both"},
		{"postgres unset password_env", "[[connection]]\nkind='postgres'\nhost='h'\ndatabase='d'\npassword_env='NOPE'", "NOPE is not set"},
		{"ssh details without ssh", "[[connection]]\nkind='typesense'\nhost='h'\napi_key='k'\nssh_user='me'", "need ssh"},
		{"bad ssh port", "[[connection]]\nkind='typesense'\nhost='h'\napi_key='k'\nssh='j'\nssh_port=70000", "ssh_port"},
		{"not toml", "this is = = not toml", "toml"},
		{"wrong type", "[[connection]]\nkind='typesense'\nhost='h'\nport='eight'\napi_key='k'", "port"},
	}
	for _, c := range cases {
		_, err := Parse(c.text, env(nil))
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(c.want)) {
			t.Errorf("%s: %v, want it to say %q", c.name, err, c.want)
		}
	}
}

func TestLoadingFromDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	cfg, err := Load(path, false)
	if err != nil || len(cfg.Entries) != 0 {
		t.Errorf("a missing default file is fine: %v %v", cfg, err)
	}
	if _, err := Load(path, true); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), noSuchFile(path)) {
		t.Errorf("a file the user named must exist: %v", err)
	}
	if err := os.WriteFile(path, []byte("[[connection]]\nkind='typesense'\nhost='h'\napi_key='k'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path, true)
	if err != nil || len(cfg.Entries) != 1 {
		t.Fatalf("%v %v", cfg, err)
	}
	if err := os.WriteFile(path, []byte("[[connection]]\nkind='typesense'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, false); err == nil || !strings.Contains(err.Error(), path+": ") {
		t.Errorf("errors say which file: %v", err)
	}
	if cfg, err := Load("", true); err != nil || len(cfg.Entries) != 0 {
		t.Error("no path, no config")
	}
	if _, err := Load(dir, true); err == nil {
		t.Error("a directory is not a config file")
	}
}

// Where the folder is on each system is tested in package paths.
func TestDefaultPathIsInTheSettingsFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got := DefaultPath(); got != filepath.Join(dir, "tql", "config.toml") {
		t.Errorf("%s", got)
	}
}

func TestKeySettingsAreReadFromTheFile(t *testing.T) {
	cfg, err := Parse(`
[keys.table]
page_next = "."
page_prev = ","
up = ["up", "w"]
retry = []

[keys.shell]
toggle_sidebar = "ctrl+y"
next_tab = "alt+n alt+m"

[keys.viewer]
search = ["f", "/"]

[[connection]]
kind = "typesense"
host = "h"
api_key = "k"
`, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	km, err := cfg.Keymap()
	if err != nil {
		t.Fatal(err)
	}
	has := func(id string, keys ...string) bool {
		got := km.Keys(id)
		if len(got) != len(keys) {
			return false
		}
		for i := range got {
			if got[i] != keys[i] {
				return false
			}
		}
		return true
	}
	if !has(keymap.TablePageNext, ".") || !has(keymap.TablePagePrev, ",") || !has(keymap.TableUp, "up", "w") || !has(keymap.TableRetry) {
		t.Errorf("table keys: %v %v %v %v", km.Keys(keymap.TablePageNext), km.Keys(keymap.TablePagePrev), km.Keys(keymap.TableUp), km.Keys(keymap.TableRetry))
	}
	if !has(keymap.ToggleSidebar, "ctrl+y") || !has(keymap.NextTab, "alt+n alt+m") || !has(keymap.ViewerSearch, "f", "/") {
		t.Error("shell and viewer keys")
	}
	if !has(keymap.TableDown, "down", "j") || !has(keymap.Quit, "q") {
		t.Error("everything not mentioned keeps its default")
	}
	if len(cfg.Entries) != 1 {
		t.Error("the connections next to the keys are still read")
	}
}

func TestNoKeySettingsMeansTheDefaults(t *testing.T) {
	cfg, err := Parse("", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	km, err := cfg.Keymap()
	if err != nil || km.Display(keymap.TablePageNext) != "n" {
		t.Errorf("%v %v", km.Display(keymap.TablePageNext), err)
	}
}

func TestKeyMistakesAreReportedWithTheFile(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"unknown action", "[keys.table]\npage_nxt = 'n'", `keys.table: unknown action "page_nxt" (did you mean page_next?)`},
		{"unknown section", "[keys.tabel]\nup = 'k'", "keys.tabel: unknown section (did you mean table?)"},
		{"bad key", "[keys.table]\nup = 'ctlr+k'", `keys.table.up: "ctlr" is not a modifier`},
		{"esc", "[keys.viewer]\nfold = 'esc'", "esc cannot be rebound"},
		{"conflict", "[keys.table]\npage_next = 'k'", "k is bound to both table.up and table.page_next"},
		{"shell hides", "[keys.table]\nup = 'ctrl+b'", "shell keys work everywhere"},
		{"a number", "[keys.table]\nup = 5", "string or a list of strings"},
		{"keys at the top", "keys = 'k'", "keys must be tables"},
		{"a context that is not a table", "[keys]\ntable = 'k'", "keys.table must be a table of actions"},
	}
	for _, c := range cases {
		_, err := Parse(c.text, env(nil))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", c.name, err, c.want)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "c.toml")
	if err := os.WriteFile(path, []byte("[keys.table]\nup = 'ctlr+k'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, true); err == nil || !strings.HasPrefix(err.Error(), path+": keys.table.up") {
		t.Errorf("Load says which file: %v", err)
	}
}

func TestPostgresConnectionsLoad(t *testing.T) {
	cfg, err := Parse("[[connection]]\nkind='postgres'\nhost='db.example.com'\nport=5433\nuser='u'\npassword_env='PW'\ndatabase='app'\nsslmode='require'", env(map[string]string{"PW": "secret"}))
	if err != nil {
		t.Fatal(err)
	}
	conns := cfg.Connections(env(map[string]string{"PW": "secret"}))
	if len(conns) != 1 || conns[0].Kind() != "postgres" || conns[0].Name() != "app@db.example.com:5433" {
		t.Fatalf("one postgres connection named after its database and host: %v", conns)
	}
}

func TestSSHSettingsLoadForEveryKind(t *testing.T) {
	cfg, err := Parse("[[connection]]\nname='a'\nkind='typesense'\nhost='127.0.0.1'\napi_key='k'\nssh='horizon-dev'\n"+
		"[[connection]]\nname='b'\nkind='postgres'\nhost='10.0.0.5'\ndatabase='d'\nssh='bastion'\nssh_user='me'\nssh_port=2222\nssh_key='~/.ssh/k'", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	conns := cfg.Connections(env(nil))
	if got := conns[0].(connection.TypesenseEditable).TypesenseSettings().SSH; got != (connection.SSHSettings{Host: "horizon-dev"}) {
		t.Errorf("typesense: %+v", got)
	}
	if got := conns[1].(connection.PostgresEditable).PostgresSettings().SSH; got != (connection.SSHSettings{Host: "bastion", User: "me", Port: 2222, KeyFile: "~/.ssh/k"}) {
		t.Errorf("postgres: %+v", got)
	}
}

func TestFormatCommandIsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[format]\ncommand = [\"pg_format\", \"-\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, true)
	if err != nil || len(cfg.Format.Command) != 2 || cfg.Format.Command[0] != "pg_format" {
		t.Errorf("%v %v", cfg.Format, err)
	}
	if err := os.WriteFile(path, []byte("[format]\ncomand = [\"x\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, true); err == nil {
		t.Error("a misspelt setting is an error")
	}
}

// noSuchFile is what this system says about opening a path that is not there.
func noSuchFile(path string) string {
	_, err := os.Open(path)
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return "(the path exists)"
	}
	return pe.Err.Error()
}
