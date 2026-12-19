package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/connection"
)

func TestAWorkspaceIsAFolder(t *testing.T) {
	d := Dir{Path: filepath.Join(t.TempDir(), "workspaces")}
	if all, err := d.List(); err != nil || len(all) != 0 {
		t.Fatalf("none yet: %v %v", all, err)
	}
	for _, n := range []string{"staging", "Acme prod"} {
		if err := d.Create(n); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Mkdir(filepath.Join(d.Path, "by hand"), 0o755)
	_ = os.Mkdir(filepath.Join(d.Path, ".hidden"), 0o755)
	_ = os.WriteFile(filepath.Join(d.Path, "a file"), nil, 0o644)
	all, _ := d.List()
	var names []string
	for _, e := range all {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ","); got != "Acme prod,by hand,staging" {
		t.Errorf("%q", got)
	}
	if info, err := os.Stat(d.Store("staging").Path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("its file is private: %v %v", info, err)
	}
	if cfg, err := d.Load("by hand"); err != nil || len(cfg.Entries) != 0 {
		t.Errorf("an empty folder is an empty workspace: %v", err)
	}
}

func TestNamesThatCannotBeGiven(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	if err := d.Create("staging"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"", "staging", "STAGING", "default", "a/b", "..", ".x", " x"} {
		if err := d.Create(n); err == nil {
			t.Errorf("%q should be refused", n)
		}
	}
}

func TestConnectionsAreSavedInTheWorkspacesOwnFile(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	if err := d.Create("w"); err != nil {
		t.Fatal(err)
	}
	set := connection.TypesenseSettings{Name: "search", Host: "h", APIKey: "k"}
	if err := d.Store("w").Add(set); err != nil {
		t.Fatal(err)
	}
	cfg, err := d.Load("w")
	if err != nil || len(cfg.Entries) != 1 || cfg.Entries[0].Name != "search" {
		t.Fatalf("%v %+v", err, cfg.Entries)
	}
	text, _ := os.ReadFile(d.Store("w").Path)
	if !strings.HasPrefix(string(text), "# A tql workspace") {
		t.Error("the comments stay")
	}
}

func TestSettingsAndMistakes(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	write := func(s string) {
		_ = os.MkdirAll(filepath.Join(d.Path, "w"), 0o700)
		if err := os.WriteFile(d.Store("w").Path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("colour = 'red'\nprotected = true\n")
	cfg, err := d.Load("w")
	tint, _ := cfg.Tint()
	if err != nil || !cfg.Protected || tint != "#DC322F" {
		t.Errorf("%v %v %q", err, cfg.Protected, tint)
	}
	write("color = '#123456'\n")
	cfg, _ = d.Load("w")
	if tint, _ = cfg.Tint(); tint != "#123456" {
		t.Errorf("%q", tint)
	}
	for _, bad := range []string{"colour = 'reddish'", "[keys.table]\nretry = 'x'", "[format]\ncommand = ['x']", "protcted = true"} {
		write(bad)
		if _, err := d.Load("w"); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}
