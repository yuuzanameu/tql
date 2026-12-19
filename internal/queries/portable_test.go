package queries

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewNamesWorkOnEverySystem(t *testing.T) {
	for _, bad := range []string{"a:b", "why?", `say "x"`, "a|b", "x.", "con", "NUL.old", "Com1", "lpt9"} {
		if CheckNew(bad) == nil {
			t.Errorf("%q", bad)
		}
	}
	for _, good := range []string{"console", "com", "com10", "a.b", "daily signups (v2)", "नमस्ते"} {
		if err := CheckNew(good); err != nil {
			t.Error(good, err)
		}
	}
	d := Dir{Path: t.TempDir()}
	if _, err := d.Create("p", "a:b", "x"); err == nil {
		t.Error("not created")
	}
}

// A file made by hand where such a name is allowed is still listed and read.
func TestExistingNamesAreStillRead(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	_ = os.MkdirAll(filepath.Join(d.Path, "p"), 0o700)
	if err := os.WriteFile(filepath.Join(d.Path, "p", "why?.sql"), []byte("x"), 0o600); err != nil {
		t.Skip("this system cannot have the file")
	}
	if names, _ := d.List("p"); len(names) != 1 {
		t.Error(names)
	}
}

func TestRenamingOnlyTheCase(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	_, _ = d.Create("p", "temp", "x")
	got, err := d.Rename("p", "temp", "Temp")
	if names, _ := d.List("p"); err != nil || got != "Temp" || len(names) != 1 || names[0] != "Temp" {
		t.Error(got, err, names)
	}
}
