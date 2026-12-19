package main

import (
	"runtime"
	"runtime/debug"
)

// versionLine says which build this is. Go records it in the program itself: the
// tag for a tagged commit or `go install`, otherwise one made from the commit,
// with +dirty for uncommitted changes.
func versionLine() string {
	v := "(devel)" // built without git, or a test
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		v = info.Main.Version
	}
	return "tql " + v + " " + runtime.GOOS + "/" + runtime.GOARCH
}
