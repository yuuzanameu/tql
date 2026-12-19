package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tql", "state.toml")
	if Load(path) != (State{}) {
		t.Error("a missing file is empty")
	}
	want := State{Workspace: `Horizon "Staging" é`}
	for range 2 { // and over itself
		if err := Save(path, want); err != nil {
			t.Fatal(err)
		}
	}
	if got := Load(path); got != want {
		t.Errorf("%+v", got)
	}
	_ = os.WriteFile(path, []byte("not toml ="), 0o600)
	if Load(path) != (State{}) {
		t.Error("a damaged file is empty")
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("HOME", "/h")
	for env, want := range map[string]string{"": "/h/.local/state/tql/state.toml", "rel": "/h/.local/state/tql/state.toml", "/s": "/s/tql/state.toml"} {
		t.Setenv("XDG_STATE_HOME", env)
		if got := DefaultPath(); got != want {
			t.Errorf("%q: %s", env, got)
		}
	}
}
