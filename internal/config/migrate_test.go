package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const oldFile = `# my settings

colour = "red"
protected = true

[keys.table]
retry = "R"

# the search box
[[connection]]
name = "search"
kind = "typesense"
host = "h"
api_key_env = "NOT_SET_HERE"

[format]
command = ["x"]

[[connection]]
name = "db"
kind = "postgres"
host = "h"
database = "d"
password = "p"
`

func TestConnectionsMoveToTheDefaultWorkspace(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "config.toml"), filepath.Join(dir, "workspaces", "default", "workspace.toml")
	_ = os.WriteFile(from, []byte(oldFile), 0o600)
	backup, err := MoveToWorkspace(from, to)
	if err != nil || backup == "" {
		t.Fatal(backup, err)
	}
	if read(t, backup) != oldFile {
		t.Error("the old file is kept")
	}
	want := "# my settings\n\n[keys.table]\nretry = \"R\"\n\n[format]\ncommand = [\"x\"]\n"
	if got := read(t, from); got != want {
		t.Errorf("what stays:\n%q", got)
	}
	moved := read(t, to)
	for _, s := range []string{`colour = "red"`, "protected = true", "# the search box\n[[connection]]", `password = "p"`, `api_key_env = "NOT_SET_HERE"`} {
		if !strings.Contains(moved, s) {
			t.Errorf("%q missing from:\n%s", s, moved)
		}
	}
	if info, _ := os.Stat(to); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Error("private")
	}
	// Once done there is nothing to do.
	if backup, err := MoveToWorkspace(from, to); err != nil || backup != "" {
		t.Errorf("%q %v", backup, err)
	}
}

func TestNothingIsMovedWhenItWouldNotBeSafe(t *testing.T) {
	for name, c := range map[string]struct{ from, existing string }{
		"the workspace already has a file": {oldFile, "# mine\n"},
		"inline tables":                    {"connection = [{ name = 'a', kind = 'typesense', host = 'h', api_key = 'k' }]\n", ""},
	} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, "config.toml"), filepath.Join(dir, "w.toml")
		_ = os.WriteFile(from, []byte(c.from), 0o600)
		if c.existing != "" {
			_ = os.WriteFile(to, []byte(c.existing), 0o600)
		}
		if _, err := MoveToWorkspace(from, to); err == nil {
			t.Errorf("%s: expected a refusal", name)
		}
		if read(t, from) != c.from || c.existing != "" && read(t, to) != c.existing {
			t.Errorf("%s: something was changed", name)
		}
	}
}
