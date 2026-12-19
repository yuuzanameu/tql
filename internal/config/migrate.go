package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Connections, colour and protected once lived in config.toml, which now holds
// only what applies to every workspace. MoveToWorkspace takes them, comments and
// all, to the default workspace's file (to), and leaves the rest of config.toml
// (from) as it was. The file as it was is kept beside it, under the name returned;
// "" means there was nothing to move. It refuses rather than guess: if the default
// workspace already has a file, or the text cannot be taken apart safely.
func MoveToWorkspace(from, to string) (backup string, err error) {
	path, err := filepath.EvalSymlinks(from)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", from, unwrapPath(err))
	}
	original, mode, _, err := readFile(path)
	if err != nil {
		return "", err
	}
	before, err := Parse(original, anyEnv)
	if err != nil {
		return "", nil // loading it says what is wrong, better than this would
	}
	if len(before.Entries) == 0 && !before.hasWorkspaceSettings() {
		return "", nil
	}
	if _, err := os.Stat(to); !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: connections, colour and protected belong in %s now: move them there", from, to)
	}
	byHand := fmt.Errorf("%s: its connections belong in %s now, but it is written in a way tql cannot take apart safely: move them by hand", from, to)

	t := parseText(original)
	if len(t.spans) != len(before.Entries) {
		return "", byHand
	}
	taken := make([]bool, len(t.lines))
	var settings, tables []string
	for i := 0; i < len(t.lines) && !tableHeader.MatchString(t.lines[i]); i++ {
		if workspaceSetting.MatchString(t.lines[i]) {
			settings, taken[i] = append(settings, t.lines[i]), true
		}
	}
	for _, sp := range t.spans {
		tables = append(tables, "")
		for i := sp.start; i < sp.end; i++ {
			tables, taken[i] = append(tables, t.lines[i]), true
		}
	}
	var kept []string
	for i, l := range t.lines {
		blank := strings.TrimSpace(l) == ""
		// No doubled or leading blank lines where something was taken out.
		if taken[i] || blank && i < len(t.lines)-1 && (len(kept) == 0 || strings.TrimSpace(kept[len(kept)-1]) == "") {
			continue
		}
		kept = append(kept, l)
	}
	moved := "# The default workspace, moved here from config.toml.\n"
	if len(settings) > 0 {
		moved += "\n" + strings.Join(settings, "\n") + "\n"
	}
	moved += strings.Join(tables, "\n") + "\n"
	rest := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if rest != "" {
		rest += "\n"
	}

	// Both halves must read back as exactly what was there.
	there, err1 := Parse(moved, anyEnv)
	here, err2 := Parse(rest, anyEnv)
	if err1 != nil || err2 != nil ||
		!reflect.DeepEqual(there.Entries, before.Entries) || there.Colour != before.Colour || there.Color != before.Color || there.Protected != before.Protected ||
		len(here.Entries) != 0 || here.hasWorkspaceSettings() ||
		!reflect.DeepEqual(here.Keys, before.Keys) || !reflect.DeepEqual(here.Format, before.Format) {
		return "", byHand
	}

	backup = path + ".before-workspaces"
	for n := 2; ; n++ { // never over an earlier one
		if _, err := os.Lstat(backup); errors.Is(err, fs.ErrNotExist) {
			break
		}
		backup = path + ".before-workspaces." + strconv.Itoa(n)
	}
	// It holds whatever keys and passwords the file did.
	if err := os.WriteFile(backup, []byte(original), 0o600); err != nil {
		return "", fmt.Errorf("%s: could not keep a backup: %w", path, unwrapPath(err))
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", fmt.Errorf("%s: %w", to, unwrapPath(err))
	}
	if err := writeAtomically(to, []byte(moved), 0o600); err != nil {
		return "", err
	}
	if err := writeAtomically(path, []byte(rest), mode); err != nil {
		_ = os.Remove(to) // as before, rather than the connections in two places
		return "", err
	}
	return backup, nil
}

var workspaceSetting = regexp.MustCompile(`^\s*(colour|color|protected)\s*=`)

func (c Config) hasWorkspaceSettings() bool {
	return c.Colour != "" || c.Color != "" || c.Protected
}
