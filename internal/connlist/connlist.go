// Package connlist is the Connections view of the sidebar: the list of
// connections, each a single row, and a + button to add one. Clicking a row asks
// the shell to open that connection's settings; the list itself changes nothing.
package connlist

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/theme"
)

// Item is one connection as the list shows it.
type Item struct {
	Index int // the connection's position in the shell's list, which EditMsg reports
	Name  string
	Kind  string // shown dim at the right: "postgres", "typesense"
	Open  bool   // it has a workbench already: marked with a dot
}

// AddMsg is sent when the + button is clicked.
type AddMsg struct{}

// OpenMsg asks for a connection's workbench; Index is the Item's Index.
type OpenMsg struct{ Index int }

// EditMsg asks to edit a connection: the ✎ on its row, a right-click or the key.
type EditMsg struct{ Index int }

const (
	rowsTop   = 2 // title, spacer, then the rows
	wheelRows = 3
	addWidth  = 3 // the + and the cell either side
)

var (
	fill     = lipgloss.NewStyle().Background(theme.Chrome)
	titleSty = lipgloss.NewStyle().Bold(true).Background(theme.Chrome)
	text     = lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0"))
	dimSty   = lipgloss.NewStyle().Foreground(lipgloss.Color("#657B83"))
	plusIdle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#93A1A1")).Background(theme.Chrome)
	plusHot  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFB454")).Background(theme.Chrome)
)

// Model is the list.
type Model struct {
	items    []Item
	rect     image.Rectangle
	focused  bool
	offset   int // the first visible row
	cursor   int // the keyboard's row
	hover    int // the row under the pointer, or -1
	hoverAdd bool

	keys keymap.Map // what each key does
}

// New returns an empty list.
func New() Model { return Model{hover: -1, keys: keymap.Default()} }

// SetKeymap changes what the list's keys do.
func (m *Model) SetKeymap(km keymap.Map) { m.keys = km }

// SetItems replaces the list.
func (m *Model) SetItems(items []Item) {
	m.items = items
	m.hover = -1
	m.cursor = min(m.cursor, max(len(items)-1, 0))
	m.clamp()
}

// CursorConn is the connection under the cursor (its index in the shell's list).
func (m Model) CursorConn() (int, bool) {
	if m.cursor < 0 || m.cursor >= len(m.items) {
		return 0, false
	}
	return m.items[m.cursor].Index, true
}

// Len is the number of connections listed.
func (m Model) Len() int { return len(m.items) }

// SetRect places the list on screen.
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.clamp()
}

// SetFocused marks whether the list is the pane with the keyboard.
func (m *Model) SetFocused(f bool) { m.focused = f }

// AddButton is the screen rectangle of the + button (empty when there is no room).
func (m Model) AddButton() image.Rectangle {
	if m.rect.Dx() < addWidth+6 || m.rect.Dy() < 1 {
		return image.Rectangle{}
	}
	return image.Rect(m.rect.Max.X-addWidth-1, m.rect.Min.Y, m.rect.Max.X-1, m.rect.Min.Y+1)
}

// visible is how many rows fit.
func (m Model) visible() int { return max(m.rect.Dy()-rowsTop, 0) }

func (m *Model) clamp() {
	m.offset = min(max(m.offset, 0), max(len(m.items)-m.visible(), 0))
}

// move puts the keyboard cursor on row i and scrolls it into view.
func (m *Model) move(i int) {
	m.cursor = min(max(i, 0), max(len(m.items)-1, 0))
	if v := m.visible(); v > 0 {
		m.offset = min(max(m.offset, m.cursor-v+1), m.cursor)
	}
	m.clamp()
}

// Cursor is the keyboard's row (tests, mostly).
func (m Model) Cursor() int { return m.cursor }

// RowY is the screen line of connection i, or -1 when it is scrolled out of view.
func (m Model) RowY(i int) int {
	y := i - m.offset
	if i < 0 || i >= len(m.items) || y < 0 || y >= m.visible() {
		return -1
	}
	return m.rect.Min.Y + rowsTop + y
}

func (m Model) rowAt(x, y int) int {
	if x < m.rect.Min.X || x >= m.rect.Max.X || y < m.rect.Min.Y+rowsTop || y >= m.rect.Max.Y {
		return -1
	}
	i := m.offset + y - m.rect.Min.Y - rowsTop
	if i < 0 || i >= len(m.items) {
		return -1
	}
	return i
}

func in(r image.Rectangle, x, y int) bool { return image.Pt(x, y).In(r) }

func (m *Model) point(x, y int) {
	m.hover = m.rowAt(x, y)
	m.hoverAdd = in(m.AddButton(), x, y)
}

// Update handles keys (move, enter to edit) and the mouse (hover, the wheel,
// clicks). Keys only matter while the list has the keyboard.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		switch {
		case m.keys.Is(keymap.ConnectionsDown, ev):
			m.move(m.cursor + 1)
		case m.keys.Is(keymap.ConnectionsUp, ev):
			m.move(m.cursor - 1)
		case m.keys.Is(keymap.ConnectionsTop, ev):
			m.move(0)
		case m.keys.Is(keymap.ConnectionsBottom, ev):
			m.move(len(m.items) - 1)
		case m.keys.Is(keymap.ConnectionsOpen, ev):
			if m.cursor < len(m.items) {
				idx := m.items[m.cursor].Index
				return m, func() tea.Msg { return OpenMsg{Index: idx} }
			}
		case m.keys.Is(keymap.ConnectionsChange, ev):
			if m.cursor < len(m.items) {
				idx := m.items[m.cursor].Index
				return m, func() tea.Msg { return EditMsg{Index: idx} }
			}
		}
	case tea.MouseMotionMsg:
		m.point(ev.X, ev.Y)
	case tea.MouseWheelMsg:
		if in(m.rect, ev.X, ev.Y) {
			switch ev.Button {
			case tea.MouseWheelUp:
				m.offset -= wheelRows
			case tea.MouseWheelDown:
				m.offset += wheelRows
			}
			m.clamp()
		}
		m.point(ev.X, ev.Y)
	case tea.MouseClickMsg:
		if ev.Button == tea.MouseRight {
			if i := m.rowAt(ev.X, ev.Y); i >= 0 {
				idx := m.items[i].Index
				return m, func() tea.Msg { return EditMsg{Index: idx} }
			}
		}
		if ev.Button != tea.MouseLeft {
			return m, nil
		}
		if in(m.AddButton(), ev.X, ev.Y) {
			return m, func() tea.Msg { return AddMsg{} }
		}
		if i := m.rowAt(ev.X, ev.Y); i >= 0 {
			m.cursor = i
			idx := m.items[i].Index
			if m.onPencil(ev.X) {
				return m, func() tea.Msg { return EditMsg{Index: idx} }
			}
			return m, func() tea.Msg { return OpenMsg{Index: idx} }
		}
	}
	return m, nil
}

// PencilX is the screen column of the ✎ that the highlighted row shows.
func (m Model) PencilX() int { return m.rect.Max.X - 3 }

// onPencil reports whether x is on the ✎ or a cell beside it.
func (m Model) onPencil(x int) bool { return x >= m.PencilX()-1 && x <= m.PencilX()+1 }

// View draws the list: exactly the rectangle's width and height.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	blank := fill.Render(strings.Repeat(" ", w))
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}

	titleFG := lipgloss.Color("#93A1A1")
	if m.focused {
		titleFG = lipgloss.Color("#FFD479")
	}
	t := ansi.Truncate(" Connections", max(w-addWidth-1, 0), "…")
	line := titleSty.Foreground(titleFG).Render(t)
	if btn := m.AddButton(); !btn.Empty() {
		plus := plusIdle
		if m.hoverAdd {
			plus = plusHot
		}
		gap := max(btn.Min.X-m.rect.Min.X-ansi.StringWidth(t), 0)
		line += fill.Render(strings.Repeat(" ", gap)) + plus.Render(" + ") + fill.Render(" ")
	}
	lines[0] = padTo(line, w)

	if len(m.items) == 0 && h > rowsTop+1 {
		lines[rowsTop] = padTo(dimSty.Background(theme.Chrome).Render(ansi.Truncate(" no saved connections yet", w, "…")), w)
		lines[rowsTop+1] = padTo(dimSty.Background(theme.Chrome).Render(ansi.Truncate(" click + to add one", w, "…")), w)
	}
	for y := 0; y < m.visible(); y++ {
		i := m.offset + y
		if i >= len(m.items) {
			break
		}
		lines[rowsTop+y] = m.row(i, w)
	}
	return strings.Join(lines, "\n")
}

// row draws connection i exactly w cells wide; the last cell is never
// highlighted, like the Tables view, so no colour touches the divider.
func (m Model) row(i, w int) string {
	bg := theme.Chrome
	if i == m.hover || (m.focused && i == m.cursor) {
		bg = lipgloss.Color(theme.HexHighlight)
	}
	it := m.items[i]
	inner := w - 1
	lit := i == m.hover || (m.focused && i == m.cursor)
	// The right end says what kind it is; the highlighted row offers editing there.
	tail := it.Kind
	if lit {
		tail = "✎"
		// The kind stays beside the pencil when the name still fits.
		if both := it.Kind + " ✎"; inner >= 3+ansi.StringWidth(it.Name)+ansi.StringWidth(both) {
			tail = both
		}
	} else if inner < 2+ansi.StringWidth(tail)+4 {
		tail = ""
	}
	lead := " "
	if it.Open {
		lead = "•"
	}
	avail := inner - 1
	if tail != "" {
		avail -= ansi.StringWidth(tail) + 2
	}
	name := ansi.Truncate(it.Name, max(avail, 0), "…")
	gap := max(inner-1-ansi.StringWidth(name)-ansi.StringWidth(tail)-boolInt(tail != ""), 0)
	line := dimSty.Background(bg).Render(lead) + text.Background(bg).Render(name) + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", gap))
	if tail != "" {
		line += dimSty.Background(bg).Render(tail) + lipgloss.NewStyle().Background(bg).Render(" ")
	}
	return padTo(line, inner) + fill.Render(" ")
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// padTo pads (or cuts) a styled line to exactly w cells.
func padTo(line string, w int) string {
	switch got := ansi.StringWidth(line); {
	case got > w:
		return ansi.Truncate(line, w, "")
	case got < w:
		return line + fill.Render(strings.Repeat(" ", w-got))
	}
	return line
}
