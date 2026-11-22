// Package app is the shell: it arranges the rail, the sidebar and the bench,
// decides who has focus, routes keys and mouse events, and owns the help box.
package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tql/internal/bench"
	"tql/internal/connection"
	"tql/internal/layout"
	"tql/internal/rail"
	"tql/internal/sidebar"
	"tql/internal/source"
	"tql/internal/theme"
)

// Focus says which pane gets the keyboard.
type Focus int

const (
	FocusBench Focus = iota
	FocusSidebar
)

const (
	minW, minH  = 40, 8                  // below this the screen is too small to use
	doubleClick = 400 * time.Millisecond // two divider clicks closer than this reset its width
)

var (
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
	divIdle  = lipgloss.NewStyle().Foreground(theme.Raised).Background(theme.Chrome)
	divHot   = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1")).Background(theme.Chrome)
	divDrag  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454")).Background(theme.Chrome)
	tooltips = lipgloss.NewStyle().Foreground(lipgloss.Color("#EEE8D5")).Background(theme.Raised)
)

// Model is the whole application.
type Model struct {
	shell layout.Shell
	rail  rail.Model
	tree  sidebar.Model // the Tables view of the sidebar
	bench bench.Model
	focus Focus
	modal bool // the keys & mouse help box is open
	w, h  int

	conns     []connection.Connection
	pageSize  int
	openFirst bool                  // open the first connection that loads, once, when nothing is open
	opened    bool                  // that has happened (or the user opened something themselves)
	listed    []*sidebar.ObjectsMsg // each connection's listing once it has arrived, in connection order

	dragging   bool // the divider is being dragged
	dividerHot bool // the pointer is over the divider
	lastClick  time.Time
	now        func() time.Time
}

// Options say what the app starts with.
type Options struct {
	// Connections are listed in the sidebar's Tables view.
	Connections []connection.Connection
	// PageSize is the rows per page for paginated sources (0: the default).
	PageSize int
	// OpenFirst opens the first object that loads, so `tql file` shows the file at
	// once instead of waiting for a click.
	OpenFirst bool
	// Tab is a tab that is open from the start (for tests and simple setups).
	Tab *bench.Tab
}

// New builds the shell.
func New(o Options) Model {
	if o.PageSize <= 0 {
		o.PageSize = bench.DefaultPageSize
	}
	return Model{
		shell:     layout.New(layout.DefaultConfig()),
		rail:      rail.New(),
		tree:      sidebar.New(o.Connections),
		bench:     bench.New(o.Tab),
		focus:     FocusBench,
		now:       time.Now,
		conns:     o.Connections,
		pageSize:  o.PageSize,
		openFirst: o.OpenFirst,
		opened:    o.Tab != nil,
		listed:    make([]*sidebar.ObjectsMsg, len(o.Connections)),
	}
}

// SetClock replaces the clock used to detect double clicks (for tests).
func (m *Model) SetClock(now func() time.Time) { m.now = now }

// Read-only views, for tests.
func (m Model) Bench() bench.Model  { return m.bench }
func (m Model) Tree() sidebar.Model { return m.tree }
func (m Model) Shell() layout.Shell { return m.shell }
func (m Model) Rail() rail.Model    { return m.rail }
func (m Model) Focus() Focus        { return m.focus }
func (m Model) HelpOpen() bool      { return m.modal }

func (m Model) Init() tea.Cmd { return tea.Batch(m.bench.Init(), m.tree.Init()) }

// relayout recomputes every pane's rectangle. It runs after anything that can
// change them: a resize, collapsing the sidebar, dragging the divider.
func (m *Model) relayout() {
	m.shell.Resize(m.w, m.h)
	r := m.shell.Rects()
	m.bench.SetRect(r.Bench)
	m.tree.SetRect(r.Sidebar) // empty when the sidebar is hidden
	if !r.SidebarVisible {
		m.focus = FocusBench // a hidden sidebar cannot hold the focus
		m.dragging, m.dividerHot = false, false
	}
	m.syncFocus()
}

func (m *Model) setFocus(f Focus) {
	m.focus = f
	m.syncFocus()
}

// syncFocus tells the panes whether they hold the keyboard. The tree only does
// while the Tables view is showing.
func (m *Model) syncFocus() {
	m.bench.SetFocused(m.focus == FocusBench)
	m.tree.SetFocused(m.focus == FocusSidebar && m.rail.Current == rail.Tables)
}

// treeShowing reports whether the sidebar shows the tree (the Tables view).
func (m Model) treeShowing() bool { return m.shell.Visible() && m.rail.Current == rail.Tables }

// openedMsg is the result of opening an object.
type openedMsg struct {
	conn int
	obj  connection.Object
	src  source.Source
	err  error
}

// openCmd opens an object off the UI thread.
func (m Model) openCmd(i int, o connection.Object) tea.Cmd {
	c := m.conns[i]
	return func() tea.Msg {
		src, err := c.Open(context.Background(), o)
		return openedMsg{conn: i, obj: o, src: src, err: err}
	}
}

// syncMarks tells the sidebar which objects have tabs and which one is active.
func (m *Model) syncMarks() {
	var ms []sidebar.Mount
	for _, k := range m.bench.Mounted() {
		ms = append(ms, sidebar.Mount{Conn: k.Conn, Object: k.Object})
	}
	m.tree.SetMounted(ms)
	if t := m.bench.Tab(); t != nil {
		if k, ok := t.Key(); ok {
			m.tree.SetOpen(k.Conn, k.Object, true)
			return
		}
	}
	m.tree.SetOpen(0, "", false)
}

// show mounts an opened object as a new tab at the end of the strip, activates
// it and gives it the keyboard. An object that already has a tab just gets it
// activated (it can have lost the race with a second click while opening).
func (m *Model) show(msg openedMsg) tea.Cmd {
	key := bench.Key{Conn: msg.conn, Object: msg.obj.Name}
	m.opened = true
	m.setFocus(FocusBench)
	if i := m.bench.Find(key); i >= 0 {
		m.bench.Activate(i)
		m.syncMarks()
		return m.bench.Prefetch()
	}
	tab := bench.NewTab(connection.Title(m.conns[msg.conn], msg.obj), msg.src, m.pageSize)
	tab.SetKey(key)
	m.bench.AddTab(tab)
	m.syncMarks()
	m.relayout()
	return tea.Batch(tab.Init(), m.bench.Prefetch())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.relayout()
		return m, m.bench.Prefetch()

	case bench.OpenHelpMsg:
		m.modal = true
		return m, nil

	case sidebar.ObjectsMsg:
		m.tree, _ = m.tree.Update(msg)
		if msg.Conn >= 0 && msg.Conn < len(m.listed) {
			listing := msg
			m.listed[msg.Conn] = &listing
		}
		// `tql file` should show the file, not wait for a click. Only the files given
		// on the command line count (a saved connection never opens by itself), taken
		// in the order given: wait for earlier ones to finish, and open the first that
		// has something, so which file opens never depends on which one happened to
		// load fastest. Once only, and not if the user got there first.
		if m.openFirst && !m.opened {
			for i, l := range m.listed {
				if !connection.OneOff(m.conns[i]) {
					continue
				}
				switch {
				case l == nil:
					return m, nil // an earlier file is still loading
				case l.Err == nil && len(l.Objects) > 0:
					m.opened = true
					return m, m.openCmd(i, l.Objects[0])
				}
			}
		}
		return m, nil

	case sidebar.OpenMsg:
		if i := m.bench.Find(bench.Key{Conn: msg.Conn, Object: msg.Object.Name}); i >= 0 {
			m.opened = true
			m.bench.Activate(i) // already mounted: just go to its tab
			m.syncMarks()
			m.setFocus(FocusBench)
			return m, m.bench.Prefetch()
		}
		m.opened = true // the user chose; no auto-open after this
		return m, m.openCmd(msg.Conn, msg.Object)

	case openedMsg:
		if msg.err != nil {
			m.tree.Fail(msg.conn, msg.err)
			return m, nil
		}
		return m, m.show(msg)

	case tea.KeyPressMsg:
		if m.modal {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc", "?", "q", "enter":
				m.modal = false
			}
			return m, nil // nothing else sees keys while the box is open
		}
		if m.focus == FocusSidebar && m.treeShowing() && m.tree.Editing() {
			// The filter box is capturing keys: q, ? and r are letters here.
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			var cmd tea.Cmd
			m.tree, cmd = m.tree.Update(msg)
			return m, cmd
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "?":
			m.modal = true
			return m, nil
		}
		if m.focus == FocusSidebar {
			if m.treeShowing() {
				var cmd tea.Cmd
				m.tree, cmd = m.tree.Update(msg)
				return m, cmd
			}
			return m, nil // the Connections view is a placeholder for now: no keys
		}

	case tea.MouseMsg:
		var done bool
		var cmd tea.Cmd
		if m, cmd, done = m.mouse(msg); done {
			return m, cmd
		}
	}

	var cmd tea.Cmd
	m.bench, cmd = m.bench.Update(msg)
	m.syncMarks() // a tab may have been selected or closed
	return m, tea.Batch(cmd, m.bench.Prefetch())
}

// mouse handles what belongs to the shell: the help box, the rail, the
// divider and focus. It returns done=true when the event needs no further
// routing; otherwise the bench gets it.
func (m Model) mouse(msg tea.MouseMsg) (Model, tea.Cmd, bool) {
	if m.modal {
		if c, ok := msg.(tea.MouseClickMsg); ok && !m.inModal(c.X, c.Y) {
			m.modal = false
		}
		return m, nil, true
	}
	r := m.shell.Rects()

	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		if ev.Button != tea.MouseLeft {
			// Other buttons only matter inside the bench (a right-click on a sort arrow).
			return m, nil, !layout.In(r.Bench, ev.X, ev.Y)
		}
		switch {
		case r.SidebarVisible && layout.In(r.Divider, ev.X, ev.Y):
			now := m.now()
			if now.Sub(m.lastClick) < doubleClick {
				m.shell.ResetSidebarWidth()
				m.lastClick = time.Time{}
				m.dragging = false
				m.relayout()
				return m, m.bench.Prefetch(), true
			}
			m.lastClick = now
			m.dragging = true
			return m, nil, true
		case layout.In(r.Rail, ev.X, ev.Y):
			m.clickRail(ev.X-r.Rail.Min.X, ev.Y)
			return m, m.bench.Prefetch(), true
		case r.SidebarVisible && layout.In(r.Sidebar, ev.X, ev.Y):
			m.setFocus(FocusSidebar)
			var cmd tea.Cmd
			if m.treeShowing() {
				m.tree, cmd = m.tree.Update(ev)
			}
			return m, cmd, true
		case layout.In(r.Bench, ev.X, ev.Y):
			m.setFocus(FocusBench)
			return m, nil, false // the bench handles the click itself
		}
		return m, nil, true

	case tea.MouseMotionMsg:
		if m.dragging {
			if ev.Button != tea.MouseLeft { // released outside the window
				m.dragging = false
			} else {
				m.shell.DragTo(ev.X)
				m.relayout()
				return m, m.bench.Prefetch(), true
			}
		}
		m.dividerHot = r.SidebarVisible && layout.In(r.Divider, ev.X, ev.Y)
		inRail := layout.In(r.Rail, ev.X, ev.Y)
		item, ok := rail.ItemAt(ev.X-r.Rail.Min.X, ev.Y)
		m.rail.SetHover(item, ok && inRail)
		m.rail.SetHoverToggle(inRail && rail.ToggleAt(ev.X-r.Rail.Min.X, ev.Y, m.h))
		if m.treeShowing() {
			m.tree, _ = m.tree.Update(ev) // hover, and a scrollbar drag that wandered off
		}
		return m, nil, false // the bench also wants motion (hover, scrollbar drags)

	case tea.MouseReleaseMsg:
		m.dragging = false
		if m.treeShowing() {
			m.tree, _ = m.tree.Update(ev)
		}
		return m, nil, false

	case tea.MouseWheelMsg:
		if m.treeShowing() && layout.In(r.Sidebar, ev.X, ev.Y) {
			m.tree, _ = m.tree.Update(ev)
			return m, nil, true
		}
		return m, nil, !layout.In(r.Bench, ev.X, ev.Y)
	}
	return m, nil, false
}

// clickRail switches the sidebar view, or collapses it when the active item is
// clicked again. The toggle at the bottom of the rail collapses and reopens it.
func (m *Model) clickRail(x, y int) {
	if rail.ToggleAt(x, y, m.h) {
		m.shell.Toggle()
		m.relayout()
		return
	}
	item, ok := rail.ItemAt(x, y)
	if !ok {
		return
	}
	if m.shell.Visible() && item == m.rail.Current {
		m.shell.SetOpen(false)
	} else {
		m.rail.Current = item
		m.shell.SetOpen(true)
	}
	m.relayout()
}

func (m Model) View() tea.View {
	var out string
	if m.w < minW || m.h < minH {
		out = "terminal too small"
	} else {
		out = m.compose()
		if !m.modal {
			out = m.withTooltip(out)
		}
		if m.modal {
			box, x, y := m.modalBox()
			out = overlay(out, m.w, m.h, box, x, y)
		}
	}
	// Whatever the widgets left unpainted gets the app background, cell by cell.
	// The terminal's own background is deliberately left alone: redefining it would
	// make the window translucent in terminals with opacity (see package theme).
	out = theme.Apply(out, m.w, m.h)
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover needs motion events
	return v
}

// compose draws the panes side by side, line by line.
func (m Model) compose() string {
	r := m.shell.Rects()
	lines := make([]string, m.h)
	rl := strings.Split(m.rail.View(m.h, r.SidebarVisible), "\n")
	bl := strings.Split(m.bench.View(), "\n")

	var sl []string
	var div string
	if r.SidebarVisible {
		if m.rail.Current == rail.Tables {
			sl = strings.Split(m.tree.View(), "\n")
		} else {
			sl = strings.Split(sidebar.Placeholder(sidebar.Props{
				Title:   m.rail.Current.Label(),
				Hint:    "nothing here yet",
				Focused: m.focus == FocusSidebar,
			}, r.Sidebar.Dx(), m.h), "\n")
		}
		style := divIdle
		switch {
		case m.dragging:
			style = divDrag
		case m.dividerHot:
			style = divHot
		}
		div = style.Render("│")
	}
	for y := range lines {
		line := rl[y]
		if r.SidebarVisible {
			line += sl[y] + div
		}
		lines[y] = line + bl[y]
	}
	return strings.Join(lines, "\n")
}

// withTooltip labels the hovered rail item, or the toggle, with a small box
// beside it.
func (m Model) withTooltip(base string) string {
	switch item, ok := m.rail.Hover(); {
	case m.rail.HoverToggle():
		label := tooltips.Render(" " + rail.ToggleLabel(m.shell.Visible()) + " ")
		return overlay(base, m.w, m.h, label, rail.Width, rail.ToggleGlyphY(m.h))
	case ok:
		label := tooltips.Render(" " + item.Label() + " ")
		return overlay(base, m.w, m.h, label, rail.Width, rail.GlyphY(item))
	}
	return base
}
