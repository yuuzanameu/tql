// Package state keeps what tql remembers from one run to the next. It is written
// by the program and not meant to be edited, so it lives apart from the settings
// (see package paths). Losing it loses nothing but convenience.
package state

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/yuuzanameu/tql/internal/paths"
)

// State is what is remembered.
type State struct {
	Workspace string `toml:"workspace"` // the one last on screen
}

// DefaultPath is where the state file goes, "" if there is nowhere for it.
func DefaultPath() string {
	dir := paths.State()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "state.toml")
}

// Load reads the state. A file that is missing or damaged is an empty state.
func Load(path string) State {
	var s State
	if _, err := toml.DecodeFile(path, &s); err != nil {
		return State{}
	}
	return s
}

// Save replaces the state file, whole or not at all.
func Save(path string, s State) error {
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(s); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-*") // readable by its owner only
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing left behind if it does not get there
	_, err = f.Write(b.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
