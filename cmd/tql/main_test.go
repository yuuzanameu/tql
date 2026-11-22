package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tql/internal/connection"
)

func TestThereIsNoDefaultFile(t *testing.T) {
	if err := needFile(nil, 0); err == nil || !strings.Contains(err.Error(), "no file given") {
		t.Errorf("no file and no -fake must be an error, got %v", err)
	}
	if err := needFile([]string{"data.json"}, 0); err != nil {
		t.Errorf("a file is fine: %v", err)
	}
	if err := needFile([]string{"a.csv", "b.json"}, 0); err != nil {
		t.Errorf("several files are fine: %v", err)
	}
	if err := needFile(nil, 1000); err != nil {
		t.Errorf("generated rows need no file: %v", err)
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
		{[]string{filepath.Join(dir, "missing.csv")}, "", "no such file"},
		{[]string{good, filepath.Join(dir, "missing.csv")}, "", "no such file"}, // one bad file spoils the lot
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
