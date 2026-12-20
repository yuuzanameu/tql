package bench

import (
	"image"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/editor"
	"github.com/yuuzanameu/tql/internal/table"
	"github.com/yuuzanameu/tql/internal/theme"
	"github.com/yuuzanameu/tql/internal/viewer"
)

// OpenHelpMsg is sent when the footer's "? help" button is clicked; the shell
// owns the help box and opens it.
type OpenHelpMsg struct{}

var (
	barFill      = lipgloss.NewStyle().Background(theme.Chrome)
	tabActive    = lipgloss.NewStyle().Bold(true).Background(theme.Content)
	tabFocusedFG = lipgloss.Color("#FFE08A")
	tabIdleFG    = lipgloss.Color("#7FA6B0")
	closeIdleFG  = lipgloss.Color("#5F8791")
	closeHotFG   = lipgloss.Color("#E5A15B")
)

const closeGlyph = "×"

// Model is the bench: tab bar on top, the active tab's content in the middle
// and the footer at the bottom. All three are always drawn, which is what keeps
// the bench usable when the sidebar is collapsed.
type Model struct {
	tabs       []*Tab
	active     int // index into tabs; -1 when nothing is open
	scroll     int // the first tab shown in the strip when the tabs do not all fit
	rect       image.Rectangle
	notice     string     // shown in the footer over its usual text (see SetNotice)
	shortcuts  []Shortcut // what the empty bench lists
	focused    bool
	hoverClose int // the tab whose close button the pointer is over, or -1
	hoverTab   int // the tab the pointer is over, or -1
}

// New returns a bench showing tab (nil for the empty state).
func New(tab *Tab) Model {
	m := Model{active: -1, hoverClose: -1, hoverTab: -1}
	if tab != nil {
		m.tabs, m.active = []*Tab{tab}, 0
	}
	return m
}

// SetProtected makes every query editor ask before it runs something destructive.
func (m Model) SetProtected(on bool) {
	for _, t := range m.tabs {
		t.SetProtected(on)
	}
}

// SetShortcuts gives the keys the bench lists while nothing is open.
func (m *Model) SetShortcuts(s []Shortcut) { m.shortcuts = s }

// Init starts loading every open tab's data.
func (m Model) Init() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.tabs))
	for i, t := range m.tabs {
		cmds[i] = t.Init()
	}
	return tea.Batch(cmds...)
}

// Tab returns the active tab, or nil.
func (m Model) Tab() *Tab {
	if m.active < 0 || m.active >= len(m.tabs) {
		return nil
	}
	return m.tabs[m.active]
}

// SetFocused marks whether the bench has keyboard focus.
func (m *Model) SetFocused(f bool) {
	m.focused = f
	if t := m.Tab(); t != nil {
		t.setBenchFocus(f)
	}
}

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
		TableX:   m.rect.Min.X,
		TableTop: m.rect.Min.Y + 1,
		FooterX:  m.rect.Min.X + 1,
		FooterY:  m.rect.Max.Y - 1,
		FooterW:  max(m.rect.Dx()-2, 0),
	}
}

// SetRect gives the bench its screen rectangle and lays the parts out: a tab
// bar line on top, the footer line at the bottom, and the table between them,
// edge to edge (no margin).
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	g := m.Geometry()
	// Every tab is laid out, not just the active one, so switching needs no
	// second pass and a background tab keeps loading what its table would show.
	for _, t := range m.tabs {
		t.setArea(
			image.Rect(r.Min.X, r.Min.Y+1, r.Max.X, r.Max.Y-1),
			image.Rect(g.FooterX, g.FooterY, g.FooterX+g.FooterW, g.FooterY+1),
		)
	}
	m.reveal()
}

func (m Model) footer() Footer {
	w := m.Geometry().FooterW
	if m.Tab() == nil {
		return noticeFooter(w, m.notice)
	}
	m.Tab().notice = m.notice
	return m.Tab().Footer(w)
}

// SetNotice puts a message in the footer, over whatever it usually says, until it is
// set to "". The shell uses it for a question that waits for the next key.
func (m *Model) SetNotice(s string) { m.notice = s }

func (m Model) onHelpButton(x, y int) bool {
	f, g := m.footer(), m.Geometry()
	return f.HelpX0 >= 0 && y == g.FooterY && x >= g.FooterX+f.HelpX0 && x < g.FooterX+f.HelpX1
}

func (m Model) onViewerButton(x, y int) bool {
	f, g := m.footer(), m.Geometry()
	return m.Tab() != nil && f.ViewerX0 >= 0 && y == g.FooterY && x >= g.FooterX+f.ViewerX0 && x < g.FooterX+f.ViewerX1
}

func (m Model) onSchemaButton(x, y int) bool {
	f, g := m.footer(), m.Geometry()
	return m.Tab() != nil && f.SchemaX0 >= 0 && y == g.FooterY && x >= g.FooterX+f.SchemaX0 && x < g.FooterX+f.SchemaX1
}

// SchemaOpen reports whether the active tab shows its structure.
func (m Model) SchemaOpen() bool { return m.Tab() != nil && m.Tab().SchemaOpen() }

// HoverPane moves the keyboard to the part of the active tab the pointer is over: in
// a query tab the editor or the results, and with the JSON viewer open the table or
// the viewer. Anywhere else in the bench (tab bar, footer, the divider) it changes
// nothing, and it never interrupts typing in a box.
func (m *Model) HoverPane(x, y int) {
	t := m.Tab()
	if t == nil || t.schemaOpen || t.EditingBox() {
		return
	}
	p := image.Pt(x, y)
	if q := t.query; q != nil {
		switch {
		case p.In(q.editorR):
			q.setFocus(true)
			return
		case p.In(q.resultR) && q.shown:
			q.setFocus(false)
		}
	}
	if !t.ViewerOpen() || t.EditorFocused() {
		return
	}
	switch {
	case p.In(t.viewR):
		t.OpenViewer(true)
	case p.In(t.tableR):
		t.FocusTable()
	}
}

// FocusEditor puts the keyboard in the active tab's editor, if it is a query tab.
func (m *Model) FocusEditor() {
	if t := m.Tab(); t != nil {
		t.FocusEditor()
	}
}

// EditingBox reports whether a one-line box in the active tab (a filter, a search) is
// capturing keys.
func (m Model) EditingBox() bool { return m.Tab() != nil && m.Tab().EditingBox() }

// ResizeQuery resizes the panes of the active tab if it is a query tab (see
// Tab.ResizeQuery); it reports whether it did.
func (m *Model) ResizeQuery(d int, reset bool) bool {
	if t := m.Tab(); t != nil {
		return t.ResizeQuery(d, reset)
	}
	return false
}

// EditorCursorCell is where the active tab's editor wants the terminal cursor.
func (m Model) EditorCursorCell() (x, y int, bar, ok bool) {
	if t := m.Tab(); t != nil {
		return t.EditorCursorCell()
	}
	return 0, 0, false, false
}

// EditorInsert reports whether the active tab's editor has the keyboard and is typing
// (Insert mode).
func (m Model) EditorInsert() bool { return m.Tab() != nil && m.Tab().EditorInsert() }

// EditorFocused reports whether the active tab is a query tab whose editor has the
// keyboard.
func (m Model) EditorFocused() bool { return m.Tab() != nil && m.Tab().EditorFocused() }

// ActiveConn is the connection the active tab belongs to.
func (m Model) ActiveConn() (int, bool) {
	if t := m.Tab(); t != nil {
		return t.ConnIndex()
	}
	return 0, false
}

// Paste hands pasted text to whatever of the active tab is taking text: its query editor,
// the filter box under the table, or the JSON viewer's search box.
func (m *Model) Paste(msg tea.PasteMsg) tea.Cmd {
	if t := m.Tab(); t != nil {
		return t.paste(msg)
	}
	return nil
}

// ToggleSchema switches the active tab between its data and its structure.
func (m *Model) ToggleSchema() tea.Cmd {
	if t := m.Tab(); t != nil {
		return t.ToggleSchema()
	}
	return nil
}

// ViewerFocused reports whether the active tab's JSON viewer holds the keyboard.
func (m Model) ViewerFocused() bool { return m.Tab() != nil && m.Tab().ViewerFocused() }

// ViewerOpen reports whether the active tab's JSON viewer is open.
func (m Model) ViewerOpen() bool { return m.Tab() != nil && m.Tab().ViewerOpen() }

// FocusViewer gives the keyboard to the viewer, opening it if it is closed.
func (m *Model) FocusViewer() {
	if t := m.Tab(); t != nil {
		t.OpenViewer(true)
	}
}

// FocusTable gives the keyboard back to the table.
func (m *Model) FocusTable() {
	if t := m.Tab(); t != nil {
		t.FocusTable()
	}
}

// ToggleViewer opens or closes the active tab's JSON viewer.
func (m *Model) ToggleViewer() {
	if t := m.Tab(); t != nil {
		t.ToggleViewer()
		t.syncViewer()
	}
}

// ResizeViewer widens (or, if negative, narrows) the active tab's JSON viewer.
func (m *Model) ResizeViewer(d int) {
	if t := m.Tab(); t != nil {
		t.ResizeViewer(d)
	}
}

// ResetViewerWidth restores the active tab's viewer to its default width.
func (m *Model) ResetViewerWidth() {
	if t := m.Tab(); t != nil {
		t.ResetViewerWidth()
	}
}

// CloseViewer closes the active tab's JSON viewer, returning the keyboard to the table.
func (m *Model) CloseViewer() {
	if t := m.Tab(); t != nil {
		t.CloseViewer()
		t.syncViewer()
	}
}

// Update routes a message to the bench. The tab bar and the footer's help
// button are the bench's own; keys and the mouse go to the active tab; anything
// else (a page of data arriving) goes to every tab, since a background tab is
// still loading and each window ignores messages that are not its own.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.MouseMotionMsg:
		m.hoverClose = m.closeAt(ev.X, ev.Y)
		m.hoverTab = -1
		if i, onClose, ok := m.tabAt(ev.X, ev.Y); ok && !onClose { // over the ×, only it lights up
			m.hoverTab = i
		}
	case tea.MouseClickMsg:
		if m.clickTabBar(ev) {
			return m, nil
		}
		if ev.Button == tea.MouseLeft && m.onHelpButton(ev.X, ev.Y) {
			return m, func() tea.Msg { return OpenHelpMsg{} }
		}
		if ev.Button == tea.MouseLeft && m.onSchemaButton(ev.X, ev.Y) {
			return m, m.ToggleSchema()
		}
		if ev.Button == tea.MouseLeft && m.onViewerButton(ev.X, ev.Y) {
			m.ToggleViewer()
			return m, nil
		}
	case tea.MouseWheelMsg:
		if ev.Y == m.rect.Min.Y && m.rect.Dx() > 0 && ev.X >= m.rect.Min.X && ev.X < m.rect.Max.X {
			// Over the strip any wheel direction scrolls it: nothing else is there.
			if ev.Button == tea.MouseWheelUp || ev.Button == tea.MouseWheelLeft {
				m.scrollStrip(-1)
			} else {
				m.scrollStrip(1)
			}
			return m, nil
		}
	}
	if len(m.tabs) == 0 {
		return m, nil
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg, table.SortMsg, table.YankMsg, viewer.BlurMsg, viewer.CloseMsg, viewer.YankMsg:
		return m, m.Tab().Update(msg, m.focused)
	}
	cmds := make([]tea.Cmd, len(m.tabs))
	for i, t := range m.tabs {
		cmds[i] = t.Update(msg, m.focused && i == m.active)
	}
	return m, tea.Batch(cmds...)
}

// Prefetch asks the active tab's data for whatever is on screen. Call it after
// anything that can change what is visible (a resize, a layout change).
func (m Model) Prefetch() tea.Cmd {
	if m.Tab() == nil {
		return nil
	}
	return m.Tab().Prefetch()
}

// HelpGroups lists the bench's keys and mouse gestures for the help box.
func (m Model) HelpGroups() [][]key.Binding {
	if m.Tab() == nil {
		return nil
	}
	return m.Tab().HelpGroups()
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
		// The footer is a panel like the tab bar: its own colour, edge to edge.
		lines[h-1] = theme.Paint(" "+padTo(f.Text, w-1), w, 1, theme.Chrome)
	}
	return strings.Join(lines, "\n")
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
	case m.Tab() == nil && len(m.shortcuts) > 0:
		lines = shortcutList(m.shortcuts, w, h)
	case m.Tab() == nil:
		centre("Nothing open.", dim)
	case m.Tab().query != nil:
		lines = m.Tab().contentLines(w, h) // the editor is there before anything has loaded
	case !m.Tab().Ready():
		if err := m.Tab().win.Err(); err != nil {
			centre(ansi.Truncate("error: "+err.Error()+"  (r: retry)", max(w-2, 1), "…"), warn)
		} else {
			centre("loading…", dim)
		}
	default:
		lines = m.Tab().contentLines(w, h)
	}
	return lines
}

// EditorWantsKey reports whether the active query editor takes this key itself.
func (m Model) EditorWantsKey(msg tea.KeyPressMsg) bool {
	return m.Tab() != nil && m.Tab().EditorWantsKey(msg)
}

// ColumnNames are the columns of the data tabs open on a connection.
func (m Model) ColumnNames(conn int) []string {
	var out []string
	for _, t := range m.tabs {
		if i, ok := t.ConnIndex(); ok && i == conn {
			out = append(out, t.columnNames()...)
		}
	}
	return out
}

// SetCandidates gives the query editors of a connection their completion words.
func (m Model) SetCandidates(conn int, c []editor.Candidate) {
	for _, t := range m.tabs {
		if i, ok := t.ConnIndex(); ok && i == conn {
			t.SetCandidates(c)
		}
	}
}
