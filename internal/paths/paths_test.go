package paths

import (
	"path/filepath"
	"testing"
)

func TestFoldersOnEachSystem(t *testing.T) {
	// Absolute on whichever system the test runs.
	root := t.TempDir()
	at := func(p ...string) func() (string, error) {
		return func() (string, error) { return filepath.Join(append([]string{root}, p...)...), nil }
	}
	env := map[string]string{}
	s := system{env: func(k string) string { return env[k] }, home: at("home"), config: at("roaming"), cache: at("local")}
	want := func(goos, config, state string) {
		t.Helper()
		s.goos = goos
		if got := s.configDir(); got != filepath.Join(root, config) {
			t.Errorf("%s settings: %s", goos, got)
		}
		if got := s.stateDir(); got != filepath.Join(root, state) {
			t.Errorf("%s state: %s", goos, got)
		}
	}
	for _, goos := range []string{"linux", "darwin"} {
		want(goos, "home/.config/tql", "home/.local/state/tql")
	}
	want("windows", "roaming/tql", "local/tql")
	env["XDG_CONFIG_HOME"], env["XDG_STATE_HOME"] = filepath.Join(root, "c"), "relative"
	want("linux", "c/tql", "home/.local/state/tql")
	want("windows", "c/tql", "local/tql")
}
