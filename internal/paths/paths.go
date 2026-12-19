// Package paths says where tql's folders are on each system.
//
//	           settings                 state
//	Linux      ~/.config/tql            ~/.local/state/tql
//	macOS      ~/.config/tql            ~/.local/state/tql
//	Windows    %AppData%\tql            %LocalAppData%\tql
//
// XDG_CONFIG_HOME and XDG_STATE_HOME win everywhere. macOS keeps the Linux places,
// as terminal programs usually do there.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// system is what the answers depend on, so that each platform can be tested on any.
type system struct {
	goos          string
	env           func(string) string
	home          func() (string, error)
	config, cache func() (string, error) // %AppData% and %LocalAppData% on Windows
}

func here() system {
	return system{runtime.GOOS, os.Getenv, os.UserHomeDir, os.UserConfigDir, os.UserCacheDir}
}

// Config is the folder of the settings, "" if there is nowhere for it.
func Config() string { return here().configDir() }

// State is the folder for what the program remembers, "" if there is nowhere.
func State() string { return here().stateDir() }

func (s system) configDir() string {
	return s.dir("XDG_CONFIG_HOME", s.config, ".config")
}

func (s system) stateDir() string {
	return s.dir("XDG_STATE_HOME", s.cache, ".local", "state")
}

func (s system) dir(xdg string, windows func() (string, error), under ...string) string {
	// A relative value is ignored, as the XDG rules say.
	if d := s.env(xdg); filepath.IsAbs(d) {
		return filepath.Join(d, "tql")
	}
	if s.goos == "windows" {
		d, err := windows()
		if err != nil || d == "" {
			return ""
		}
		return filepath.Join(d, "tql")
	}
	home, err := s.home()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(append(append([]string{home}, under...), "tql")...)
}
