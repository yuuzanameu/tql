// Package rail is the narrow navigation strip on the far left. It has two
// items, Tables and Connections; clicking one shows that view in the sidebar,
// and clicking the active one collapses the sidebar.
package rail

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Width is the rail's width in cells.
const Width = 3

// Item is one rail entry.
type Item int

const (
	Tables Item = iota
	Connections
	count
)

// Each item is a 3-row target: a blank row, the glyph, a blank row. The first
// item starts one row down from the top.
const (
	itemH    = 3
	firstRow = 1
)

// Glyphs are single-width symbols (not emoji, which are two cells wide).
func (i Item) Glyph() string {
	if i == Connections {
		return "⇄"
	}
	return "⛁"
}

// Label is shown in the hover tooltip.
func (i Item) Label() string {
	if i == Connections {
		return "Connections"
	}
	return "Tables"
}

// Styles for the rail.
type Styles struct {
	Idle   lipgloss.Style
	Hover  lipgloss.Style
	Active lipgloss.Style
	Accent lipgloss.Style // the bar on the left edge of the active item
	Fill   lipgloss.Style // the empty parts of the strip
}

func DefaultStyles() Styles {
	bg := lipgloss.Color("#00212A")
	return Styles{
		Idle:   lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#5F8791")).Background(bg),
		Hover:  lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#9CC3CD")).Background(lipgloss.Color("#06303B")),
		Active: lipgloss.NewStyle().Inline(true).Bold(true).Foreground(lipgloss.Color("#FFE08A")).Background(lipgloss.Color("#0F4A5A")),
		Accent: lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#FFB454")).Background(lipgloss.Color("#0F4A5A")),
		Fill:   lipgloss.NewStyle().Inline(true).Background(bg),
	}
}

// Model is the rail's state.
type Model struct {
	// Current is the item whose view the sidebar shows.
	Current Item
	Styles  Styles

	hover Item
	hot   bool // hover is valid
}

// New returns a rail with Tables selected.
func New() Model { return Model{Current: Tables, Styles: DefaultStyles()} }

// ItemAt returns the item under a position in rail-local coordinates.
func ItemAt(x, y int) (Item, bool) {
	if x < 0 || x >= Width || y < firstRow {
		return 0, false
	}
	i := Item((y - firstRow) / itemH)
	if i >= count {
		return 0, false
	}
	return i, true
}

// GlyphY is the row of an item's glyph, for placing the tooltip beside it.
func GlyphY(i Item) int { return firstRow + int(i)*itemH + 1 }

// SetHover records which item the pointer is over (ok false: none).
func (m *Model) SetHover(i Item, ok bool) { m.hover, m.hot = i, ok }

// Hover returns the hovered item, if any.
func (m Model) Hover() (Item, bool) { return m.hover, m.hot }

// View renders the rail, height rows tall and Width cells wide. sidebarOpen
// says whether the current item should look active (when the sidebar is
// collapsed no item does).
func (m Model) View(height int, sidebarOpen bool) string {
	lines := make([]string, height)
	blank := m.Styles.Fill.Render(strings.Repeat(" ", Width))
	for y := range lines {
		lines[y] = blank
	}
	for i := Item(0); i < count; i++ {
		active := sidebarOpen && i == m.Current
		hovered := m.hot && i == m.hover
		body, accent := m.Styles.Idle, m.Styles.Idle
		switch {
		case active:
			body, accent = m.Styles.Active, m.Styles.Accent
		case hovered:
			body, accent = m.Styles.Hover, m.Styles.Hover
		}
		for r := 0; r < itemH; r++ {
			y := firstRow + int(i)*itemH + r
			if y >= height {
				break
			}
			bar, glyph := " ", " "
			if active {
				bar = "▎"
			}
			if r == 1 {
				glyph = i.Glyph()
			}
			// [accent bar][glyph][pad]: the glyph sits in the middle cell
			lines[y] = accent.Render(bar) + body.Render(glyph) + body.Render(" ")
		}
	}
	return strings.Join(lines, "\n")
}
