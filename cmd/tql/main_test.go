package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/config"
	"github.com/yuuzanameu/tql/internal/connection"
)

func TestNoFileOpensEmptyInsteadOfPrintingUsage(t *testing.T) {
	conns, err := connections(nil, "", 0, 0, 0)
	if err != nil || len(conns) != 0 {
		t.Errorf("no file is not an error and there is no default file: %v %v", conns, err)
	}
}

func TestUsageNamesTheProgramNotItsPath(t *testing.T) {
	for _, arg0 := range []string{
		"/tmp/go-build1674401274/b001/exe/tql", // go run
		"./bin/tql",
		"/home/me/.local/bin/tql",
		"tql",
	} {
		got := usageHeader(arg0)
		if got != "usage: tql [flags] [file.json | file.csv]..." {
			t.Errorf("%q gave %q", arg0, got)
		}
	}
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEachFileIsItsOwnConnectionInTheOrderGiven(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.csv", "x\n1\n2\n")
	b := write(t, dir, "b.json", `[{"y":1}]`)
	conns, err := connections([]string{b, a}, "", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 2 || conns[0].Name() != "b.json" || conns[1].Name() != "a.csv" {
		t.Fatalf("connections %v", names(conns))
	}
	objs, err := conns[1].Objects(context.Background())
	if err != nil || objs[0].Count != 2 {
		t.Errorf("a.csv: %+v %v", objs, err)
	}
}

func TestGeneratedRowsComeLast(t *testing.T) {
	a := write(t, t.TempDir(), "a.csv", "x\n1\n")
	conns, err := connections([]string{a}, "", 5000, 12, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(conns); got != "a.csv, generated rows" {
		t.Errorf("%s", got)
	}
	only, _ := connections(nil, "", 5000, 0, 0)
	if got := names(only); got != "generated rows" {
		t.Errorf("-fake alone: %s", got)
	}
}

func TestObviousMistakesFailAtOnce(t *testing.T) {
	dir := t.TempDir()
	good := write(t, dir, "good.csv", "x\n1\n")
	for _, c := range []struct {
		files  []string
		format string
		want   string
	}{
		{[]string{filepath.Join(dir, "missing.csv")}, "", noSuchFile(filepath.Join(dir, "missing.csv"))},
		{[]string{good, filepath.Join(dir, "missing.csv")}, "", noSuchFile(filepath.Join(dir, "missing.csv"))}, // one bad file spoils the lot
		{[]string{write(t, dir, "data.txt", "x")}, "", "cannot tell the format"},
		{[]string{write(t, dir, "rows.jsonl", "{}")}, "", "JSON Lines"},
		{[]string{good}, "yaml", `unknown format "yaml"`},
	} {
		if _, err := connections(c.files, c.format, 0, 0, 0); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v (format %q): %v, want %q", c.files, c.format, err, c.want)
		}
	}
}

func TestAProblemInsideAFileDoesNotStopStartup(t *testing.T) {
	// The file is fine on the surface, so the command line accepts it. What is
	// wrong with its contents shows up in the sidebar when it is listed.
	dir := t.TempDir()
	bad := write(t, dir, "bad.json", `{"not":"an array"}`)
	conns, err := connections([]string{bad}, "", 0, 0, 0)
	if err != nil {
		t.Fatalf("startup should not fail: %v", err)
	}
	if _, err := conns[0].Objects(context.Background()); err == nil || !strings.Contains(err.Error(), "expected a JSON array") {
		t.Errorf("the problem surfaces when listing: %v", err)
	}
}

func TestAnExplicitFormatAppliesToEveryFile(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "export1", `[{"a":1}]`)
	b := write(t, dir, "export2", `[{"a":1},{"a":2}]`)
	conns, err := connections([]string{a, b}, "json", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{1, 2} {
		objs, err := conns[i].Objects(context.Background())
		if err != nil || objs[0].Count != want {
			t.Errorf("%s: %+v %v", conns[i].Name(), objs, err)
		}
	}
}

func names(conns []connection.Connection) string {
	var out []string
	for _, c := range conns {
		out = append(out, c.Name())
	}
	return strings.Join(out, ", ")
}

func TestSavedConnectionsComeFromTheSettingsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.toml")
	if err := os.WriteFile(path, []byte("[[connection]]\nname='prod'\nkind='typesense'\nhost='h'\napi_key='k'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := func(path string, explicit bool) ([]connection.Connection, error) {
		cfg, err := loadConfig(path, explicit)
		if err != nil {
			return nil, err
		}
		return cfg.Connections(os.Getenv), nil
	}
	conns, err := saved(path, true)
	if err != nil || len(conns) != 1 || conns[0].Name() != "prod" || conns[0].Kind() != connection.KindTypesense {
		t.Fatalf("%v %v", conns, err)
	}
	// A named file that is missing is an error; the default one may be absent.
	if _, err := saved(filepath.Join(dir, "nope.toml"), true); err == nil {
		t.Error("-config with a missing file")
	}
	t.Setenv("XDG_CONFIG_HOME", dir) // no tql/config.toml in it
	conns, err = saved("", false)
	if err != nil || len(conns) != 0 {
		t.Errorf("no default file is no connections: %v %v", conns, err)
	}
	// A broken file is reported with its path.
	if err := os.WriteFile(path, []byte("[[connection]]\nkind='typesense'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := saved(path, true); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("%v", err)
	}
	// The default file is found under XDG_CONFIG_HOME/tql.
	if err := os.MkdirAll(filepath.Join(dir, "tql"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tql", "config.toml"), []byte("[[connection]]\nkind='typesense'\nhost='h2'\napi_key='k'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conns, err = saved("", false)
	if err != nil || len(conns) != 1 || conns[0].Name() != "h2:8108" {
		t.Errorf("the default location: %v %v", conns, err)
	}
}

func TestWriteKeysBringsAnOutOfDateFileUpToTheDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	old := "[keys.table]\nrow_end = [\"end\"]\nup = [\"w\"]\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeDefaultKeys(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	if !strings.Contains(got, `row_end          = ["end", "$", "A"]`) || strings.Contains(got, `["w"]`) {
		t.Errorf("the file's own overrides must not be written back:\n%s", got)
	}
	if bak, _ := os.ReadFile(path + ".bak"); string(bak) != old {
		t.Error("the old file is kept as .bak")
	}
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if km, err := cfg.Keymap(); err != nil || len(km.Keys("table.row_end")) != 3 {
		t.Errorf("%v", err)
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

func TestHelpLeavesOutTheDevelopmentFlags(t *testing.T) {
	fs := flag.NewFlagSet("tql", flag.ContinueOnError)
	var out strings.Builder
	fs.SetOutput(&out)
	for name := range devFlags {
		fs.Int(name, 0, "for development")
	}
	size := fs.Int("page-size", 100, "rows per page")
	*size = 50 // given before -h: the default shown is still 100
	printFlags(fs)
	if got := out.String(); !strings.Contains(got, "-page-size") || !strings.Contains(got, "default 100") || strings.Contains(got, "for development") {
		t.Errorf("%s", got)
	}
}
