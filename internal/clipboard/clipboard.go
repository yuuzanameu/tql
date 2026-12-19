// Package clipboard reads and writes the system clipboard: through the desktop's
// own tool, as Neovim's clipboard providers do, and on Windows by asking the system.
// (Writing also goes through the terminal, OSC 52, which works over ssh; reading that
// way is refused or prompted for by most terminals.)
package clipboard

import (
	"strings"
	"time"
)

// timeout bounds a read, so a stuck clipboard owner cannot freeze the editor.
const timeout = 500 * time.Millisecond

// commands are the tools that can read the clipboard here, best first.
func commands(goos string, env func(string) string) [][]string {
	switch goos {
	case "darwin":
		return [][]string{{"pbpaste"}}
	}
	var out [][]string
	if env("WAYLAND_DISPLAY") != "" {
		out = append(out, []string{"wl-paste", "--no-newline", "--type", "text"})
	}
	if env("DISPLAY") != "" {
		out = append(out, []string{"xclip", "-selection", "clipboard", "-o"}, []string{"xsel", "--clipboard", "--output"})
	}
	return out
}

// writers are the tools that can set the clipboard here, best first.
func writers(goos string, env func(string) string) [][]string {
	switch goos {
	case "darwin":
		return [][]string{{"pbcopy"}}
	}
	var out [][]string
	if env("WAYLAND_DISPLAY") != "" {
		out = append(out, []string{"wl-copy"})
	}
	if env("DISPLAY") != "" {
		out = append(out, []string{"xclip", "-selection", "clipboard", "-i"}, []string{"xsel", "--clipboard", "--input"})
	}
	return out
}

// Windows ends lines with two characters; inside tql a line ends with one.
func unixLines(s string) string    { return strings.ReplaceAll(s, "\r\n", "\n") }
func windowsLines(s string) string { return strings.ReplaceAll(unixLines(s), "\n", "\r\n") }
