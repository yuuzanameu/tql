package app

import (
	"image"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/connection"
	"tql/internal/keymap"
	"tql/internal/theme"
)

// The sidebar is a column of up to three parts: at the top the database in use
// (for a server that has several), at the bottom the workspace, and between them
// the tree, or at home the list of connections.

// sideRows is how many lines each of the two takes, the line that sets it apart included.
const sideRows = 2

// What the pointer is over in those lines.
const (
	sideNone = iota
	sideDatabase
	sideWorkspace
)

func (m Model) hasDatabaseRow(r image.Rectangle) bool { return m.hasDatabases() && r.Dy() > 4*sideRows }

func (m Model) hasWorkspaceRow(r image.Rectangle) bool {
	return m.workspaces != nil && r.Dy() > 4*sideRows
}

// innerSidebar is what is left of the sidebar for the tree or the list.
func (m Model) innerSidebar(r image.Rectangle) image.Rectangle {
	if m.hasDatabaseRow(r) {
		r.Min.Y += sideRows
	}
	if m.hasWorkspaceRow(m.shell.Rects().Sidebar) {
		r.Max.Y -= sideRows
	}
	return r
}

// sideAt says which of the two fixed lines is at a screen position.
func (m Model) sideAt(x, y int) int {
	r := m.shell.Rects()
	if !r.SidebarVisible || !image.Pt(x, y).In(r.Sidebar) {
		return sideNone
	}
	switch {
	case m.hasDatabaseRow(r.Sidebar) && y == r.Sidebar.Min.Y:
		return sideDatabase
	case m.hasWorkspaceRow(r.Sidebar) && y == r.Sidebar.Max.Y-1:
		return sideWorkspace
	}
	return sideNone
}

// sideLine draws a fixed line: a mark, a name, and a hint at the right if it fits.
func (m Model) sideLine(w int, mark lipgloss.Style, glyph, name, hint string, hot bool) string {
	bg := lipgloss.NewStyle().Background(theme.Chrome)
	if hot {
		bg = bg.Background(lipgloss.Color(theme.HexHighlight))
	}
	name = ansi.Truncate(name, max(w-5, 0), "…")
	used := 3 + ansi.StringWidth(name)
	if used+ansi.StringWidth(hint)+2 > w {
		hint = ""
	}
	gap := max(w-used-ansi.StringWidth(hint)-1, 0)
	line := bg.Render(" ") + mark.Inherit(bg).Render(glyph+" ") +
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#B5C0C0")).Inherit(bg).Render(name) +
		bg.Render(strings.Repeat(" ", gap)) + dim.Inherit(bg).Render(hint) + bg.Render(" ")
	return ansi.Truncate(line, w, "")
}

func ruleLine(w int) string {
	return lipgloss.NewStyle().Foreground(theme.Raised).Background(theme.Chrome).Render(strings.Repeat("─", w))
}

// sidebarLines puts the fixed lines around the tree or list.
func (m Model) sidebarLines(r image.Rectangle, middle []string) []string {
	var out []string
	w := r.Dx()
	if m.hasDatabaseRow(r) {
		from := m.conn.(connection.Databases)
		accent := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454"))
		out = append(out, m.sideLine(w, accent, "▾", from.Database(), m.keys.Short(keymap.Databases), m.sideHover == sideDatabase), ruleLine(w))
	}
	out = append(out, middle...)
	if m.hasWorkspaceRow(r) {
		mark := lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1"))
		if m.colour != "" {
			mark = mark.Foreground(lipgloss.Color(m.colour))
		}
		out = append(out, ruleLine(w), m.sideLine(w, mark, "●", m.name, m.keys.Short(keymap.Workspaces), m.sideHover == sideWorkspace))
	}
	return out
}
