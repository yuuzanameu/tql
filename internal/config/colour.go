package config

import (
	"fmt"
	"regexp"
	"strings"
)

// colours are the names a workspace's colour can be given by (Solarized's accents).
var colours = map[string]string{
	"red": "#DC322F", "orange": "#CB4B16", "yellow": "#B58900", "green": "#859900",
	"cyan": "#2AA198", "blue": "#268BD2", "violet": "#6C71C4", "magenta": "#D33682",
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Tint is the workspace's colour as #rrggbb, or "" for none. Either spelling of
// the setting is read.
func (c Config) Tint() (string, error) {
	v := strings.TrimSpace(c.Colour)
	if v == "" {
		v = strings.TrimSpace(c.Color)
	}
	if v == "" || hexColour.MatchString(v) {
		return v, nil
	}
	if hex, ok := colours[strings.ToLower(v)]; ok {
		return hex, nil
	}
	return "", fmt.Errorf("colour must be red, orange, yellow, green, cyan, blue, violet, magenta or \"#rrggbb\", not %q", v)
}
