package main

import (
	"runtime"
	"strings"
	"testing"
)

func TestVersionNamesTheProgramAndSystem(t *testing.T) {
	got := versionLine()
	if !strings.HasPrefix(got, "tql ") || !strings.HasSuffix(got, " "+runtime.GOOS+"/"+runtime.GOARCH) || len(strings.Fields(got)) != 3 {
		t.Errorf("%q", got)
	}
}
