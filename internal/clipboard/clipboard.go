// Package clipboard reads the system clipboard through the desktop's own tool, as
// Neovim's clipboard providers do. (Writing goes through the terminal, OSC 52, which
// also works over ssh; reading that way is refused or prompted for by most terminals.)
package clipboard

import (
	"context"
	"os"
	"os/exec"
	"runtime"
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
	case "windows":
		return [][]string{{"powershell.exe", "-NoProfile", "-Command", "Get-Clipboard -Raw"}}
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

// Read returns the clipboard's text. ok is false when there is no way to read it (no
// tool, no display, such as over ssh) or it holds no text.
func Read() (text string, ok bool) {
	for _, c := range commands(runtime.GOOS, os.Getenv) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		out, err := exec.CommandContext(ctx, c[0], c[1:]...).Output()
		cancel()
		if err == nil && len(out) > 0 {
			return string(out), true
		}
	}
	return "", false
}

// writers are the tools that can set the clipboard here, best first.
func writers(goos string, env func(string) string) [][]string {
	switch goos {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "windows":
		return [][]string{{"clip.exe"}}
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

// Write sets the clipboard with the desktop's tool, so that a following Read gives it
// back even where the terminal does not pass a program's copy on (tmux by default).
// It does nothing when there is no tool.
func Write(text string) {
	for _, c := range writers(runtime.GOOS, os.Getenv) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		cmd := exec.CommandContext(ctx, c[0], c[1:]...) // no output pipes: these fork and stay
		cmd.Stdin = strings.NewReader(text)
		err := cmd.Run()
		cancel()
		if err == nil {
			return
		}
	}
}
