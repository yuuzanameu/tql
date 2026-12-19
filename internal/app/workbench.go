package app

import (
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"tql/internal/bench"
	"tql/internal/connection"
	"tql/internal/rail"
	"tql/internal/sidebar"
)

// workbench is one open connection: its own tree, tabs and query editors, and
// which of its panes has the keyboard. Switching workbenches swaps all of it at
// once and touches nothing in the others. Home is a workbench without a
// connection, whose sidebar is the list of saved ones.
type workbench struct {
	conn     connection.Connection // nil for home
	tree     sidebar.Model         // the connection's objects
	bench    bench.Model
	focus    Focus
	lastTabs int  // how many tabs there were at the last sync: closing the last one moves the focus
	opened   bool // a file's table has been shown, or the user chose something: no auto-open
}

// newWorkbench is a workbench for a connection, not yet listed (see open).
func (m *Model) newWorkbench(c connection.Connection) *workbench {
	wb := &workbench{
		conn:  c,
		tree:  sidebar.New([]connection.Connection{c}),
		bench: bench.New(nil),
		focus: FocusSidebar,
	}
	wb.tree.SetKeymap(m.keys)
	return wb
}

// start lists a new workbench's objects: opening one connects it.
func (wb *workbench) start() tea.Cmd {
	if connection.OneOff(wb.conn) {
		return wb.tree.Init()
	}
	return wb.tree.Expand(0)
}

func (m Model) atHome() bool { return m.cur == rail.Home }

// Current is the workbench on screen (rail.Home for home) and Workbenches the
// names of the open ones, in the rail's order (tests, mostly).
func (m Model) Current() int { return m.cur }
func (m Model) Workbenches() []string {
	out := make([]string, len(m.benches))
	for i, wb := range m.benches {
		out[i] = wb.conn.Name()
	}
	return out
}

// benchOf is the open workbench of a connection, or -1. It is the connection
// itself that counts, not its address: the same server saved twice is two.
func (m Model) benchOf(c connection.Connection) int {
	for i, wb := range m.benches {
		if wb.conn == c {
			return i
		}
	}
	return -1
}

// benchByUID is the workbench whose tree asked for something, or nil.
func (m Model) benchByUID(uid int) *workbench {
	for _, wb := range m.benches {
		if wb.tree.UID(0) == uid {
			return wb
		}
	}
	return nil
}

// within runs fn with another workbench in place of the one on screen, for an
// answer that arrives for a workbench in the background.
func (m *Model) within(wb *workbench, fn func()) {
	shown, cur := m.workbench, m.cur
	if wb == shown {
		fn()
		return
	}
	m.workbench, m.cur = wb, m.benchOf(wb.conn)
	fn()
	m.bench.SetFocused(false)
	m.workbench, m.cur = shown, cur
	m.relayout()
}

// switchTo puts a workbench (or home) on screen.
func (m *Model) switchTo(i int) tea.Cmd {
	if i != rail.Home && (i < 0 || i >= len(m.benches)) {
		return nil
	}
	// Nothing half-done carries over: a question, a notice, the start of a chord.
	m.cancelQuit()
	m.clearFlash()
	m.pending, m.heldKey = "", nil
	m.bench.SetFocused(false)
	m.tree.SetFocused(false)
	m.cur = i
	if i == rail.Home {
		m.workbench = m.home
		m.focus = FocusSidebar
	} else {
		m.workbench = m.benches[i]
	}
	m.candDirty = true
	m.relayout()
	return m.bench.Prefetch()
}

// cycleWorkbench goes to the next or previous open workbench, wrapping.
func (m *Model) cycleWorkbench(d int) tea.Cmd {
	n := len(m.benches)
	if n == 0 {
		return nil
	}
	i := m.cur + d
	if m.atHome() && d < 0 {
		i = n - 1
	}
	return m.switchTo((i + n) % n)
}

// openWorkbench goes to connection i's workbench, opening one if there is none,
// at position at of the rail (-1: at the end).
func (m *Model) openWorkbench(i, at int) tea.Cmd {
	if i < 0 || i >= len(m.conns) {
		return nil
	}
	if j := m.benchOf(m.conns[i]); j >= 0 {
		return m.switchTo(j)
	}
	return m.addWorkbench(m.newWorkbench(m.conns[i]), at)
}

// addWorkbench puts a new workbench in the rail, shows it and connects it.
func (m *Model) addWorkbench(wb *workbench, at int) tea.Cmd {
	if at < 0 || at > len(m.benches) {
		at = len(m.benches)
	}
	m.benches = append(m.benches[:at:at], append([]*workbench{wb}, m.benches[at:]...)...)
	cmd := wb.start()
	return tea.Batch(cmd, m.switchTo(at))
}

// dropWorkbench takes a workbench out: its tabs are closed (cancelling what they
// had asked for) and the connection is closed. The one on screen, if it was that,
// gives way to its neighbour, else to home.
func (m *Model) dropWorkbench(i int) {
	wb := m.benches[i]
	for len(wb.bench.Tabs()) > 0 {
		wb.bench.CloseTab()
	}
	closeConn(wb.conn)
	cur := m.cur
	m.benches = append(m.benches[:i:i], m.benches[i+1:]...)
	switch {
	case cur == i:
		next := min(i, len(m.benches)-1) // -1 is home
		m.cur, m.workbench = next, m.home
		if next >= 0 {
			m.workbench = m.benches[next]
		}
		m.candDirty = true
	case cur > i:
		m.cur = cur - 1
	}
}

// closeWorkbench closes a workbench for the user. A file is forgotten with it; a
// saved connection stays at home, to be opened again.
func (m *Model) closeWorkbench(i int) tea.Cmd {
	if i < 0 || i >= len(m.benches) {
		return nil
	}
	c := m.benches[i].conn
	m.dropWorkbench(i)
	if connection.OneOff(c) {
		for j, x := range m.conns {
			if x == c {
				m.conns = append(m.conns[:j:j], m.conns[j+1:]...)
				break
			}
		}
	}
	m.relayout()
	return m.bench.Prefetch()
}

// syncRail shows the open workbenches in the rail and marks them at home.
func (m *Model) syncRail() {
	entries := make([]rail.Entry, len(m.benches))
	for i, wb := range m.benches {
		name := wb.conn.Name()
		entries[i] = rail.Entry{Short: initials(name, connection.OneOff(wb.conn)), Label: name}
	}
	m.rail.Set(m.h, entries, m.cur)
	m.syncList()
}

// initials are the two letters a workbench goes by in the rail: the first of its
// first two words, or the first two of a single one.
func initials(name string, file bool) string {
	if file {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var out []rune
	switch {
	case len(words) >= 2:
		out = []rune{[]rune(words[0])[0], []rune(words[1])[0]}
	case len(words) == 1:
		out = []rune(words[0])
	default:
		return "?"
	}
	// Wide characters take the whole width on their own.
	short := ""
	for _, r := range out {
		w := 1
		if r >= 0x1100 {
			w = 2
		}
		if len([]rune(short))+w > 2 {
			break
		}
		short += string(r)
		if w == 2 {
			break
		}
	}
	return short
}
