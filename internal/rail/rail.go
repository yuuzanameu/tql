// Package rail is the narrow navigation strip on the far left. It has two
// items, Connections and Tables; clicking one shows that view in the sidebar,
// and clicking the active one collapses the sidebar. A toggle at the very
// bottom collapses and reopens the sidebar too, for anyone who does not guess
// that the items do.
package rail

import (
	"strings"

	"charm.land/lipgloss/v2"

	"tql/internal/theme"
)

// Width is the rail's width in cells.
const Width = 3

// Item is one rail entry, in the order they appear from the top.
type Item int

const (
	Connections Item = iota
	Tables
	count
)

// Count is how many views the rail offers (the sidebar toggle is not one of them).
func Count() int { return int(count) }

// Each item, and the toggle, is a 3-row target: a blank row, the glyph, a blank
// row. The first item starts one row down from the top.
const (
	itemH    = 3
	firstRow = 1
)

// Glyph is a single-width symbol (not an emoji, which is two cells wide).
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

// ToggleGlyph points the way the sidebar will move: « collapses it, » brings it
// back.
func ToggleGlyph(sidebarOpen bool) string {
	if sidebarOpen {
		return "«"
	}
	return "»"
}

// ToggleLabel is the toggle's tooltip.
func ToggleLabel(sidebarOpen bool) string {
	if sidebarOpen {
		return "Collapse sidebar"
	}
	return "Expand sidebar"
}

// Styles for the rail. Every glyph is bold in every state: terminals pick the
// font for a symbol by its weight, so a glyph that is bold only when selected
// can look like a different glyph from the unselected one.
type Styles struct {
	Idle   lipgloss.Style
	Hover  lipgloss.Style
	Active lipgloss.Style
	Accent lipgloss.Style // the bar on the left edge of the active item
	Fill   lipgloss.Style // the empty parts of the strip
}

func DefaultStyles() Styles {
	bold := lipgloss.NewStyle().Inline(true).Bold(true)
	return Styles{
		Idle:   bold.Foreground(lipgloss.Color("#5F8791")).Background(theme.Background),
		Hover:  bold.Foreground(lipgloss.Color("#B7D2D6")).Background(theme.Chrome),
		Active: bold.Foreground(lipgloss.Color("#FFE08A")).Background(lipgloss.Color("#0F4A5A")),
		Accent: lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#FFB454")).Background(lipgloss.Color("#0F4A5A")),
		Fill:   lipgloss.NewStyle().Inline(true).Background(theme.Background),
	}
}

// Model is the rail's state.
type Model struct {
	// Current is the item whose view the sidebar shows.
	Current Item
	Styles  Styles

	hover       Item
	hot         bool // hover is valid
	hoverToggle bool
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

// HasToggle reports whether a rail of this height has room for the toggle
// without overlapping the items.
func HasToggle(height int) bool { return height >= firstRow+int(count)*itemH+itemH }

// ToggleAt reports whether a rail-local position is on the toggle.
func ToggleAt(x, y, height int) bool {
	return HasToggle(height) && x >= 0 && x < Width && y >= height-itemH && y < height
}

// ToggleGlyphY is the row of the toggle's glyph (the middle of its 3 rows).
func ToggleGlyphY(height int) int { return height - 2 }

// SetHover records which item the pointer is over (ok false: none).
func (m *Model) SetHover(i Item, ok bool) { m.hover, m.hot = i, ok }

// Hover returns the hovered item, if any.
func (m Model) Hover() (Item, bool) { return m.hover, m.hot }

// SetHoverToggle records whether the pointer is over the toggle.
func (m *Model) SetHoverToggle(on bool) { m.hoverToggle = on }

// HoverToggle reports whether the toggle is hovered.
func (m Model) HoverToggle() bool { return m.hoverToggle }

// View renders the rail, height rows tall and Width cells wide. sidebarOpen
// says whether the current item should look active (when the sidebar is
// collapsed no item does) and which way the toggle points.
func (m Model) View(height int, sidebarOpen bool) string {
	lines := make([]string, height)
	blank := m.Styles.Fill.Render(strings.Repeat(" ", Width))
	for y := range lines {
		lines[y] = blank
	}
	// row draws one row of a 3-row target.
	row := func(y int, bar, glyph string, body, accent lipgloss.Style) {
		if y >= 0 && y < height {
			// [accent bar][glyph][pad]: the glyph sits in the middle cell
			lines[y] = accent.Render(bar) + body.Render(glyph) + body.Render(" ")
		}
	}
	for i := Item(0); i < count; i++ {
		active := sidebarOpen && i == m.Current
		body, accent := m.Styles.Idle, m.Styles.Idle
		switch {
		case active:
			body, accent = m.Styles.Active, m.Styles.Accent
		case m.hot && i == m.hover:
			body, accent = m.Styles.Hover, m.Styles.Hover
		}
		for r := 0; r < itemH; r++ {
			bar, glyph := " ", " "
			if active {
				bar = "▎"
			}
			if r == 1 {
				glyph = i.Glyph()
			}
			row(firstRow+int(i)*itemH+r, bar, glyph, body, accent)
		}
	}
	if HasToggle(height) {
		body := m.Styles.Idle
		if m.hoverToggle {
			body = m.Styles.Hover
		}
		for r := 0; r < itemH; r++ {
			glyph := " "
			if r == 1 {
				glyph = ToggleGlyph(sidebarOpen)
			}
			row(height-itemH+r, " ", glyph, body, body)
		}
	}
	return strings.Join(lines, "\n")
}
