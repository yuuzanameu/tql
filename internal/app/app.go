// Package app is the shell: it arranges the rail, the sidebar and the bench,
// decides who has focus, routes keys and mouse events, and owns the help box.
package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tql/internal/bench"
	"tql/internal/layout"
	"tql/internal/rail"
	"tql/internal/sidebar"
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
	bench bench.Model
	focus Focus
	modal bool // the keys & mouse help box is open
	w, h  int

	dragging   bool // the divider is being dragged
	dividerHot bool // the pointer is over the divider
	lastClick  time.Time
	now        func() time.Time
}

// New builds the shell around a tab (nil for an empty bench).
func New(tab *bench.Tab) Model {
	return Model{
		shell: layout.New(layout.DefaultConfig()),
		rail:  rail.New(),
		bench: bench.New(tab),
		focus: FocusBench,
		now:   time.Now,
	}
}

// SetClock replaces the clock used to detect double clicks (for tests).
func (m *Model) SetClock(now func() time.Time) { m.now = now }

// Read-only views, for tests.
func (m Model) Bench() bench.Model  { return m.bench }
func (m Model) Shell() layout.Shell { return m.shell }
func (m Model) Rail() rail.Model    { return m.rail }
func (m Model) Focus() Focus        { return m.focus }
func (m Model) HelpOpen() bool      { return m.modal }

func (m Model) Init() tea.Cmd { return m.bench.Init() }

// relayout recomputes every pane's rectangle. It runs after anything that can
// change them: a resize, collapsing the sidebar, dragging the divider.
func (m *Model) relayout() {
	m.shell.Resize(m.w, m.h)
	r := m.shell.Rects()
	m.bench.SetRect(r.Bench)
	if !r.SidebarVisible {
		m.focus = FocusBench // a hidden sidebar cannot hold the focus
		m.dragging, m.dividerHot = false, false
	}
	m.bench.SetFocused(m.focus == FocusBench)
}

func (m *Model) setFocus(f Focus) {
	m.focus = f
	m.bench.SetFocused(f == FocusBench)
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
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "?":
			m.modal = true
			return m, nil
		}
		if m.focus != FocusBench {
			return m, nil // the sidebar is a placeholder for now: no keys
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
			return m, nil, true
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
		return m, nil, false // the bench also wants motion (hover, scrollbar drags)

	case tea.MouseReleaseMsg:
		m.dragging = false
		return m, nil, false

	case tea.MouseWheelMsg:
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
		sl = strings.Split(sidebar.View(sidebar.Props{
			Title:   m.rail.Current.Label(),
			Hint:    "nothing here yet",
			Focused: m.focus == FocusSidebar,
		}, r.Sidebar.Dx(), m.h), "\n")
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
