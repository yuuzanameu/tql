package bench

import (
	"image"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// OpenHelpMsg is sent when the footer's "? help" button is clicked; the shell
// owns the help box and opens it.
type OpenHelpMsg struct{}

var (
	barFill      = lipgloss.NewStyle().Background(lipgloss.Color("#00212A"))
	tabActive    = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("#0C353E"))
	tabFocusedFG = lipgloss.Color("#FFE08A")
	tabIdleFG    = lipgloss.Color("#7FA6B0")
)

// Model is the bench: tab bar on top, the active tab's content in the middle
// and the footer at the bottom. All three are always drawn, which is what keeps
// the bench usable when the sidebar is collapsed.
type Model struct {
	tab     *Tab // nil: nothing open
	rect    image.Rectangle
	focused bool
}

// New returns a bench showing tab (nil for the empty state).
func New(tab *Tab) Model { return Model{tab: tab} }

// Init starts loading the open tab's data.
func (m Model) Init() tea.Cmd {
	if m.tab == nil {
		return nil
	}
	return m.tab.Init()
}

// Tab returns the active tab, or nil.
func (m Model) Tab() *Tab { return m.tab }

// SetFocused marks whether the bench has keyboard focus.
func (m *Model) SetFocused(f bool) { m.focused = f }

// Geometry says where the parts of the bench are on screen.
type Geometry struct {
	TabBarY  int
	TableX   int
	TableTop int // the y of the table's header line
	FooterX  int
	FooterY  int
	FooterW  int
}

// Geometry returns the current layout.
func (m Model) Geometry() Geometry {
	return Geometry{
		TabBarY:  m.rect.Min.Y,
		TableX:   m.rect.Min.X + 1,
		TableTop: m.rect.Min.Y + 1,
		FooterX:  m.rect.Min.X + 1,
		FooterY:  m.rect.Max.Y - 1,
		FooterW:  max(m.rect.Dx()-2, 0),
	}
}

// SetRect gives the bench its screen rectangle and lays the parts out: a tab
// bar line on top, the footer line at the bottom, and the table between them
// with a one-cell margin on each side.
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	if m.tab == nil {
		return
	}
	g := m.Geometry()
	m.tab.setArea(
		image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Max.Y-1),
		image.Rect(g.FooterX, g.FooterY, g.FooterX+g.FooterW, g.FooterY+1),
	)
}

func (m Model) footer() Footer {
	w := m.Geometry().FooterW
	if m.tab == nil {
		return emptyFooter(w)
	}
	return m.tab.Footer(w)
}

func (m Model) onHelpButton(x, y int) bool {
	f, g := m.footer(), m.Geometry()
	return f.HelpX0 >= 0 && y == g.FooterY && x >= g.FooterX+f.HelpX0 && x < g.FooterX+f.HelpX1
}

// Update routes a message to the bench. Clicking the footer's help button asks
// the shell to open the help box; everything else is the tab's business.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if c, ok := msg.(tea.MouseClickMsg); ok && c.Button == tea.MouseLeft && m.onHelpButton(c.X, c.Y) {
		return m, func() tea.Msg { return OpenHelpMsg{} }
	}
	if m.tab == nil {
		return m, nil
	}
	return m, m.tab.Update(msg, m.focused)
}

// Prefetch asks the active tab's data for whatever is on screen. Call it after
// anything that can change what is visible (a resize, a layout change).
func (m Model) Prefetch() tea.Cmd {
	if m.tab == nil {
		return nil
	}
	return m.tab.table.Prefetch()
}

// HelpGroups lists the bench's keys and mouse gestures for the help box.
func (m Model) HelpGroups() [][]key.Binding {
	if m.tab == nil {
		return nil
	}
	return m.tab.HelpGroups()
}

// padTo pads a line with spaces up to width (it never truncates).
func padTo(line string, width int) string {
	return line + strings.Repeat(" ", max(width-ansi.StringWidth(line), 0))
}

// View renders the bench: exactly Dy lines of exactly Dx cells.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	blank := strings.Repeat(" ", w)
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}

	lines[0] = m.tabBar(w)
	if h >= 3 {
		for i, l := range m.content(w, h-2) {
			lines[1+i] = l
		}
	}
	if h >= 2 {
		f := m.footer()
		lines[h-1] = " " + padTo(f.Text, w-1)
	}
	return strings.Join(lines, "\n")
}

// tabBar is the top line. For now it shows the one open tab.
func (m Model) tabBar(w int) string {
	if m.tab == nil {
		return barFill.Render(strings.Repeat(" ", w))
	}
	label := ansi.Truncate(" "+m.tab.title+" ", max(w-1, 1), "…")
	fg := tabIdleFG
	if m.focused {
		fg = tabFocusedFG
	}
	used := ansi.StringWidth(label)
	return barFill.Render(" ") + tabActive.Foreground(fg).Render(label) + barFill.Render(strings.Repeat(" ", max(w-1-used, 0)))
}

// content is the middle: the table, or a hint when there is nothing to show.
func (m Model) content(w, h int) []string {
	lines := make([]string, h)
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	centre := func(msg string, style lipgloss.Style) {
		row := h / 2
		msg = ansi.Truncate(msg, w, "…") // a narrow bench must never overflow
		pad := max((w-ansi.StringWidth(msg))/2, 0)
		lines[row] = padTo(strings.Repeat(" ", pad)+style.Render(msg), w)
	}
	switch {
	case m.tab == nil:
		centre("Nothing open. Pick a table in the sidebar.", dim)
	case !m.tab.Ready():
		if err := m.tab.win.Err(); err != nil {
			centre(ansi.Truncate("error: "+err.Error()+"  (r: retry)", max(w-2, 1), "…"), warn)
		} else {
			centre("loading…", dim)
		}
	default:
		for i, l := range strings.Split(m.tab.table.View(), "\n") {
			if i >= h {
				break
			}
			lines[i] = padTo(" "+l, w)
		}
	}
	return lines
}
