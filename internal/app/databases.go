package app

import (
	"context"
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/connection"
	"tql/internal/keymap"
	"tql/internal/theme"
)

// The databases pop-up lists what else is on the workbench's server. Picking one
// opens a workbench of its own for it, so nothing ever changes database under a
// tab that is already open.

const (
	pickerW    = 36
	pickerRows = 12
)

type databasePicker struct {
	from    connection.Databases
	names   []string
	err     error
	loading bool
	cursor  int
	offset  int
}

// databasesMsg is the server's answer.
type databasesMsg struct {
	from  connection.Databases
	names []string
	err   error
}

// hasDatabases reports whether the workbench on screen has a server with several.
func (m Model) hasDatabases() bool {
	_, ok := m.conn.(connection.Databases)
	return ok
}

// treeRect leaves the sidebar's last line to the databases button, where there is one.
func (m Model) treeRect(r image.Rectangle) image.Rectangle {
	if m.hasDatabases() && r.Dy() > 1 {
		r.Max.Y--
	}
	return r
}

func (m Model) onDatabasesButton(x, y int) bool {
	r := m.shell.Rects()
	return m.treeShowing() && m.hasDatabases() && image.Pt(x, y).In(r.Sidebar) && y == r.Sidebar.Max.Y-1
}

func (m Model) databasesButton(w int) string {
	text := ansi.Truncate(" ⇄ databases…  "+m.keys.Short(keymap.Databases), w, "…")
	pad := strings.Repeat(" ", max(w-ansi.StringWidth(text), 0))
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#7FA6B0")).Background(theme.Chrome).Render(text + pad)
}

// openDatabases shows the pop-up and asks the server.
func (m *Model) openDatabases() tea.Cmd {
	from, ok := m.conn.(connection.Databases)
	if !ok {
		m.flash("there are no other databases to open here")
		return nil
	}
	m.databases = &databasePicker{from: from, loading: true}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		names, err := from.Databases(ctx)
		return databasesMsg{from: from, names: names, err: err}
	}
}

func (m *Model) gotDatabases(msg databasesMsg) {
	p := m.databases
	if p == nil || p.from != msg.from {
		return // closed, or asked again elsewhere
	}
	p.loading, p.names, p.err = false, msg.names, msg.err
	for i, n := range p.names {
		if n == p.from.Database() {
			p.move(i)
		}
	}
}

func (p *databasePicker) move(i int) {
	p.cursor = min(max(i, 0), max(len(p.names)-1, 0))
	p.offset = min(max(p.offset, p.cursor-pickerRows+1), p.cursor)
}

// openDatabase goes to the workbench of the picked database, making one if needed.
// The connection's own database, and one already saved, are those workbenches.
func (m *Model) openDatabase(i int) tea.Cmd {
	p := m.databases
	if p == nil || i < 0 || i >= len(p.names) {
		return nil
	}
	m.databases = nil
	name := p.names[i]
	if name == p.from.Database() {
		return nil
	}
	sib := p.from.Sibling(name)
	for j, wb := range m.benches {
		if wb.conn.Name() == sib.Name() {
			return m.switchTo(j)
		}
	}
	for j, c := range m.conns {
		if !connection.OneOff(c) && c.Name() == sib.Name() {
			return m.openWorkbench(j, -1)
		}
	}
	return m.addWorkbench(m.newWorkbench(sib), m.cur+1)
}

func (m *Model) databaseKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.databases
	switch {
	case msg.String() == "esc" || m.keys.Is(keymap.Databases, msg) || m.keys.Is(keymap.Quit, msg):
		m.databases = nil
	case msg.String() == "enter":
		return m.openDatabase(p.cursor)
	case msg.String() == "up" || msg.String() == "k":
		p.move(p.cursor - 1)
	case msg.String() == "down" || msg.String() == "j":
		p.move(p.cursor + 1)
	}
	return nil
}

func (m *Model) databaseMouse(msg tea.MouseMsg) tea.Cmd {
	p := m.databases
	box, x, y := m.databaseBox()
	in := func(mx, my int) bool {
		return mx >= x && mx < x+lipgloss.Width(box) && my >= y && my < y+lipgloss.Height(box)
	}
	// Rows start under the border, the title and a blank line.
	row := func(my int) int {
		n := my - y - 3
		if n < 0 || n >= pickerRows || p.offset+n >= len(p.names) {
			return -1
		}
		return p.offset + n
	}
	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		if !in(ev.X, ev.Y) {
			m.databases = nil
		} else if i := row(ev.Y); i >= 0 && ev.Button == tea.MouseLeft {
			return m.openDatabase(i)
		}
	case tea.MouseMotionMsg:
		if i := row(ev.Y); i >= 0 && in(ev.X, ev.Y) {
			p.cursor = i
		}
	case tea.MouseWheelMsg:
		switch ev.Button {
		case tea.MouseWheelUp:
			p.move(p.cursor - 1)
		case tea.MouseWheelDown:
			p.move(p.cursor + 1)
		}
	}
	return nil
}

// databaseBox renders the pop-up and says where it goes.
func (m Model) databaseBox() (box string, x, y int) {
	p := m.databases
	w := min(pickerW, max(m.w-4, 10))
	line := func(s string, style lipgloss.Style) string {
		s = ansi.Truncate(s, w, "…")
		return style.Render(s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
	}
	plain := lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0"))
	lines := []string{line("Databases", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFD479"))), ""}
	switch {
	case p.loading:
		lines = append(lines, line("loading…", dim))
	case p.err != nil:
		lines = append(lines, line(p.err.Error(), lipgloss.NewStyle().Foreground(lipgloss.Color("#E5786D"))))
	}
	for i := p.offset; i < len(p.names) && i < p.offset+pickerRows; i++ {
		style, mark := plain, "  "
		if p.names[i] == p.from.Database() {
			mark = "• "
		}
		if i == p.cursor {
			style = style.Background(lipgloss.Color(theme.HexHighlight))
		}
		lines = append(lines, line(mark+p.names[i], style))
	}
	lines = append(lines, "", line("enter opens a workbench · esc", dim))
	box = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
	box = theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome)
	return box, max((m.w-lipgloss.Width(box))/2, 0), max((m.h-lipgloss.Height(box))/2, 0)
}
