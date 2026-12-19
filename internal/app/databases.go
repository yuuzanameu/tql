package app

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/theme"
)

// The databases pop-up lists what else is on the workbench's server. Picking one
// switches the workbench to it: tree, tabs and query text are that database's, so
// nothing ever changes database under a tab that is already open.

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

// openDatabases shows the pop-up and asks the server.
func (m *Model) openDatabases() tea.Cmd {
	from, ok := m.conn.(connection.Databases)
	if !ok {
		m.flash("there are no other databases to open here")
		return nil
	}
	m.databases = &databasePicker{from: from, loading: true}
	askers, known := m.databaseAskers(from)
	return func() tea.Msg {
		names, err := askDatabases(from, askers, known)
		return databasesMsg{from: from, names: names, err: err}
	}
}

// databaseAskers is who can be asked for the server's databases, the one on
// screen first, and the databases already looked at. The one on screen may be a
// database that lets nobody in, and there must still be a way out of it.
func (m Model) databaseAskers(from connection.Databases) (askers []connection.Databases, known []string) {
	askers = []connection.Databases{from}
	f := m.family
	if f == nil {
		return askers, []string{from.Database()}
	}
	for name := range f.members {
		known = append(known, name)
	}
	slices.Sort(known)
	root, _ := f.root.(connection.Databases)
	if root != nil && root != from {
		askers = append(askers, root)
	}
	for _, name := range known {
		if x, ok := f.members[name].conn.(connection.Databases); ok && x != from && x != root {
			askers = append(askers, x)
		}
	}
	return askers, known
}

// askDatabases asks each in turn until one answers. If none does, the databases
// already looked at come back with the first one's complaint.
func askDatabases(current connection.Databases, askers []connection.Databases, known []string) ([]string, error) {
	var first error
	for _, a := range askers {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		names, err := a.Databases(ctx)
		cancel()
		// Asking connected to a database that is not on screen: let go of it again.
		if r, ok := a.(connection.Resting); ok && a != current {
			r.Rest()
		}
		if err == nil {
			return names, nil
		}
		if first == nil {
			first = err
		}
	}
	return known, first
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

// openDatabase switches the workbench to the picked database.
func (m *Model) openDatabase(i int) tea.Cmd {
	p := m.databases
	if p == nil || i < 0 || i >= len(p.names) {
		return nil
	}
	m.databases = nil
	return m.switchDatabase(p.names[i])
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
	// Rows start under the border, the title, a blank line and any note.
	row := func(my int) int {
		n := my - y - 3
		if p.err != nil {
			n--
		}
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
		lines = append(lines, line("no list: only those opened before", lipgloss.NewStyle().Foreground(lipgloss.Color("#E5786D"))))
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
	lines = append(lines, "", line("enter switches · esc", dim))
	box = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
	box = theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome)
	return box, max((m.w-lipgloss.Width(box))/2, 0), max((m.h-lipgloss.Height(box))/2, 0)
}
