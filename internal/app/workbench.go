package app

import (
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/querylist"
	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/sidebar"
)

// workbench is one open connection: its own tree, tabs and query editors, and
// which of its panes has the keyboard. Switching workbenches swaps all of it at
// once and touches nothing in the others. Home is a workbench without a
// connection, whose sidebar is the list of saved ones.
type workbench struct {
	conn         connection.Connection // nil for home
	tree         sidebar.Model         // the connection's objects
	bench        bench.Model
	focus        Focus
	lastTabs     int  // how many tabs there were at the last sync: closing the last one moves the focus
	opened       bool // a file's table has been shown, or the user chose something: no auto-open
	family       *family
	queries      querylist.Model // the sidebar's other view
	wantsQueries bool            // that view is the one showing
}

// family is the workbenches one connection has made, one for each database that
// has been looked at. Only one of them is in the rail at a time; the others keep
// their tree, tabs and query text until switched back to.
type family struct {
	root    connection.Connection
	members map[string]*workbench // by database
}

// root is the connection the workbench was opened for, whatever database it is on.
func (wb *workbench) root() connection.Connection {
	if wb.family != nil {
		return wb.family.root
	}
	return wb.conn
}

// members is the workbench and those of the connection's other databases.
func (wb *workbench) members() []*workbench {
	if wb.family == nil {
		return []*workbench{wb}
	}
	out := make([]*workbench, 0, len(wb.family.members))
	for _, x := range wb.family.members {
		out = append(out, x)
	}
	return out
}

// switchDatabase puts the workbench of another database in this one's place.
func (m *Model) switchDatabase(name string) tea.Cmd {
	old := m.workbench
	from, ok := old.conn.(connection.Databases)
	if !ok || m.atHome() || name == from.Database() {
		return nil
	}
	if old.family == nil {
		old.family = &family{root: old.conn, members: map[string]*workbench{from.Database(): old}}
	}
	next, open := old.family.members[name], tea.Cmd(nil)
	if next == nil {
		next = m.newWorkbench(from.Sibling(name))
		next.family = old.family
		old.family.members[name] = next
		open = next.start()
	}
	m.benches[m.cur] = next
	if r, ok := old.conn.(connection.Resting); ok {
		go r.Rest() // may wait on the network; the UI must not
	}
	return tea.Batch(open, m.switchTo(m.cur))
}

// newWorkbench is a workbench for a connection, not yet listed (see open).
func (m *Model) newWorkbench(c connection.Connection) *workbench {
	wb := &workbench{
		conn:    c,
		tree:    sidebar.New([]connection.Connection{c}),
		queries: querylist.New(),
		bench:   bench.New(nil),
		focus:   FocusSidebar,
	}
	wb.tree.SetKeymap(m.keys)
	wb.bench.SetShortcuts(m.emptyShortcuts(c))
	wb.queries.SetKeymap(m.keys)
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
		if wb.root() == c {
			return i
		}
	}
	return -1
}

// benchByUID is the workbench whose tree asked for something, in whichever
// workspace it is, or nil.
func (m Model) benchByUID(uid int) *workbench {
	for _, wb := range m.everyWorkbench() {
		if wb.conn != nil && wb.tree.UID(0) == uid {
			return wb
		}
	}
	return nil
}

// within runs fn with another workbench in place of the one on screen, for an
// answer that arrives for a workbench in the background.
func (m *Model) within(wb *workbench, fn func()) {
	shownSpace, shown := m.space, m.workbench
	if wb == shown {
		fn()
		return
	}
	s := m.spaceOf(wb)
	cur := s.cur
	m.space, m.workbench = s, wb
	m.cur = m.benchOf(wb.root())
	fn()
	m.bench.SetFocused(false)
	s.cur = cur
	m.space, m.workbench = shownSpace, shown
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
	m.queries.SetFocused(false)
	m.queriesFocused = false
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
// had asked for) and the connection is closed, for every database it was on. The
// one on screen, if it was that, gives way to its neighbour, else to home.
func (m *Model) dropWorkbench(i int) {
	shutWorkbench(m.benches[i])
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

// shutWorkbench ends everything a workbench holds.
func shutWorkbench(wb *workbench) {
	for _, x := range wb.members() {
		for len(x.bench.Tabs()) > 0 {
			x.bench.CloseTab()
		}
		closeConn(x.conn)
	}
}

// closeWorkbench closes a workbench for the user. A file is forgotten with it; a
// saved connection stays at home, to be opened again.
func (m *Model) closeWorkbench(i int) tea.Cmd {
	if i < 0 || i >= len(m.benches) {
		return nil
	}
	c := m.benches[i].root()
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
		name := wb.root().Name()
		entries[i] = rail.Entry{Short: initials(name, connection.OneOff(wb.root())), Label: name}
	}
	m.rail.Set(m.h, entries, m.cur, m.colour)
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
