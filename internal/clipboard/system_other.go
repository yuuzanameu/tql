//go:build !windows

package clipboard

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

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
