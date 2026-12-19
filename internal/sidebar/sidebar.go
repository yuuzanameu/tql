// Package sidebar is the panel beside the bench. Its Tables view lists what can
// be opened. A saved connection to a server is a tree: the connection is the
// root and the things it offers hang under it. A file opened for a quick look has
// exactly one thing to open, so it is a single entry with its row count, no tree.
// Saved connections come first, then the files. A click asks the shell to open.
//
// The tree is a flat list of visible rows (a connection, one of its objects, a
// loading or error line), which is what makes scrolling and hit-testing exact:
// row i is on screen line treeTop+i-offset, nothing else.
package sidebar

import (
	"context"
	"fmt"
	"image"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/theme"
)

// Screen lines of the sidebar: the title, the filter box, a spacer, then the tree.
const (
	titleY  = 0
	filterY = 1
	treeTop = 3

	wheelRows = 3
	minWidth  = 6 // below this the sidebar draws nothing useful
)

// OpenMsg asks the shell to open an object. It is sent when one is clicked or
// activated from the keyboard.
type OpenMsg struct {
	Conn   int
	Object connection.Object
}

// ObjectsMsg is the result of listing a connection's objects. The shell passes
// every message to the sidebar, which picks out its own.
//
// UID says which entry the listing was asked for. Connections can be added,
// replaced and removed while the app runs, which shifts indexes, so an answer
// that arrives for an entry that is gone (or now holds something else) is
// dropped. Zero means "do not check" (for callers that build the message by hand).
type ObjectsMsg struct {
	UID     int
	Conn    int
	Objects []connection.Object
	Err     error
}

type state int

const (
	loading state = iota
	ready
	failed
	// idle is a server that has not been asked for anything yet: it is listed
	// collapsed, and connects the first time it is expanded. Files are cheap and
	// local, so they load at once.
	idle
)

// nextUID gives every entry a unique identity for as long as the program runs.
var nextUID atomic.Int64

type entry struct {
	uid      int
	conn     connection.Connection
	oneOff   bool // a file: one flat entry instead of a tree
	state    state
	objects  []connection.Object
	err      error
	expanded bool
	folded   map[string]bool // groups (schemas) the user has collapsed
	// While a filter is applied everything starts opened so the matches show; these are
	// what the user collapses on top of that (they are forgotten when the filter goes).
	filtCollapsed bool
	filtFolded    map[string]bool
}

type rowKind int

const (
	rowConn  rowKind = iota
	rowFlat          // a one-off file: the entry itself is what opens
	rowGroup         // a heading inside a connection (a Postgres schema)
	rowObject
	rowLoading
	rowError
	rowEmpty
)

type row struct {
	kind rowKind
	conn int
	obj  int    // index into the entry's objects (rowObject only)
	grp  string // the group's name (rowGroup only)
}

// Model is the Tables view.
type Model struct {
	entries []*entry
	filter  string
	editing bool // the filter box has the keyboard

	focused bool
	rect    image.Rectangle
	cursor  int // the keyboard's row, an index into rows()
	offset  int // the first visible row
	hover   int // the row under the pointer, or -1

	open    bool // an object is open in the bench
	openCon int
	openObj string

	mounted map[Mount]bool // every object that has a tab, the active one included

	keys keymap.Map // what each key does

	mouseX, mouseY int
	hasMouse       bool
	dragging       bool
	grab           int
}

// New returns a sidebar listing the connections, all expanded and loading.
func New(conns []connection.Connection) Model {
	m := Model{hover: -1, keys: keymap.Default()}
	for _, c := range conns {
		m.entries = append(m.entries, newEntry(c))
	}
	return m
}

func newEntry(c connection.Connection) *entry {
	e := &entry{uid: int(nextUID.Add(1)), conn: c, oneOff: connection.OneOff(c), state: loading, expanded: true}
	if !e.oneOff {
		e.state, e.expanded = idle, false // no network traffic until the user opens it
	}
	return e
}

// wake starts listing entry i if it is a server nobody has connected to yet.
func (m Model) wake(i int) tea.Cmd {
	if e := m.entries[i]; e.state == idle {
		e.state = loading
		return m.list(i)
	}
	return nil
}

// SetKeymap changes what the sidebar's keys do.
func (m *Model) SetKeymap(km keymap.Map) { m.keys = km }

// UID is the identity of entry i (0 when there is none), so the shell can tell
// whether an answer is for the connection that is there now.
func (m Model) UID(i int) int {
	if i < 0 || i >= len(m.entries) {
		return 0
	}
	return m.entries[i].uid
}

// Objects are the objects listed so far for connection i (none before it connects).
func (m Model) Objects(i int) []connection.Object {
	if i < 0 || i >= len(m.entries) {
		return nil
	}
	return m.entries[i].objects
}

// Add lists a new connection after the others and starts loading its objects.
func (m *Model) Add(c connection.Connection) tea.Cmd {
	m.entries = append(m.entries, newEntry(c))
	return m.listIfFile(len(m.entries) - 1)
}

// Replace swaps the connection at i for an edited one (back to loading, and
// collapsed state forgotten) and lists it again. Answers for the old one are dropped.
func (m *Model) Replace(i int, c connection.Connection) tea.Cmd {
	if i < 0 || i >= len(m.entries) {
		return nil
	}
	m.entries[i] = newEntry(c)
	m.clamp()
	return m.listIfFile(i)
}

// Expand opens connection i, connecting to it if it never has (what a click or the
// right arrow on it does).
func (m *Model) Expand(i int) tea.Cmd {
	if i < 0 || i >= len(m.entries) {
		return nil
	}
	m.entries[i].expanded = true
	m.clamp()
	return m.wake(i)
}

// listIfFile lists a file at once; a server waits until it is expanded.
func (m Model) listIfFile(i int) tea.Cmd {
	if m.entries[i].oneOff {
		return m.list(i)
	}
	return nil
}

// Remove drops the connection at i; those after it move up one.
func (m *Model) Remove(i int) {
	if i < 0 || i >= len(m.entries) {
		return
	}
	m.entries = append(m.entries[:i:i], m.entries[i+1:]...)
	switch {
	case m.open && m.openCon == i:
		m.open = false
	case m.open && m.openCon > i:
		m.openCon--
	}
	m.mounted = nil // the shell sends the new marks right after
	m.hover = -1
	m.clamp()
}

// Init starts listing the files. Servers are left alone until they are expanded.
func (m Model) Init() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.entries))
	for i := range m.entries {
		cmds[i] = m.listIfFile(i)
	}
	return tea.Batch(cmds...)
}

func (m Model) list(i int) tea.Cmd {
	c, uid := m.entries[i].conn, m.entries[i].uid
	return func() tea.Msg {
		objs, err := c.Objects(context.Background())
		return ObjectsMsg{UID: uid, Conn: i, Objects: objs, Err: err}
	}
}

// SetRect places the sidebar on screen (it needs the origin to read the mouse).
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.clamp()
}

// SetFocused says whether the sidebar has the keyboard.
func (m *Model) SetFocused(f bool) {
	m.focused = f
	if !f {
		m.editing = false
	}
}

// Mount names an object that has a tab in the bench.
type Mount struct {
	Conn   int
	Object string
}

// SetMounted marks every object that has a tab; the active one is marked
// separately by SetOpen and drawn brightest.
func (m *Model) SetMounted(ms []Mount) {
	m.mounted = make(map[Mount]bool, len(ms))
	for _, x := range ms {
		m.mounted[x] = true
	}
}

// SetOpen marks which object is the active tab in the bench (ok false: none).
func (m *Model) SetOpen(conn int, object string, ok bool) {
	m.open, m.openCon, m.openObj = ok, conn, object
}

// Fail marks a connection as failed, for when opening one of its objects did not
// work. The error shows under the connection and a click on it retries.
func (m *Model) Fail(conn int, err error) {
	if conn < 0 || conn >= len(m.entries) {
		return
	}
	e := m.entries[conn]
	e.state, e.err, e.expanded = failed, err, true
}

// Editing reports whether the filter box is capturing keys, in which case the
// shell must not treat letters as commands.
func (m Model) Editing() bool { return m.editing }

// Filter is the text in the filter box.
func (m Model) Filter() string { return m.filter }

// RowCount is the number of rows currently listed.
func (m Model) RowCount() int { return len(m.rows()) }

// Cursor, Offset and Hover expose the view state (tests, mostly).
func (m Model) Cursor() int { return m.cursor }

func (m Model) Offset() int { return m.offset }
func (m Model) Hover() int  { return m.hover }

// ---- rows -----------------------------------------------------------------

// order is the order entries are listed in: saved connections first, then the
// one-off files, each group in the order it was given. Entries keep their own
// index, which is what the shell knows them by.
func (m Model) order() []int {
	out := make([]int, 0, len(m.entries))
	for i, e := range m.entries {
		if !e.oneOff {
			out = append(out, i)
		}
	}
	for i, e := range m.entries {
		if e.oneOff {
			out = append(out, i)
		}
	}
	return out
}

// rows is the visible list. With a filter, an entry shows when its name or any of
// its objects matches, a tree lists only the matching objects (all of them if the
// connection's own name matched), and every tree is expanded.
func (m Model) rows() []row {
	q := strings.ToLower(strings.TrimSpace(m.filter))
	var out []row
	for _, i := range m.order() {
		e := m.entries[i]
		nameMatch := q == "" || strings.Contains(strings.ToLower(heading(e.conn)), q)

		if e.oneOff {
			if q != "" && !nameMatch {
				continue
			}
			out = append(out, row{kind: rowFlat, conn: i})
			if e.state == failed {
				out = append(out, row{kind: rowError, conn: i})
			}
			continue
		}

		var matching []int
		if e.state == ready {
			for j, o := range e.objects {
				if q == "" || nameMatch || strings.Contains(strings.ToLower(o.Name), q) {
					matching = append(matching, j)
				}
			}
		}
		if q != "" && !nameMatch && len(matching) == 0 {
			continue
		}
		out = append(out, row{kind: rowConn, conn: i})
		if !m.shows(e) {
			continue
		}
		switch {
		case e.state == idle:
			// nothing to show until it connects
		case e.state == loading:
			out = append(out, row{kind: rowLoading, conn: i})
		case e.state == failed:
			out = append(out, row{kind: rowError, conn: i})
		case len(e.objects) == 0:
			out = append(out, row{kind: rowEmpty, conn: i})
		default:
			// Objects arrive grouped (a connection lists a schema's tables together).
			last, hidden := "", false
			for _, j := range matching {
				g := e.objects[j].Group
				if g != last {
					last, hidden = g, false
					if g != "" {
						out = append(out, row{kind: rowGroup, conn: i, grp: g})
						hidden = m.groupFolded(e, g)
					}
				}
				if !hidden {
					out = append(out, row{kind: rowObject, conn: i, obj: j})
				}
			}
		}
	}
	return out
}

// treeH is how many tree rows fit.
func (m Model) treeH() int { return max(m.rect.Dy()-treeTop, 0) }

// hasBar reports whether the rows overflow, which brings a scrollbar.
func (m Model) hasBar(rows int) bool { return rows > m.treeH() && m.treeH() > 0 }

func (m *Model) clamp() {
	n := len(m.rows())
	m.cursor = min(max(m.cursor, 0), max(n-1, 0))
	m.offset = min(max(m.offset, 0), max(n-m.treeH(), 0))
}

func (m *Model) reveal() {
	h := m.treeH()
	switch {
	case h <= 0:
	case m.cursor < m.offset:
		m.offset = m.cursor
	case m.cursor >= m.offset+h:
		m.offset = m.cursor - h + 1
	}
	m.clamp()
}

// rowAt maps a screen position to a row index, or -1.
func (m Model) rowAt(x, y int) int {
	ty := y - m.rect.Min.Y - treeTop
	if x < m.rect.Min.X || x >= m.rect.Max.X || ty < 0 || ty >= m.treeH() {
		return -1
	}
	i := m.offset + ty
	if i >= len(m.rows()) {
		return -1
	}
	return i
}

func (m *Model) refreshHover() {
	m.hover = -1
	if m.hasMouse && !m.dragging {
		m.hover = m.rowAt(m.mouseX, m.mouseY)
	}
}

// ---- scrollbar -------------------------------------------------------------

// thumb is the scrollbar thumb's start and length in the track of treeH cells.
func (m Model) thumb(total int) (start, length int) {
	h := m.treeH()
	if total <= h || h <= 0 {
		return 0, h
	}
	length = min(max(h*h/total, 1), h)
	span := total - h
	start = (m.offset*(h-length) + span/2) / span
	return min(max(start, 0), h-length), length
}

func (m *Model) dragTo(pos, total int) {
	h := m.treeH()
	_, length := m.thumb(total)
	room := h - length
	if room <= 0 || total <= h {
		return
	}
	start := min(max(pos-m.grab, 0), room)
	m.offset = (start*(total-h) + room/2) / room
	m.clamp()
}

// onBar reports whether a screen position is on the scrollbar's track.
func (m Model) onBar(x, y, total int) (pos int, ok bool) {
	ty := y - m.rect.Min.Y - treeTop
	if !m.hasBar(total) || x != m.rect.Max.X-1 || ty < 0 || ty >= m.treeH() {
		return 0, false
	}
	return ty, true
}

// ---- update ----------------------------------------------------------------

// Update handles the sidebar's messages: its own results, the mouse (in screen
// coordinates, so the shell passes events on whole) and, when the shell routes
// them here, keys.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case ObjectsMsg:
		if msg.Conn < 0 || msg.Conn >= len(m.entries) {
			return m, nil
		}
		e := m.entries[msg.Conn]
		if msg.UID != 0 && msg.UID != e.uid {
			return m, nil // an answer for a connection that has since changed
		}
		if msg.Err != nil {
			e.state, e.err, e.objects = failed, msg.Err, nil
		} else {
			e.state, e.err, e.objects = ready, nil, msg.Objects
		}
		m.clamp()
		return m, nil

	case tea.KeyPressMsg:
		return m.key(msg)

	case tea.MouseMotionMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		if m.dragging {
			if msg.Button != tea.MouseLeft {
				m.dragging = false
			} else {
				m.dragTo(msg.Y-m.rect.Min.Y-treeTop, len(m.rows()))
			}
		}
		m.refreshHover()
		return m, nil

	case tea.MouseReleaseMsg:
		m.dragging = false
		return m, nil

	case tea.MouseWheelMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		if msg.X >= m.rect.Min.X && msg.X < m.rect.Max.X && msg.Y >= m.rect.Min.Y && msg.Y < m.rect.Max.Y {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.offset -= wheelRows
			case tea.MouseWheelDown:
				m.offset += wheelRows
			}
			m.clamp()
		}
		m.refreshHover()
		return m, nil

	case tea.MouseClickMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		return m.click(msg)
	}
	return m, nil
}

func (m Model) click(msg tea.MouseClickMsg) (Model, tea.Cmd) {
	rows := m.rows()
	switch {
	case msg.Y-m.rect.Min.Y == filterY && msg.X >= m.rect.Min.X && msg.X < m.rect.Max.X:
		m.editing = true
		return m, nil
	}
	if pos, ok := m.onBar(msg.X, msg.Y, len(rows)); ok {
		start, length := m.thumb(len(rows))
		m.grab = pos - start
		if m.grab < 0 || m.grab >= length { // the bare track: centre the thumb on the pointer
			m.grab = length / 2
		}
		m.dragging = true
		m.dragTo(pos, len(rows))
		m.refreshHover()
		return m, nil
	}
	m.editing = false
	i := m.rowAt(msg.X, msg.Y)
	if i < 0 {
		return m, nil
	}
	m.cursor = i
	return m.activate(i)
}

// activate does what a click or enter on row i means: expand or collapse a
// filtering reports whether a filter is applied.
func (m Model) filtering() bool { return strings.TrimSpace(m.filter) != "" }

// shows reports whether an entry shows its objects: its own state, or while a filter is
// applied the filter's (open unless the user collapsed it there).
func (m Model) shows(e *entry) bool {
	if m.filtering() {
		return !e.filtCollapsed
	}
	return e.expanded
}

// groupFolded is the same for a schema heading.
func (m Model) groupFolded(e *entry, g string) bool {
	if m.filtering() {
		return e.filtFolded[g]
	}
	return e.folded[g]
}

// forgetFilterState drops what was collapsed while filtering, when the filter is gone.
func (m Model) forgetFilterState() {
	if m.filtering() {
		return
	}
	for _, e := range m.entries {
		e.filtCollapsed, e.filtFolded = false, nil
	}
}

// connection, open an object, retry a failed listing.
func (m Model) activate(i int) (Model, tea.Cmd) {
	rows := m.rows()
	if i < 0 || i >= len(rows) {
		return m, nil
	}
	r := rows[i]
	e := m.entries[r.conn]
	switch r.kind {
	case rowConn:
		if m.filtering() { // opening and closing works on what the filter shows
			e.filtCollapsed = !e.filtCollapsed
			m.clamp()
			return m, nil // and never connects: filtering does not
		}
		e.expanded = !e.expanded
		m.clamp()
		if e.expanded {
			return m, m.wake(r.conn) // the first expansion is what connects
		}
	case rowGroup:
		if m.filtering() {
			if e.filtFolded == nil {
				e.filtFolded = map[string]bool{}
			}
			e.filtFolded[r.grp] = !e.filtFolded[r.grp]
			m.clamp()
			break
		}
		if e.folded == nil {
			e.folded = map[string]bool{}
		}
		e.folded[r.grp] = !e.folded[r.grp]
		m.clamp()
	case rowFlat:
		switch {
		case e.state == failed: // clicking a file that failed tries it again
			e.state = loading
			return m, m.list(r.conn)
		case e.state == ready && len(e.objects) > 0:
			o := e.objects[0]
			return m, func() tea.Msg { return OpenMsg{Conn: r.conn, Object: o} }
		}
	case rowObject:
		o := e.objects[r.obj]
		return m, func() tea.Msg { return OpenMsg{Conn: r.conn, Object: o} }
	case rowError:
		e.state = loading
		return m, m.list(r.conn)
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.editing {
		return m.editKey(msg), nil
	}
	rows := m.rows()
	move := func(to int) { m.cursor = to; m.reveal() }
	is := func(id string) bool { return m.keys.Is(id, msg) }
	switch {
	case is(keymap.SidebarDown):
		move(m.cursor + 1)
	case is(keymap.SidebarUp):
		move(m.cursor - 1)
	case is(keymap.SidebarTop):
		move(0)
	case is(keymap.SidebarBottom):
		move(len(rows) - 1)
	case is(keymap.SidebarPageDown):
		move(m.cursor + max(m.treeH()-1, 1))
	case is(keymap.SidebarPageUp):
		move(m.cursor - max(m.treeH()-1, 1))
	case is(keymap.SidebarOpen):
		return m.activate(m.cursor)
	case is(keymap.SidebarExpand):
		if m.cursor < len(rows) {
			switch r := rows[m.cursor]; r.kind {
			case rowConn:
				if !m.shows(m.entries[r.conn]) {
					return m.activate(m.cursor)
				}
				move(m.cursor + 1) // already open: step into it
			case rowGroup:
				if m.groupFolded(m.entries[r.conn], r.grp) {
					return m.activate(m.cursor)
				}
				move(m.cursor + 1)
			case rowError:
				return m.activate(m.cursor) // retrying is not opening anything
				// An object or a file is opened with enter (or a click) only: expanding
				// with the arrow keys must never leave a trail of tabs.
			}
		}
	case is(keymap.SidebarCollapse):
		if m.cursor < len(rows) {
			r := rows[m.cursor]
			switch {
			case r.kind == rowConn:
				if m.shows(m.entries[r.conn]) {
					return m.activate(m.cursor)
				}
			case r.kind == rowGroup && !m.groupFolded(m.entries[r.conn], r.grp):
				return m.activate(m.cursor) // fold the group
			default: // from a child, back up to its group, or its connection
				for i := m.cursor - 1; i >= 0; i-- {
					if rows[i].conn != r.conn {
						break
					}
					if rows[i].kind == rowConn || (r.kind == rowObject && rows[i].kind == rowGroup) {
						move(i)
						break
					}
				}
			}
		}
	case is(keymap.SidebarRetry): // retry a failed connection
		if m.cursor < len(rows) {
			if r := rows[m.cursor]; m.entries[r.conn].state == failed {
				m.entries[r.conn].state = loading
				return m, m.list(r.conn)
			}
		}
	case is(keymap.SidebarFilter):
		m.editing = true
	case msg.String() == "esc":
		if m.filter != "" {
			m.filter = ""
			m.forgetFilterState()
			m.clamp()
		}
	}
	m.clamp()
	return m, nil
}

// editKey edits the filter. Printable keys append, so letters that are commands
// elsewhere (q, r, ?) are just letters here.
func (m Model) editKey(msg tea.KeyPressMsg) Model {
	switch msg.String() {
	case "enter":
		m.editing = false
	case "esc":
		m.filter, m.editing = "", false
	case "down", "up", "tab":
		m.editing = false
	case "backspace":
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
		}
	// ctrl+backspace reaches us as "ctrl+backspace" from terminals that report
	// modified keys and as "ctrl+h" (the old ^H) from those that do not; plain
	// backspace is always "backspace", so it is never mistaken for these.
	case "ctrl+backspace", "ctrl+h", "ctrl+w", "alt+backspace":
		m.filter = deleteWord(m.filter)
	case "ctrl+u":
		m.filter = ""
	default:
		if t := msg.Text; t != "" && len(m.filter) < 64 {
			m.filter += t
		}
	}
	m.forgetFilterState()
	m.cursor, m.offset = 0, 0
	m.clamp()
	return m
}

// Paste puts pasted text into the filter box, if it has the keyboard.
func (m Model) Paste(text string) Model {
	if !m.editing {
		return m
	}
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	if room := 64 - len(m.filter); room > 0 {
		if len(text) > room {
			text = text[:room]
		}
		m.filter += text
	}
	m.cursor, m.offset = 0, 0
	m.clamp()
	return m
}

// deleteWord removes the last word of s (and any spaces after it), the way
// ctrl+backspace does in an editor.
func deleteWord(s string) string {
	r := []rune(s)
	end := len(r)
	for end > 0 && r[end-1] == ' ' {
		end--
	}
	for end > 0 && r[end-1] != ' ' {
		end--
	}
	return string(r[:end])
}

// ---- view ------------------------------------------------------------------

var (
	bg        = lipgloss.NewStyle().Inline(true).Background(theme.Chrome)
	titleOn   = bg.Bold(true).Foreground(lipgloss.Color("#FFD479"))
	titleOff  = bg.Bold(true).Foreground(lipgloss.Color("#93A1A1"))
	textStyle = bg.Foreground(lipgloss.Color("#B7C4C4"))
	dimStyle  = bg.Foreground(lipgloss.Color("#657B83"))
	connStyle = bg.Bold(true).Foreground(lipgloss.Color("#CBD5D3"))
	warnStyle = bg.Foreground(lipgloss.Color("#E5A15B"))
	accent    = lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#FFB454")).Background(lipgloss.Color(theme.HexHighlight))
	boxIdle   = lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#657B83")).Background(theme.Header)
	boxText   = lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#D7E3E6")).Background(theme.Header)
	boxOn     = lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color("#EEE8D5")).Background(lipgloss.Color(theme.HexHighlight))
	barTrack  = lipgloss.NewStyle().Inline(true).Background(theme.Header)
	barThumb  = lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#355A5F"))
)

// commas formats 1234567 as "1,234,567".
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func spaces(n int) string { return strings.Repeat(" ", max(n, 0)) }

// View renders the Tables view: exactly Dx cells wide and Dy lines tall.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	blank := bg.Render(spaces(w))
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}
	if w < minWidth {
		return strings.Join(lines, "\n")
	}

	title := titleOff
	if m.focused {
		title = titleOn
	}
	t := ansi.Truncate(" Tables", w, "…")
	lines[titleY] = title.Render(t) + bg.Render(spaces(w-ansi.StringWidth(t)))
	if h > filterY {
		lines[filterY] = m.filterBox(w)
	}

	rows := m.rows()
	bar := m.hasBar(len(rows))
	cw := w
	if bar {
		cw = w - 1
	}
	var start, length int
	if bar {
		start, length = m.thumb(len(rows))
	}
	for ty := 0; ty < m.treeH(); ty++ {
		line := blank
		if i := m.offset + ty; i < len(rows) {
			line = m.renderRow(rows[i], i, cw)
		} else {
			line = bg.Render(spaces(cw))
		}
		if bar {
			if ty >= start && ty < start+length {
				line += barThumb.Render(" ")
			} else {
				line += barTrack.Render(" ")
			}
		}
		lines[treeTop+ty] = line
	}
	return strings.Join(lines, "\n")
}

// caretEnd stands for the cursor while the text is fitted to the box.
const caretEnd = "▏"

func (m Model) filterBox(w int) string {
	inner := max(w-2, 1)
	var text string
	var style lipgloss.Style
	switch {
	case m.editing:
		text, style = "/ "+m.filter+caretEnd, boxOn
	case m.filter != "":
		text, style = "/ "+m.filter, boxText
	default:
		text, style = "/ filter", boxIdle
	}
	// Keep the end of what is being typed in view.
	for ansi.StringWidth(text) > inner && len([]rune(text)) > 2 {
		text = "/ …" + string([]rune(text)[4:])
	}
	text = ansi.Truncate(text, inner, "…")
	if m.editing {
		text = strings.Replace(text, caretEnd, theme.Caret(""), 1)
	}
	return bg.Render(" ") + style.Render(text+spaces(inner-ansi.StringWidth(text))) + bg.Render(spaces(w-1-inner))
}

// renderRow draws one tree row, exactly cw cells wide.
func (m Model) renderRow(r row, idx, cw int) string {
	e := m.entries[r.conn]

	isOpen := false
	switch r.kind {
	case rowObject:
		isOpen = m.open && m.openCon == r.conn && m.openObj == e.objects[r.obj].Name
	case rowFlat:
		isOpen = m.open && m.openCon == r.conn && len(e.objects) > 0 && m.openObj == e.objects[0].Name
	}
	isMounted := false
	switch r.kind {
	case rowObject:
		isMounted = m.mounted[Mount{r.conn, e.objects[r.obj].Name}]
	case rowFlat:
		isMounted = len(e.objects) > 0 && m.mounted[Mount{r.conn, e.objects[0].Name}]
	}
	hot := (idx == m.hover) || (m.focused && !m.editing && idx == m.cursor)
	rowBG := theme.Chrome
	switch {
	case isOpen:
		rowBG = lipgloss.Color(theme.HexHighlight)
	case hot:
		rowBG = lipgloss.Color(theme.HexHighlight)
	}
	on := func(s lipgloss.Style) lipgloss.Style { return s.Background(rowBG) }

	left, leftStyle := "", on(textStyle)
	right, rightStyle := "", on(dimStyle)
	lead := "  "
	switch r.kind {
	case rowConn:
		chev := "▸"
		if e.state != idle && m.shows(e) {
			chev = "▾"
		}
		left, leftStyle = chev+" "+heading(e.conn), on(connStyle)
		switch e.state {
		case loading:
			right = "…"
		case failed:
			right, rightStyle = "!", on(warnStyle)
		}
		lead = " "
	case rowFlat:
		// A file: its name where a connection's name would be (past the room a
		// chevron takes, so the names line up), and its row count.
		left = heading(e.conn)
		if isOpen {
			leftStyle = on(textStyle).Bold(true).Foreground(lipgloss.Color("#EEE8D5"))
		} else if isMounted {
			leftStyle = on(textStyle).Foreground(lipgloss.Color("#B5C0C0")) // has a tab, not the active one
		}
		switch e.state {
		case loading:
			right = "…"
		case failed:
			right, rightStyle = "!", on(warnStyle)
		default:
			if len(e.objects) > 0 && e.objects[0].Count >= 0 {
				right = commas(e.objects[0].Count)
			}
		}
		lead = "   "
	case rowGroup:
		chev := "▸"
		if !m.groupFolded(e, r.grp) {
			chev = "▾"
		}
		left, leftStyle, lead = chev+" "+r.grp, on(textStyle).Bold(true), "   "
	case rowObject:
		o := e.objects[r.obj]
		left = o.Display()
		if isOpen {
			leftStyle = on(textStyle).Bold(true).Foreground(lipgloss.Color("#EEE8D5"))
		} else if isMounted {
			leftStyle = on(textStyle).Foreground(lipgloss.Color("#B5C0C0")) // has a tab, not the active one
		}
		if o.Count >= 0 {
			right = commas(o.Count)
		}
		lead = "    " // nested one cell under its connection
		if o.Group != "" {
			lead = "      " // and one more under its group
		}
	case rowLoading:
		left, leftStyle, lead = "loading…", on(dimStyle), "    "
	case rowError:
		left, leftStyle, lead = "! "+e.err.Error(), on(warnStyle), "    "
	case rowEmpty:
		left, leftStyle, lead = "(nothing to open)", on(dimStyle), "    "
	}

	// [lead][left ...][gap][right][pad]. When the row is too narrow for both the
	// name and the count, the count goes.
	lw := ansi.StringWidth(lead)
	rw := ansi.StringWidth(right)
	if rw > 0 && cw < lw+2+rw+1 {
		right, rw = "", 0
	}
	avail := cw - lw - 1 // one cell of padding at the right
	if rw > 0 {
		avail -= rw + 1
	}
	left = ansi.Truncate(left, max(avail, 0), "…")
	gap := max(cw-lw-ansi.StringWidth(left)-rw-1, 0)
	bar := " "
	barStyle := on(bg)
	if isOpen {
		bar, barStyle = "▎", accent
	}
	line := ""
	if lw > 0 {
		line = barStyle.Render(bar) + on(bg).Render(spaces(lw-1))
	}
	line += leftStyle.Render(left) + on(bg).Render(spaces(gap))
	if rw > 0 {
		line += rightStyle.Render(right)
	}
	// The last cell is never highlighted: the selection stops short of the panel's
	// edge (as Beekeeper's does), so no coloured cell meets the divider.
	line += bg.Render(" ")
	// Whatever happened above, a row is exactly cw cells.
	switch w := ansi.StringWidth(line); {
	case w > cw:
		line = ansi.Truncate(line, cw, "")
	case w < cw:
		line += on(bg).Render(spaces(cw - w))
	}
	return line
}

// heading is what a connection's row is called: for a server with several
// databases, the one that is open, since the connection is named elsewhere.
func heading(c connection.Connection) string {
	if d, ok := c.(connection.Databases); ok {
		return d.Database()
	}
	return c.Name()
}
