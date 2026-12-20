package bench

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The help box's two colours, the other way round: what can be done reads first,
// and the keys sit back.
var (
	shortcutLabel = lipgloss.NewStyle().Foreground(lipgloss.Color("#5C8D99"))
	shortcutKey   = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
)

// Shortcut is a row of a key list: what can be done and the keys that do it.
type Shortcut struct {
	Label string
	Keys  []string
}

// shortcutList is h lines of width w with the rows in the middle, one to a line:
// the labels right-aligned against their keys. Rows that do not fit are left out
// from the end.
func shortcutList(rows []Shortcut, w, h int) []string {
	lines := make([]string, max(h, 0))
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	rows = rows[:min(len(rows), len(lines))]
	chips := make([]string, len(rows))
	labelW, keysW := 0, 0
	for i, r := range rows {
		chips[i] = shortcutKey.Render(strings.Join(r.Keys, "  "))
		labelW, keysW = max(labelW, ansi.StringWidth(r.Label)), max(keysW, ansi.StringWidth(chips[i]))
	}
	top := (h - len(rows)) / 2
	left := strings.Repeat(" ", max((w-labelW-2-keysW)/2, 0))
	for i, r := range rows {
		label := strings.Repeat(" ", labelW-ansi.StringWidth(r.Label)) + shortcutLabel.Render(r.Label)
		lines[top+i] = padTo(ansi.Truncate(left+label+"  "+chips[i], w, "…"), w)
	}
	return lines
}
