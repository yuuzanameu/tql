package queries

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestQueriesAreFiles(t *testing.T) {
	d := Dir{Path: filepath.Join(t.TempDir(), "queries")}
	if names, err := d.List("p"); err != nil || names != nil {
		t.Fatal(names, err)
	}
	for _, want := range []string{"temp", "temp 2", "temp 3"} {
		if got, err := d.Create("p", "temp", "select 1\n"); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	if err := d.Write("p", "temp 2", "select 2\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Read("p", "temp 2"); err != nil || got != "select 2\n" {
		t.Fatal(got, err)
	}
	info, _ := os.Stat(filepath.Join(d.Path, "p", "temp.sql"))
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Error("readable by its owner only", info.Mode())
	}
	_ = os.WriteFile(filepath.Join(d.Path, "p", "By hand.sql"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(d.Path, "p", "notes.txt"), []byte("x"), 0o644)
	_ = d.Delete("p", "temp 3")
	names, _ := d.List("p")
	if got := strings.Join(names, ","); got != "By hand,temp,temp 2" {
		t.Error(got)
	}
	if pools, _ := d.Pools(); strings.Join(pools, ",") != "p" {
		t.Error(pools)
	}
}

func TestNamesStayInTheirFolder(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	for _, bad := range []string{"", "..", ".x", "a/b", `a\b`, " a", "a\nb", strings.Repeat("a", 101)} {
		if _, err := d.Create("p", bad, "x"); err == nil {
			t.Errorf("query %q", bad)
		}
		if _, err := d.List(bad); err == nil {
			t.Errorf("pool %q", bad)
		}
	}
}
