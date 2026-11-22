// Package sidebar is the panel beside the bench. In this phase it is a
// placeholder: a title and a hint. The connection tree arrives with Phase 5.
package sidebar

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Props describes what to draw.
type Props struct {
	Title   string // "Tables" or "Connections"
	Hint    string
	Focused bool
}

var (
	fill    = lipgloss.NewStyle().Background(lipgloss.Color("#001A21"))
	title   = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("#001A21"))
	hintSty = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671")).Background(lipgloss.Color("#001A21"))
)

// View renders the sidebar exactly width cells wide and height lines tall.
func View(p Props, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	titleColor := lipgloss.Color("#5F8791")
	if p.Focused {
		titleColor = lipgloss.Color("#FFD479")
	}
	pad := func(s string, styled string) string {
		w := ansi.StringWidth(s)
		return styled + fill.Render(strings.Repeat(" ", max(width-w, 0)))
	}
	lines := make([]string, height)
	for y := range lines {
		lines[y] = fill.Render(strings.Repeat(" ", width))
	}
	if height > 0 {
		t := ansi.Truncate(" "+p.Title, width, "…")
		lines[0] = pad(t, title.Foreground(titleColor).Render(t))
	}
	if height > 2 {
		h := ansi.Truncate(" "+p.Hint, width, "…")
		lines[2] = pad(h, hintSty.Render(h))
	}
	return strings.Join(lines, "\n")
}
