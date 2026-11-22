package main

import (
	"strings"
	"testing"
)

func TestThereIsNoDefaultFile(t *testing.T) {
	if err := needFile("", 0); err == nil || !strings.Contains(err.Error(), "no file given") {
		t.Errorf("no file and no -fake must be an error, got %v", err)
	}
	if err := needFile("data.json", 0); err != nil {
		t.Errorf("a file is fine: %v", err)
	}
	if err := needFile("", 1000); err != nil {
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
		if got != "usage: tql [flags] [file.json | file.csv]" {
			t.Errorf("%q gave %q", arg0, got)
		}
	}
}
