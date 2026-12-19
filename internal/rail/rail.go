// Package rail is the narrow strip on the far left. At the top is home (the
// saved connections), under it one entry per open workbench, and at the very
// bottom a toggle that collapses and reopens the sidebar. Clicking the entry
// that is already current collapses the sidebar too.
package rail

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/theme"
)

// Width is the rail's width in cells.
const Width = 3

// Home is the index of the home item; workbenches are 0, 1, 2 ...
const Home = -1

// HomeGlyph is a single-width symbol (not an emoji, which is two cells wide).
const HomeGlyph = "⌂"

// Entry is one open workbench.
type Entry struct {
	Short string // at most two cells: its initials
	Label string // shown in the tooltip
}

// Every item, and the toggle, is a 3-row target. Home starts one row down, the
// workbenches follow it: a blank row, the initials, the number.
const (
	itemH    = 3
	firstRow = 1
	listRow  = firstRow + itemH // where the first workbench starts
)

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
	Number lipgloss.Style // the workbench's number, under its initials
	Fill   lipgloss.Style // the empty parts of the strip
}

func DefaultStyles() Styles {
	bold := lipgloss.NewStyle().Inline(true).Bold(true)
	return Styles{
		Idle:   bold.Foreground(lipgloss.Color("#5F8791")).Background(theme.Background),
		Hover:  bold.Foreground(lipgloss.Color("#B7D2D6")).Background(theme.Chrome),
		Active: bold.Foreground(lipgloss.Color("#FFE08A")).Background(lipgloss.Color("#0F4A5A")),
		Accent: lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#FFB454")).Background(lipgloss.Color("#0F4A5A")),
		Number: lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#3F6671")),
		Fill:   lipgloss.NewStyle().Inline(true).Background(theme.Background),
	}
}

// Model is the rail's state.
type Model struct {
	Entries []Entry
	// Current is the workbench shown, or Home.
	Current int
	Styles  Styles
	Colour  string // the workspace's colour, "#rrggbb" or ""

	height      int
	offset      int // the first workbench drawn, when they do not all fit
	hover       int
	hot         bool // hover is valid
	hoverToggle bool
}

// New returns a rail on home with no workbenches.
func New() Model { return Model{Current: Home, Styles: DefaultStyles()} }

// Set gives the rail its height, workbenches, current one and the workspace's
// colour ("" for none), and scrolls so that the current one is in view.
func (m *Model) Set(height int, entries []Entry, current int, colour string) {
	moved := current != m.Current
	m.height, m.Entries, m.Current = height, entries, current
	m.Colour = colour
	if v := m.fits(); moved && current >= 0 && v > 0 {
		m.offset = min(max(m.offset, current-v+1), current)
	}
	m.clamp()
}

// fits is how many workbenches there is room for.
func (m Model) fits() int {
	room := m.listBottom(m.height) - listRow
	return max(room/itemH, 0)
}

// listBottom is the row the workbenches stop above.
func (m Model) listBottom(height int) int {
	if HasToggle(height) {
		return height - itemH
	}
	return height
}

func (m *Model) clamp() { m.offset = min(max(m.offset, 0), max(len(m.Entries)-m.fits(), 0)) }

// Scroll moves the stack of workbenches when it is longer than the rail.
func (m *Model) Scroll(d int) {
	m.offset += d
	m.clamp()
}

// ItemAt returns the item under a position in rail-local coordinates: Home or a
// workbench's index.
func (m Model) ItemAt(x, y int) (int, bool) {
	if x < 0 || x >= Width || y < firstRow {
		return 0, false
	}
	if y < listRow {
		return Home, true
	}
	n := (y - listRow) / itemH
	i := m.offset + n
	if n >= m.fits() || i >= len(m.Entries) {
		return 0, false
	}
	return i, true
}

// GlyphY is the row of an item's glyph, or -1 when it is scrolled out of view.
func (m Model) GlyphY(i int) int {
	if i == Home {
		return firstRow + 1
	}
	n := i - m.offset
	if i >= len(m.Entries) || n < 0 || n >= m.fits() {
		return -1
	}
	return listRow + n*itemH + 1
}

// Label is an item's tooltip.
func (m Model) Label(i int) string {
	if i == Home {
		return "Connections"
	}
	if i >= 0 && i < len(m.Entries) {
		return m.Entries[i].Label
	}
	return ""
}

// HasToggle reports whether a rail of this height has room for the toggle
// without overlapping home.
func HasToggle(height int) bool { return height >= listRow+itemH }

// ToggleAt reports whether a rail-local position is on the toggle.
func ToggleAt(x, y, height int) bool {
	return HasToggle(height) && x >= 0 && x < Width && y >= height-itemH && y < height
}

// ToggleGlyphY is the row of the toggle's glyph (the middle of its 3 rows).
func ToggleGlyphY(height int) int { return height - 2 }

// SetHover records which item the pointer is over (ok false: none).
func (m *Model) SetHover(i int, ok bool) { m.hover, m.hot = i, ok }

// Hover returns the hovered item, if any.
func (m Model) Hover() (int, bool) { return m.hover, m.hot }

// SetHoverToggle records whether the pointer is over the toggle.
func (m *Model) SetHoverToggle(on bool) { m.hoverToggle = on }

// HoverToggle reports whether the toggle is hovered.
func (m Model) HoverToggle() bool { return m.hoverToggle }

// View renders the rail, height rows tall and Width cells wide. sidebarOpen
// says whether the current item should look active (when the sidebar is
// collapsed only the current workbench does) and which way the toggle points.
func (m Model) View(height int, sidebarOpen bool) string {
	lines := make([]string, height)
	blank := m.Styles.Fill.Render(strings.Repeat(" ", Width))
	for y := range lines {
		lines[y] = blank
	}
	bottom := m.listBottom(height)
	if m.Colour != "" {
		m.Styles.Accent = m.Styles.Accent.Foreground(lipgloss.Color(m.Colour))
	}
	// item draws a 3-row target: [accent bar][two cells] on every row.
	item := func(top, i int, glyph, under string) {
		// The current workbench stays marked with the sidebar collapsed: it is what
		// says which connection the bench belongs to.
		active := i == m.Current && (sidebarOpen || i != Home)
		body, accent := m.Styles.Idle, m.Styles.Idle
		switch {
		case active:
			body, accent = m.Styles.Active, m.Styles.Accent
		case m.hot && i == m.hover:
			body, accent = m.Styles.Hover, m.Styles.Hover
		}
		for r := 0; r < itemH && top+r < bottom; r++ {
			bar, text, style := " ", "", body
			if active {
				bar = "▎"
			}
			switch r {
			case 1:
				text = glyph
			case 2:
				text, style = under, m.Styles.Number.Background(body.GetBackground())
			}
			text = ansi.Truncate(text, Width-1, "")
			pad := strings.Repeat(" ", Width-1-ansi.StringWidth(text))
			lines[top+r] = accent.Render(bar) + style.Render(text+pad)
		}
	}
	if height >= listRow {
		idle := m.Styles.Idle
		if m.Colour != "" {
			m.Styles.Idle = idle.Foreground(lipgloss.Color(m.Colour))
		}
		item(firstRow, Home, HomeGlyph, "")
		m.Styles.Idle = idle
	}
	for n := 0; n < m.fits(); n++ {
		i := m.offset + n
		if i >= len(m.Entries) {
			break
		}
		number := ""
		if i < 9 {
			number = strconv.Itoa(i + 1)
		}
		item(listRow+n*itemH, i, m.Entries[i].Short, number)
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
			lines[height-itemH+r] = body.Render(" " + glyph + " ")
		}
	}
	return strings.Join(lines, "\n")
}
