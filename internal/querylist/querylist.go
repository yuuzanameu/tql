// Package querylist is the sidebar's list of saved queries: a filter, the name of
// the pool they are from, and one line for each.
package querylist

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/theme"
)

// What the list asks of the program.
type (
	OpenMsg   struct{ Name string }
	RenameMsg struct{ Name string }
	DeleteMsg struct {
		Name string
		Now  bool // the delete key twice: deliberate enough. After × the program asks.
	}
	PoolMsg struct{} // a click on the pool's name
)

// The lines above the list. The first is left blank for the program's switch.
const (
	filterY = 1
	poolY   = 2
	listTop = 3
)

// Model is the list.
type Model struct {
	pool    string // "": none chosen yet
	names   []string
	problem string

	filter  string
	editing bool // the filter box has the keyboard

	focused bool
	rect    image.Rectangle
	cursor  int
	offset  int
	hover   int  // the row under the pointer, or -1
	doomed  bool // the delete key has been pressed once

	keys keymap.Map
}

// New is an empty list.
func New() Model { return Model{hover: -1, keys: keymap.Default()} }

func (m *Model) SetKeymap(km keymap.Map) { m.keys = km }
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.clamp()
}

func (m *Model) SetFocused(f bool) {
	m.focused = f
	if !f {
		m.editing, m.doomed = false, false
	}
}

// Set shows a pool's queries, or why they could not be read.
func (m *Model) Set(pool string, names []string, err error) {
	if pool != m.pool {
		m.cursor, m.offset = 0, 0
	}
	m.pool, m.names, m.problem = pool, names, ""
	if err != nil {
		m.problem = err.Error()
	}
	m.hover, m.doomed = -1, false
	m.clamp()
}

// Editing reports whether the filter box is capturing keys.
func (m Model) Editing() bool { return m.editing }

// Shown are the names the filter leaves.
func (m Model) Shown() []string {
	q := strings.ToLower(strings.TrimSpace(m.filter))
	if q == "" {
		return m.names
	}
	var out []string
	for _, n := range m.names {
		if strings.Contains(strings.ToLower(n), q) {
			out = append(out, n)
		}
	}
	return out
}

func (m Model) listH() int { return max(m.rect.Dy()-listTop, 0) }

func (m *Model) clamp() {
	n, h := len(m.Shown()), m.listH()
	m.cursor = min(max(m.cursor, 0), max(n-1, 0))
	m.offset = min(max(m.offset, 0), max(n-h, 0))
}

func (m *Model) move(to int) {
	m.cursor = to
	m.clamp()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if h := m.listH(); h > 0 && m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
}

// RowY is the screen line of row i.
func (m Model) RowY(i int) int { return m.rect.Min.Y + listTop + i - m.offset }

func (m Model) rowAt(x, y int) int {
	if !image.Pt(x, y).In(m.rect) || y < m.rect.Min.Y+listTop {
		return -1
	}
	if i := y - m.rect.Min.Y - listTop + m.offset; i < len(m.Shown()) {
		return i
	}
	return -1
}

func send(msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }

// Update handles keys (when the list has the keyboard) and the mouse.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		return m.key(ev)
	case tea.MouseMotionMsg:
		m.hover = m.rowAt(ev.X, ev.Y)
	case tea.MouseWheelMsg:
		switch ev.Button {
		case tea.MouseWheelUp:
			m.offset--
		case tea.MouseWheelDown:
			m.offset++
		}
		m.clamp()
		m.hover = m.rowAt(ev.X, ev.Y)
	case tea.MouseClickMsg:
		m.doomed = false
		if ev.Button != tea.MouseLeft {
			break
		}
		m.editing = ev.Y == m.rect.Min.Y+filterY
		if ev.Y == m.rect.Min.Y+poolY {
			return m, send(PoolMsg{})
		}
		if i := m.rowAt(ev.X, ev.Y); i >= 0 {
			m.cursor = i
			// The × is in the last two cells of the row the pointer is on.
			if ev.X >= m.rect.Max.X-3 {
				return m, send(DeleteMsg{Name: m.Shown()[i]})
			}
			return m, send(OpenMsg{Name: m.Shown()[i]})
		}
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editing {
		switch msg.String() {
		case "enter", "down", "up", "tab":
			m.editing = false
		case "esc":
			m.filter, m.editing = "", false
		case "backspace":
			if r := []rune(m.filter); len(r) > 0 {
				m.filter = string(r[:len(r)-1])
			}
		case "ctrl+u", "ctrl+w", "ctrl+backspace", "ctrl+h", "alt+backspace":
			m.filter = ""
		default:
			if msg.Text != "" && len(m.filter) < 64 {
				m.filter += msg.Text
			}
		}
		m.cursor, m.offset = 0, 0
		return m, nil
	}
	is := func(id string) bool { return m.keys.Is(id, msg) }
	doomed := m.doomed
	m.doomed = false // any other key takes the first press back
	names := m.Shown()
	switch {
	case is(keymap.SavedDelete) && m.cursor < len(names):
		if !doomed {
			m.doomed = true
			return m, nil
		}
		return m, send(DeleteMsg{Name: names[m.cursor], Now: true})
	case is(keymap.SavedRename) && m.cursor < len(names):
		return m, send(RenameMsg{Name: names[m.cursor]})
	case is(keymap.SidebarDown):
		m.move(m.cursor + 1)
	case is(keymap.SidebarUp):
		m.move(m.cursor - 1)
	case is(keymap.SidebarTop):
		m.move(0)
	case is(keymap.SidebarBottom):
		m.move(len(m.Shown()) - 1)
	case is(keymap.SidebarPageDown):
		m.move(m.cursor + max(m.listH()-1, 1))
	case is(keymap.SidebarPageUp):
		m.move(m.cursor - max(m.listH()-1, 1))
	case is(keymap.SidebarFilter):
		m.editing = true
	case is(keymap.SidebarOpen):
		if m.cursor < len(names) {
			return m, send(OpenMsg{Name: names[m.cursor]})
		}
	case msg.String() == "esc":
		m.filter = ""
		m.clamp()
	}
	return m, nil
}

// Paste puts pasted text into the filter box, if it has the keyboard.
func (m Model) Paste(text string) Model {
	if m.editing {
		text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
		if r := []rune(m.filter + text); len(r) <= 64 {
			m.filter = string(r)
		}
		m.cursor, m.offset = 0, 0
	}
	return m
}

// View renders the list: exactly Dx cells wide and Dy lines tall.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	base := lipgloss.NewStyle().Background(theme.Chrome)
	text := base.Foreground(lipgloss.Color("#B7C4C4"))
	dim := base.Foreground(lipgloss.Color("#657B83"))
	line := func(s string, st lipgloss.Style) string {
		s = ansi.Truncate(s, w, "…")
		return st.Render(s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
	}
	lines := make([]string, h)
	for i := range lines {
		lines[i] = line("", base)
	}
	if h > filterY && w > 4 {
		box, st := "/ filter", dim.Background(theme.Header)
		switch {
		case m.editing:
			box, st = "/ "+m.filter, text.Background(lipgloss.Color(theme.HexHighlight))
		case m.filter != "":
			box, st = "/ "+m.filter, text.Background(theme.Header)
		}
		inner := w - 2
		if r := []rune(box); len(r) >= inner { // keep the end in view
			box = "/ …" + string(r[len(r)-max(inner-4, 0):])
		}
		caret := ""
		if m.editing {
			caret = theme.Caret("")
		}
		pad := max(inner-ansi.StringWidth(box)-ansi.StringWidth(caret), 0)
		lines[filterY] = base.Render(" ") + st.Render(box+caret+strings.Repeat(" ", pad)) + base.Render(" ")
	}
	if h > poolY {
		label := m.pool + " ▾"
		if m.pool == "" {
			label = "choose a pool ▾"
		}
		label = ansi.Truncate(label, max(w-1, 0), "…")
		lines[poolY] = line(strings.Repeat(" ", max(w-ansi.StringWidth(label)-1, 0))+label, dim)
	}
	names := m.Shown()
	if empty := ""; len(names) == 0 && h > listTop {
		switch {
		case m.problem != "":
			empty = m.problem
		case m.filter != "":
			empty = "no match"
		default:
			empty = "nothing saved yet"
		}
		lines[listTop] = line("  "+empty, dim)
	}
	for row := 0; row < m.listH() && m.offset+row < len(names); row++ {
		i := m.offset + row
		hot := i == m.hover || m.focused && !m.editing && i == m.cursor
		st, cross := text, " "
		if hot {
			st, cross = text.Background(lipgloss.Color(theme.HexHighlight)), "×"
		}
		label := "  " + names[i]
		if m.doomed && i == m.cursor {
			label, cross = "  "+m.keys.Short(keymap.SavedDelete)+" again to delete", " "
		}
		name := ansi.Truncate(label, max(w-4, 0), "…")
		gap := max(w-ansi.StringWidth(name)-2, 0)
		red := st.Foreground(lipgloss.Color("#E5786D"))
		lines[listTop+row] = ansi.Truncate(st.Render(name+strings.Repeat(" ", gap))+red.Render(cross)+st.Render(" "), w, "")
	}
	return strings.Join(lines, "\n")
}
