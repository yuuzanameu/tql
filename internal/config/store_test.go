package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/connection"
)

func ts(name, host string) connection.TypesenseSettings {
	return connection.TypesenseSettings{Name: name, Host: host, Port: 8108, APIKey: "k-" + name}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, path string) []string {
	t.Helper()
	cfg, err := Load(path, true)
	if err != nil {
		t.Fatalf("what was written must read back: %v\n%s", err, read(t, path))
	}
	var out []string
	for _, c := range cfg.Connections(os.Getenv) {
		out = append(out, c.Name())
	}
	return out
}

const hand = `# my tql settings
# (edited by hand)

[keys.table]
page_next = "."   # I like dots
page_prev = ","

# the production search
[[connection]]
name = "prod"
kind = "typesense"
host = "search.example.com"
port = 443
protocol = "https"
api_key = "secret"   # read-only key

# staging, for testing
[[connection]]
name = "staging"
kind = "typesense"
host = "staging.example.com"
api_key_env = "STAGING_KEY"
collections = [
  "books",
  "authors",
]

# trailing note about the file
`

func TestAddingToAMissingFileCreatesItPrivately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "tql", "config.toml")
	if err := (Store{Path: path}).Add(ts("local", "127.0.0.1")); err != nil {
		t.Fatal(err)
	}
	if got := names(t, path); len(got) != 1 || got[0] != "local" {
		t.Errorf("%v", got)
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("a file with an API key in it is private: %v %v", info, err)
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Error("there was nothing to back up")
	}
	if want := "[[connection]]\nname = \"local\"\nkind = \"typesense\"\nhost = \"127.0.0.1\"\nport = 8108\napi_key = \"k-local\"\n"; read(t, path) != want {
		t.Errorf("the table as written:\n%s", read(t, path))
	}
}

func TestAddingLeavesTheRestOfAHandWrittenFileAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(hand), 0o640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAGING_KEY", "x")
	if err := (Store{Path: path}).Add(ts("new", "n.example.com")); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if !strings.HasPrefix(got, strings.TrimRight(hand, "\n")) {
		t.Errorf("everything that was there is untouched, comments included:\n%s", got)
	}
	if !strings.HasSuffix(got, "[[connection]]\nname = \"new\"\nkind = \"typesense\"\nhost = \"n.example.com\"\nport = 8108\napi_key = \"k-new\"\n") {
		t.Errorf("the new table is at the end:\n%s", got)
	}
	if want := []string{"prod", "staging", "new"}; strings.Join(names(t, path), ",") != strings.Join(want, ",") {
		t.Errorf("%v", names(t, path))
	}
	if read(t, path+".bak") != hand {
		t.Error("the file it replaced is kept as .bak")
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Errorf("permissions are kept: %v", info.Mode().Perm())
	}
	if info, _ := os.Stat(path + ".bak"); runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Errorf("and the backup's match: %v", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("a temporary file was left behind: %s", e.Name())
		}
	}
}

func TestReplacingKeepsPlaceAndCommentsAndChangesOnlyThatTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte(hand), 0o600)
	t.Setenv("STAGING_KEY", "x")
	renamed := connection.TypesenseSettings{Name: "production", Host: "search.example.com", Port: 443, Protocol: "https", APIKey: "rotated"}
	if err := (Store{Path: path}).Replace("prod", renamed); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	for _, keep := range []string{"# my tql settings", "# (edited by hand)", `page_next = "."   # I like dots`, "# the production search", "# staging, for testing", "# trailing note about the file",
		`name = "staging"`, "api_key_env = \"STAGING_KEY\"", "collections = [\n  \"books\",\n  \"authors\",\n]"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q was lost:\n%s", keep, got)
		}
	}
	if strings.Contains(got, `name = "prod"`) || strings.Contains(got, `api_key = "secret"`) || strings.Contains(got, "read-only key") {
		t.Errorf("the old table is gone (a comment inside it goes with it):\n%s", got)
	}
	if !strings.Contains(got, "# the production search\n[[connection]]\nname = \"production\"") {
		t.Errorf("the comment above it stays, the table keeps its place:\n%s", got)
	}
	if strings.Join(names(t, path), ",") != "production,staging" {
		t.Errorf("%v", names(t, path))
	}
	// Replacing something that is not there adds it.
	if err := (Store{Path: path}).Replace("nobody", ts("added", "a.example.com")); err != nil {
		t.Fatal(err)
	}
	if strings.Join(names(t, path), ",") != "production,staging,added" {
		t.Errorf("%v", names(t, path))
	}
	// Replacing with what is already there writes nothing.
	before := read(t, path)
	_ = os.Remove(path + ".bak")
	if err := (Store{Path: path}).Replace("added", ts("added", "a.example.com")); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != before {
		t.Error("no change")
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Error("and no new backup")
	}
}

func TestRemovingTakesTheTableAndItsCommentOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte(hand), 0o600)
	t.Setenv("STAGING_KEY", "x")
	if err := (Store{Path: path}).Remove("prod"); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if strings.Contains(got, "production search") || strings.Contains(got, `"prod"`) || strings.Contains(got, "secret") {
		t.Errorf("the table and the comment above it are gone:\n%s", got)
	}
	for _, keep := range []string{"# my tql settings", `page_next = "."   # I like dots`, "# staging, for testing", `name = "staging"`, "# trailing note about the file"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q was lost:\n%s", keep, got)
		}
	}
	if strings.Contains(got, "\n\n\n") {
		t.Errorf("no gap left wider than the others:\n%s", got)
	}
	if strings.Join(names(t, path), ",") != "staging" {
		t.Errorf("%v", names(t, path))
	}
	// Removing the last one leaves the keys and the notes.
	if err := (Store{Path: path}).Remove("staging"); err != nil {
		t.Fatal(err)
	}
	got = read(t, path)
	if len(names(t, path)) != 0 || !strings.Contains(got, "[keys.table]") || !strings.Contains(got, "# trailing note about the file") {
		t.Errorf("the rest stays:\n%s", got)
	}
	// Removing what is not there does nothing.
	before := read(t, path)
	if err := (Store{Path: path}).Remove("ghost"); err != nil || read(t, path) != before {
		t.Errorf("%v", err)
	}
}

func TestASecretFromTheEnvironmentIsNeverWrittenOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	s := connection.TypesenseSettings{Name: "ci", Host: "h", APIKey: "the-real-secret", APIKeyEnv: "TS_KEY"}
	if err := (Store{Path: path}).Add(s); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if strings.Contains(got, "the-real-secret") || !strings.Contains(got, `api_key_env = "TS_KEY"`) || strings.Contains(got, "api_key =") {
		t.Errorf("the reference is saved, not the secret:\n%s", got)
	}
	t.Setenv("TS_KEY", "from-env")
	if got := names(t, path); len(got) != 1 {
		t.Error("and it reads back")
	}
}

func TestAwkwardValuesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	s := connection.TypesenseSettings{
		Name: `The "main" one \ ünï 日本 <a&b>`, Host: "h.example.com", Port: 9, Protocol: "https", Path: "/ts/v1",
		APIKey: "k\"ey\\with\ttabs", Collections: []string{"a b", `c"d`, "é"},
	}
	if err := (Store{Path: path}).Add(s); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, true)
	if err != nil || len(cfg.Entries) != 1 {
		t.Fatalf("%v\n%s", err, read(t, path))
	}
	e := cfg.Entries[0]
	if e.Name != s.Name || e.Host != s.Host || e.Port != 9 || e.Protocol != "https" || e.Path != "/ts/v1" || e.APIKey != s.APIKey ||
		strings.Join(e.Collections, "|") != strings.Join(s.Collections, "|") {
		t.Errorf("round trip: %+v\n%s", e, read(t, path))
	}
	if strings.Contains(read(t, path), "\\u003c") {
		t.Error("angle brackets are not escaped like HTML")
	}
}

func TestAFileItCannotEditSafelyIsLeftAlone(t *testing.T) {
	cases := map[string]string{
		"inline tables": "connection = [{ name = 'a', kind = 'typesense', host = 'h', api_key = 'k' }]\n",
		"not valid":     "[[connection]]\nkind = 'typesense'\n",
		"unknown key":   "colr = 'red'\n",
	}
	for name, content := range cases {
		path := filepath.Join(t.TempDir(), "config.toml")
		_ = os.WriteFile(path, []byte(content), 0o600)
		err := (Store{Path: path}).Add(ts("x", "h"))
		if err == nil {
			t.Errorf("%s: expected a refusal", name)
			continue
		}
		if read(t, path) != content {
			t.Errorf("%s: the file was changed", name)
		}
		if _, e := os.Stat(path + ".bak"); e == nil {
			t.Errorf("%s: a backup of a file that was not touched", name)
		}
		if name == "inline tables" && !strings.Contains(err.Error(), "cannot edit in place") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnEditThatWouldBreakTheFileIsNotWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte(hand), 0o600)
	t.Setenv("STAGING_KEY", "x")
	// A second connection called "prod": the file would no longer read back.
	err := (Store{Path: path}).Add(ts("prod", "other.example.com"))
	if err == nil || !strings.Contains(err.Error(), "already called") {
		t.Errorf("%v", err)
	}
	if read(t, path) != hand {
		t.Error("the file is exactly as it was")
	}
	if _, e := os.Stat(path + ".bak"); e == nil {
		t.Error("no backup for a write that did not happen")
	}
}

func TestASymlinkedFileIsWrittenThroughNotReplaced(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "tql.toml")
	_ = os.MkdirAll(filepath.Dir(real), 0o755)
	_ = os.WriteFile(real, []byte(hand), 0o600)
	link := filepath.Join(dir, "config.toml")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here")
	}
	t.Setenv("STAGING_KEY", "x")
	if err := (Store{Path: link}).Add(ts("new", "n.example.com")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is still a link")
	}
	if !strings.Contains(read(t, real), `name = "new"`) {
		t.Error("the file it points to was updated")
	}
	if _, err := os.Stat(real + ".bak"); err != nil {
		t.Error("the backup sits beside the real file")
	}
}

func TestNoPathMeansNoSaving(t *testing.T) {
	if err := (Store{}).Add(ts("x", "h")); err == nil || !strings.Contains(err.Error(), "nowhere to save") {
		t.Errorf("%v", err)
	}
}

func TestAWriteThatFailsLeavesTheOriginal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	_ = os.WriteFile(path, []byte(hand), 0o600)
	t.Setenv("STAGING_KEY", "x")
	if runtime.GOOS == "windows" {
		t.Skip("a folder cannot be made unwritable this way")
	}
	if err := os.Chmod(dir, 0o500); err != nil { // not writable: no temp file, no backup
		t.Skip("cannot change permissions")
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := (Store{Path: path}).Add(ts("new", "n.example.com")); err == nil {
		t.Fatal("expected an error")
	}
	if read(t, path) != hand {
		t.Error("the original is intact")
	}
}

func TestAddedTablesComeOutInTheOrderAdded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, n := range []string{"a", "b", "c"} {
		if err := (Store{Path: path}).Add(ts(n, n+".example.com")); err != nil {
			t.Fatal(err)
		}
	}
	if err := (Store{Path: path}).Remove("b"); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Path: path}).Replace("a", ts("a2", "a2.example.com")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(t, path), ","); got != "a2,c" {
		t.Errorf("%s\n%s", got, read(t, path))
	}
	if strings.Contains(read(t, path), "\n\n\n") || !strings.HasSuffix(read(t, path), "\n") {
		t.Errorf("tidy:\n%q", read(t, path))
	}
}

func TestWriteKeysReplacesEveryKeyTableAndKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte(hand), 0o600)
	t.Setenv("STAGING_KEY", "x")
	// hand has a [keys.table] of its own: it is replaced, the connections stay, and the
	// old file is kept.
	tables := "[keys.shell]\nquit = [\"x\"]\n\n[keys.table]\nup = [\"up\"]\nrow_end = [\"end\", \"$\"]\n"
	if err := (Store{Path: path}).WriteKeys(tables); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if !strings.Contains(got, "[keys.table]\nup = [\"up\"]\nrow_end = [\"end\", \"$\"]") || strings.Count(got, "[keys.table]") != 1 {
		t.Fatalf("replaced:\n%s", got)
	}
	if read(t, path+".bak") != hand {
		t.Error("the file as it was is kept as .bak")
	}
	cfg, err := Load(path, true)
	if err != nil {
		t.Fatalf("it must read back: %v\n%s", err, got)
	}
	if km, err := cfg.Keymap(); err != nil || km.Keys("shell.quit")[0] != "x" || len(km.Keys("table.row_end")) != 2 {
		t.Errorf("%v", err)
	}
	if n := names(t, path); len(n) != 2 {
		t.Errorf("both connections are still there: %v", n)
	}
	// Writing again changes nothing (and a second run is not an error).
	if err := (Store{Path: path}).WriteKeys(tables); err != nil || read(t, path) != got {
		t.Errorf("idempotent: %v", err)
	}

	// Several key tables in different places are all replaced, by one set where the first was.
	scattered := "[keys.shell]\nquit = [\"q\"]\n\n[[connection]]\nname = \"a\"\nkind = \"typesense\"\nhost = \"h\"\napi_key = \"k\"\n\n# mine\n[keys.table]\nup = [\"w\"]\n"
	_ = os.WriteFile(path, []byte(scattered), 0o600)
	if err := (Store{Path: path}).WriteKeys(tables); err != nil {
		t.Fatal(err)
	}
	got = read(t, path)
	if strings.Count(got, "[keys.shell]") != 1 || strings.Count(got, "[keys.table]") != 1 || !strings.Contains(got, "# mine") || strings.Contains(got, `["w"]`) {
		t.Errorf("%s", got)
	}
	if strings.Index(got, "[keys.shell]") > strings.Index(got, "[[connection]]") {
		t.Errorf("the new tables go where the first old one was:\n%s", got)
	}
	if _, err := Load(path, true); err != nil {
		t.Errorf("%v\n%s", err, got)
	}

	// A file with only connections gets the tables at the end, and nothing else moves.
	only := "# mine\n[[connection]]\nname = \"a\"\nkind = \"typesense\"\nhost = \"h\"\napi_key = \"k\"\n"
	_ = os.WriteFile(path, []byte(only), 0o600)
	if err := (Store{Path: path}).WriteKeys(tables); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); !strings.HasPrefix(got, only) || !strings.Contains(got, "[keys.table]") {
		t.Errorf("%s", got)
	}
	// A missing file is created with just the keys.
	fresh := filepath.Join(t.TempDir(), "n", "config.toml")
	if err := (Store{Path: fresh}).WriteKeys(tables); err != nil || !strings.HasPrefix(read(t, fresh), tables) {
		t.Errorf("%v %q", err, read(t, fresh))
	}
	// Key settings written some other way (an inline table) are not guessed at.
	inline := "keys = { shell = { quit = [\"q\"] } }\n"
	_ = os.WriteFile(path, []byte(inline), 0o600)
	if err := (Store{Path: path}).WriteKeys(tables); err == nil || read(t, path) != inline {
		t.Errorf("an inline keys table is left alone: %v", err)
	}
}

func TestPostgresConnectionsAreWrittenAndReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	st := Store{Path: path}
	pg := connection.PostgresSettings{Name: "app", Host: "db", Port: 5433, User: "reader", Password: "pw \"q\"", Database: "shop", SSLMode: "require"}
	if err := st.Add(pg); err != nil {
		t.Fatal(err)
	}
	if err := st.Add(ts("search", "s.example.com")); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	conns := cfg.Connections(os.Getenv)
	got, ok := conns[0].(connection.PostgresEditable)
	if !ok || got.PostgresSettings() != pg {
		t.Fatalf("round trip: %+v", conns[0])
	}
	// A password from the environment is written as a reference, never the secret.
	env := connection.PostgresSettings{Name: "ci", Host: "h", Password: "secret-value", PasswordEnv: "PGPW", Database: "d"}
	if err := st.Replace("app", env); err != nil {
		t.Fatal(err)
	}
	if b := read(t, path); strings.Contains(b, "secret-value") || !strings.Contains(b, `password_env = "PGPW"`) {
		t.Errorf("only the reference is written:\n%s", b)
	}
	if err := st.Remove("ci"); err != nil {
		t.Fatal(err)
	}
	if n := names(t, path); len(n) != 1 || n[0] != "search" {
		t.Errorf("%v", n)
	}
}

func TestSSHSettingsAreWrittenAndReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	st := Store{Path: path}
	a := ts("search", "127.0.0.1")
	a.SSH = connection.SSHSettings{Host: "horizon-dev"}
	b := connection.PostgresSettings{Name: "db", Host: "10.0.0.5", Database: "d", SSH: connection.SSHSettings{Host: "bastion", User: "me", Port: 2222, KeyFile: "~/.ssh/k"}}
	if err := st.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := st.Add(b); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	conns := cfg.Connections(os.Getenv)
	if conns[0].(connection.TypesenseEditable).TypesenseSettings().SSH != a.SSH || conns[1].(connection.PostgresEditable).PostgresSettings().SSH != b.SSH {
		t.Errorf("round trip:\n%s", read(t, path))
	}
	// Turning the tunnel off removes the lines.
	a.SSH = connection.SSHSettings{}
	if err := st.Replace("search", a); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Split(read(t, path), "[[connection]]")[1], "ssh") {
		t.Errorf("no tunnel, no ssh keys:\n%s", read(t, path))
	}
}

func TestWriteKeysAddsACommentedFormatExampleOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	st := Store{Path: path}
	if err := st.WriteKeys("[keys.table]\nup = [\"up\"]\n"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "# [format]") || !strings.Contains(string(got), "# command = [\"sqlfluff\"") {
		t.Fatalf("the example is written:\n%s", got)
	}
	if _, err := Load(path, true); err != nil {
		t.Errorf("and it is only comments: %v", err)
	}
	if err := st.WriteKeys("[keys.table]\nup = [\"k\"]\n"); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(path)
	if strings.Count(string(again), "[format]") != 1 {
		t.Errorf("not written twice:\n%s", again)
	}
	// A file that already has a live [format] gets none.
	if err := os.WriteFile(path, []byte("[format]\ncommand = [\"pg_format\", \"-\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteKeys("[keys.table]\nup = [\"up\"]\n"); err != nil {
		t.Fatal(err)
	}
	live, _ := os.ReadFile(path)
	if strings.Contains(string(live), "# [format]") {
		t.Errorf("no example next to a live setting:\n%s", live)
	}
}
