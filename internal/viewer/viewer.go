// Package viewer is the JSON viewer: a read-only, foldable view of one JSON
// document (the active row of a table), in the manner of fx. It owns the cursor,
// the scrolling and the drawing; the document itself is a jsontree.Tree.
//
// What it does: move over every line with the arrow keys; fold and unfold with
// left and right (shift for everything beneath); search keys and values with /;
// copy a value, a path or a key with y; and long strings wrap onto further lines
// instead of being cut off.
package viewer

import (
	"image"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/jsontree"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/textedit"
	"github.com/yuuzanameu/tql/internal/theme"
)

// CloseMsg is sent when the × in the viewer's header is clicked.
type CloseMsg struct{}

// BlurMsg is sent when esc is pressed in the viewer: the keyboard goes back to
// the table.
type BlurMsg struct{}

// YankMsg asks the shell to put Text on the clipboard; What names it ("value",
// "path", "key", "key and value") for the message in the footer.
type YankMsg struct{ Text, What string }

const (
	wheelLines = 3
	// smallDoc is the size up to which a document opens fully unfolded; a bigger
	// one opens folded below the first two levels, so a huge value does not swamp
	// the screen.
	smallDoc  = 400
	openDepth = 2
	closeZone = 3 // the × and the cell either side
	minWrap   = 8 // narrowest a wrapped value's continuation lines may get
)

var (
	bgPane   = lipgloss.Color(theme.HexContent)
	bgCursor = lipgloss.Color(theme.HexHighlight)
	bgIdle   = lipgloss.Color(theme.HexHover)

	keyFG    = lipgloss.Color("#5FA8D3")
	stringFG = lipgloss.Color("#A3BE8C")
	numberFG = lipgloss.Color("#E5A15B")
	boolFG   = lipgloss.Color("#C792EA")
	nullFG   = lipgloss.Color("#657B83")
	punctFG  = lipgloss.Color("#93A1A1")
	dimFG    = lipgloss.Color("#4F7480")
	matchFG  = lipgloss.Color("#FFC857")

	headerBase = lipgloss.NewStyle().Background(theme.Chrome)
	trackSty   = lipgloss.NewStyle().Background(lipgloss.Color(theme.HexChrome))
	thumbSty   = lipgloss.NewStyle().Background(lipgloss.Color("#2F6F7E"))
	thumbDrag  = lipgloss.NewStyle().Background(lipgloss.Color("#4F93A3"))
	barSty     = lipgloss.NewStyle().Background(theme.Chrome)
)

// layoutCache is the first display line of each showing line, which differs from
// the line's position once long strings wrap. It is shared by every copy of the
// model (which is passed by value) and worked out again when the document's
// showing lines or the width change.
type layoutCache struct {
	tree   *jsontree.Tree // the document it was worked out for: versions alone repeat from tree to tree
	ver, w int
	ok     bool
	start  []int32 // len = showing lines + 1; the last entry is the total
}

// Model is the viewer.
type Model struct {
	tree    *jsontree.Tree
	title   string
	message string // shown instead of a document ("loading…", "no row")

	rect    image.Rectangle
	focused bool

	cur        int // the cursor's line in the tree
	top        int // the first display line shown
	hover      int
	hoverClose bool

	dragging bool
	grab     int

	lay    *layoutCache
	noWrap bool // long strings are cut with … on one line instead of wrapping

	// Search.
	searching bool // the search box has the keyboard
	in        textedit.Input
	query     string // the search in force
	matches   []int  // the lines that match it, in document order
	origin    int    // where the cursor was when / was pressed

	yankPending bool // the copy key was pressed: waiting for what to copy

	keys keymap.Map // what each key does
}

// New returns an empty viewer.
func New() Model {
	return Model{hover: -1, message: "no row", lay: &layoutCache{}, keys: keymap.Default()}
}

// SetKeymap changes what the viewer's keys do.
func (m *Model) SetKeymap(km keymap.Map) { m.keys = km }

// SetRect places the viewer on screen.
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.clamp()
}

// SetFocused marks whether the viewer has the keyboard.
func (m *Model) SetFocused(f bool) {
	m.focused = f
	if !f {
		m.searching, m.yankPending = false, false
	}
}

// Wrapped reports whether long strings wrap (the default) rather than being cut.
func (m Model) Wrapped() bool { return !m.noWrap }

// Focused reports whether it does.
func (m Model) Focused() bool { return m.focused }

// Editing reports whether the search box is capturing keys, in which case the
// shell must not treat letters as commands.
func (m Model) Editing() bool { return m.searching }

// SetTitle sets the header text.
func (m *Model) SetTitle(s string) { m.title = s }

// SetMessage shows a message instead of a document.
func (m *Model) SetMessage(s string) {
	m.tree, m.message = nil, s
	m.top, m.cur = 0, 0
	m.matches = nil
	m.searching, m.yankPending = false, false
}

// HasDoc reports whether a document is showing.
func (m Model) HasDoc() bool { return m.tree != nil }

// SetDoc shows a document. A big one opens folded below its first levels. If
// restore is given, the cursor goes to the same place in the new document (or the
// nearest place that exists), so stepping through rows keeps looking at the same
// column. A search in force carries over to the new document.
func (m *Model) SetDoc(t *jsontree.Tree, restore []jsontree.Part) {
	if t.Len() > smallDoc {
		t.CollapseFrom(openDepth)
	}
	m.tree, m.message = t, ""
	m.cur = 0
	if restore != nil {
		m.cur = t.Find(restore)
		t.Reveal(m.cur)
	}
	m.matches = t.Search(m.query)
	m.snap()
	m.top = 0
	m.reveal()
}

// Path is the cursor's place in the document, to hand to SetDoc for the next one.
func (m Model) Path() []jsontree.Part {
	if m.tree == nil {
		return nil
	}
	return m.tree.Path(m.cur)
}

// Cursor is the line the cursor is on (tests).
func (m Model) Cursor() int { return m.cur }

// Tree is the document (tests).
func (m Model) Tree() *jsontree.Tree { return m.tree }

// Query is the search in force ("" for none).
func (m Model) Query() string { return m.query }

// Matches is how many lines match the search.
func (m Model) Matches() int { return len(m.matches) }

// ---- geometry ----------------------------------------------------------------

// barShown reports whether the line at the bottom (search or the yank prompt) is
// drawn.
func (m Model) barShown() bool { return m.searching || m.query != "" || m.yankPending }

func (m Model) bodyH() int { return max(m.rect.Dy()-1-b2i(m.barShown()), 0) }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// layout returns the first display line of each showing line for a pane of the
// given width.
func (m Model) layout(w int) []int32 {
	c := m.lay
	if c == nil {
		c = &layoutCache{}
	}
	if m.tree == nil {
		return []int32{0}
	}
	if c.ok && c.tree == m.tree && c.ver == m.tree.Version() && c.w == w {
		return c.start
	}
	n := m.tree.Visible()
	start := make([]int32, n+1)
	for p := 0; p < n; p++ {
		start[p+1] = start[p] + int32(m.height(m.tree.Node(m.tree.At(p)), w))
	}
	c.tree, c.ver, c.w, c.ok, c.start = m.tree, m.tree.Version(), w, true, start
	return start
}

// lines returns the layout for the pane as it is drawn: when the document is taller
// than the pane a scrollbar takes a column, which can only make lines wrap more.
func (m Model) lines() (start []int32, w int, bar bool) {
	w = m.rect.Dx()
	start = m.layout(w)
	if int(start[len(start)-1]) > m.bodyH() && m.rect.Dx() > 4 {
		w--
		return m.layout(w), w, true
	}
	return start, w, false
}

func (m Model) total() int {
	start, _, _ := m.lines()
	return int(start[len(start)-1])
}

func (m Model) hasBar() bool { _, _, bar := m.lines(); return bar }

func (m Model) bodyW() int { _, w, _ := m.lines(); return w }

// snap keeps the cursor on a line that is showing: when a fold hides it, it
// moves to the container that is folded over it.
func (m *Model) snap() {
	if m.tree == nil {
		return
	}
	m.cur = m.tree.At(m.tree.PosOf(m.cur))
}

func (m Model) pos() int {
	if m.tree == nil {
		return 0
	}
	return m.tree.PosOf(m.cur)
}

func (m *Model) clamp() {
	m.top = min(max(m.top, 0), max(m.total()-m.bodyH(), 0))
}

// reveal scrolls the least that shows the start of the cursor's line.
func (m *Model) reveal() {
	h := m.bodyH()
	if h <= 0 || m.tree == nil {
		return
	}
	start, _, _ := m.lines()
	p := m.pos()
	first, height := int(start[p]), int(start[p+1]-start[p])
	switch {
	case first < m.top:
		m.top = first
	case first+min(height, h) > m.top+h:
		m.top = first + min(height, h) - h
	}
	m.clamp()
}

// move puts the cursor on visible position p.
func (m *Model) move(p int) {
	if m.tree == nil || p < 0 || p >= m.tree.Visible() {
		return
	}
	m.cur = m.tree.At(p)
	m.reveal()
}

// posAtLine is the showing line that owns display line l, and l's offset in it.
func (m Model) posAtLine(l int) (pos, offset int) {
	start, _, _ := m.lines()
	pos = sort.Search(len(start)-1, func(p int) bool { return int(start[p+1]) > l })
	if pos >= len(start)-1 {
		return -1, 0
	}
	return pos, l - int(start[pos])
}

// ---- keys ----------------------------------------------------------------------

// Update handles keys (while focused) and the mouse.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		return m.key(ev)
	case tea.MouseMotionMsg:
		m.hoverClose = m.onClose(ev.X, ev.Y)
		if m.dragging {
			if ev.Button != tea.MouseLeft {
				m.dragging = false
			} else {
				m.dragTo(ev.Y - m.rect.Min.Y - 1)
			}
		}
	case tea.MouseReleaseMsg:
		m.dragging = false
	case tea.MouseWheelMsg:
		if image.Pt(ev.X, ev.Y).In(m.rect) {
			switch ev.Button {
			case tea.MouseWheelUp:
				m.top -= wheelLines
			case tea.MouseWheelDown:
				m.top += wheelLines
			}
			m.clamp()
		}
	case tea.MouseClickMsg:
		if ev.Button == tea.MouseLeft {
			return m.click(ev)
		}
	}
	return m, nil
}

func (m Model) key(ev tea.KeyPressMsg) (Model, tea.Cmd) {
	// Ctrl is often held by habit while arrowing: ctrl+arrow is just the arrow.
	if ev.Mod&tea.ModCtrl != 0 && ev.Mod&(tea.ModShift|tea.ModAlt) == 0 {
		switch ev.Code {
		case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight:
			ev.Mod &^= tea.ModCtrl
		}
	}
	if m.searching {
		return m.editSearch(ev), nil
	}
	if m.yankPending {
		return m.finishYank(ev)
	}
	blur := func() tea.Msg { return BlurMsg{} }
	if m.tree == nil {
		if ev.String() == "esc" {
			return m, blur
		}
		return m, nil
	}
	t := m.tree
	p := m.pos()
	n := t.Node(m.cur)
	is := func(id string) bool { return m.keys.Is(id, ev) }
	switch {
	case ev.String() == "esc":
		if m.query != "" { // the first esc takes the search away; the next leaves
			m.query, m.matches = "", nil
			m.clamp()
			return m, nil
		}
		return m, blur
	case is(keymap.ViewerSearch):
		m.searching, m.origin = true, m.cur
		m.in.Set("") // a new search starts empty, as in vim; the next-match keys reuse the last one
		m.clamp()
	case is(keymap.ViewerNextMatch):
		m.stepMatch(1)
	case is(keymap.ViewerPrevMatch):
		m.stepMatch(-1)
	case is(keymap.ViewerToggleWrap):
		m.noWrap = !m.noWrap
		m.lay.ok = false
		m.clamp()
		m.reveal()
	case is(keymap.ViewerYank):
		m.yankPending = true
		m.clamp()
	case is(keymap.ViewerDown):
		if q := t.NextStop(p); q >= 0 {
			m.move(q)
		}
	case is(keymap.ViewerUp):
		if q := t.PrevStop(p); q >= 0 {
			m.move(q)
		}
	case is(keymap.ViewerTop):
		m.move(0)
	case is(keymap.ViewerBottom):
		m.move(t.Visible() - 1) // the root's closing bracket
	case is(keymap.ViewerPageDown):
		m.stepBy(max(m.bodyH()/2, 1))
	case is(keymap.ViewerPageUp):
		m.stepBy(-max(m.bodyH()/2, 1))
	case is(keymap.ViewerUnfold):
		// Unfolds the line under the cursor (fx does the same: it never steps in).
		// A closing bracket belongs to an open container: nothing to unfold.
		if t.Expand(m.cur) {
			m.snap()
			m.reveal()
		}
	case is(keymap.ViewerFold):
		// Folds an open container, from its opening line or from its closing
		// bracket; anywhere else it climbs to the enclosing one, so pressing it
		// repeatedly walks up and out.
		switch c := t.Container(m.cur); {
		case n.Kind == jsontree.Close:
			t.Collapse(c) // the cursor's line is hidden now: snap moves it to the container
			m.snap()
			m.reveal()
		case n.Foldable() && !n.Collapsed:
			t.Collapse(m.cur)
			m.snap()
			m.reveal()
		case n.Parent >= 0:
			m.cur = int(n.Parent)
			m.reveal()
		}
	case is(keymap.ViewerUnfoldAll):
		if c := t.Container(m.cur); c >= 0 {
			t.ExpandAll(c)
			m.snap()
			m.reveal()
		}
	case is(keymap.ViewerFoldAll):
		if c := t.Container(m.cur); c >= 0 {
			t.CollapseInside(c)
			m.snap()
			m.reveal()
		}
	}
	return m, nil
}

// stepBy moves the cursor d lines down (or up when negative).
func (m *Model) stepBy(d int) {
	m.move(min(max(m.pos()+d, 0), m.tree.Visible()-1))
}

// ---- yank ------------------------------------------------------------------------

// finishYank completes a y: yy (or yv) copies the value, yp its path, yk its key,
// yb the key and the value. Any other key cancels.
func (m Model) finishYank(ev tea.KeyPressMsg) (Model, tea.Cmd) {
	m.yankPending = false
	m.clamp()
	if m.tree == nil {
		return m, nil
	}
	t, i := m.tree, m.cur
	var text, what string
	switch {
	case m.keys.Is(keymap.ViewerYankValue, ev):
		text, what = t.Value(i), "value"
	case m.keys.Is(keymap.ViewerYankPath, ev):
		text, what = t.PathText(i), "path"
	case m.keys.Is(keymap.ViewerYankKey, ev):
		text, what = t.KeyText(i), "key"
	case m.keys.Is(keymap.ViewerYankBoth, ev):
		text, what = t.KeyText(i)+": "+t.Value(i), "key and value"
	default:
		return m, nil
	}
	return m, func() tea.Msg { return YankMsg{Text: text, What: what} }
}

// ---- search ----------------------------------------------------------------------

// editSearch handles a key while the search box has the keyboard: typing finds as
// you go, enter keeps the search and leaves the box, esc drops it and puts the
// cursor back where it was.
func (m Model) editSearch(ev tea.KeyPressMsg) Model {
	switch m.in.Key(ev) {
	case textedit.Accept:
		m.searching = false
		m.clamp()
	case textedit.Cancel:
		m.searching, m.query, m.matches = false, "", nil
		m.cur = m.origin
		m.snap()
		m.clamp()
		m.reveal()
	case textedit.Leave:
		m.searching = false
		m.clamp()
	case textedit.Edited:
		m = m.searchEdited()
	}
	return m
}

// searchEdited finds the matches of what is in the search box so far and goes to the
// first at or after where the search started.
func (m Model) searchEdited() Model {
	m.query = m.in.Value()
	m.matches = m.tree.Search(m.query)
	m.cur = m.origin
	if len(m.matches) > 0 {
		m.goToMatch(m.firstMatchFrom(m.origin, true))
	} else {
		m.snap()
		m.reveal()
	}
	return m
}

// Paste puts pasted text into the search box, if it has the keyboard.
func (m Model) Paste(text string) Model {
	if !m.searching || m.tree == nil {
		return m
	}
	m.in.Insert(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text))
	return m.searchEdited()
}

// firstMatchFrom is the index into matches of the first match at or after line
// from (strictly after when inclusive is false), wrapping round to the first.
func (m Model) firstMatchFrom(from int, inclusive bool) int {
	i := sort.SearchInts(m.matches, from)
	if !inclusive && i < len(m.matches) && m.matches[i] == from {
		i++
	}
	if i >= len(m.matches) {
		i = 0
	}
	return i
}

// stepMatch moves to the next (d = 1) or previous (d = -1) match, wrapping.
func (m *Model) stepMatch(d int) {
	if len(m.matches) == 0 {
		return
	}
	var i int
	if d > 0 {
		i = m.firstMatchFrom(m.cur, false)
	} else {
		i = sort.SearchInts(m.matches, m.cur) - 1
		if i < 0 {
			i = len(m.matches) - 1
		}
	}
	m.goToMatch(i)
}

// goToMatch puts the cursor on match i, unfolding whatever hides it.
func (m *Model) goToMatch(i int) {
	line := m.matches[i]
	m.tree.Reveal(line)
	m.cur = line
	m.reveal()
}

func (m Model) isMatch(i int) bool {
	k := sort.SearchInts(m.matches, i)
	return k < len(m.matches) && m.matches[k] == i
}

// ---- mouse ---------------------------------------------------------------------

func (m Model) onClose(x, y int) bool {
	cx := m.rect.Max.X - 3
	return y == m.rect.Min.Y && x >= cx-1 && x <= cx+1 && m.rect.Dx() >= 8
}

// lineAt is the display line drawn at a screen row, or -1 outside the body.
func (m Model) lineAt(x, y int) int {
	if m.tree == nil || x < m.rect.Min.X || x >= m.rect.Min.X+m.bodyW() {
		return -1
	}
	row := y - m.rect.Min.Y - 1
	if row < 0 || row >= m.bodyH() {
		return -1
	}
	if l := m.top + row; l < m.total() {
		return l
	}
	return -1
}

// barThumb is the scrollbar thumb's start and length within the body.
func (m Model) barThumb() (start, length int) {
	h, total := m.bodyH(), m.total()
	length = max(h*h/max(total, 1), 1)
	span := max(total-h, 1)
	start = m.top * (h - length) / span
	return start, length
}

func (m *Model) dragTo(y int) {
	h, total := m.bodyH(), m.total()
	_, length := m.barThumb()
	room := max(h-length, 1)
	m.top = (y - m.grab) * max(total-h, 0) / room
	m.clamp()
}

func (m Model) click(ev tea.MouseClickMsg) (Model, tea.Cmd) {
	if m.onClose(ev.X, ev.Y) {
		return m, func() tea.Msg { return CloseMsg{} }
	}
	if m.hasBar() && ev.X == m.rect.Max.X-1 && ev.Y > m.rect.Min.Y && ev.Y < m.rect.Min.Y+1+m.bodyH() {
		y := ev.Y - m.rect.Min.Y - 1
		start, length := m.barThumb()
		m.grab = y - start
		if m.grab < 0 || m.grab >= length { // the bare track: centre the thumb on the click
			m.grab = length / 2
		}
		m.dragging = true
		m.dragTo(y)
		return m, nil
	}
	l := m.lineAt(ev.X, ev.Y)
	if l < 0 {
		return m, nil
	}
	p, offset := m.posAtLine(l)
	if p < 0 {
		return m, nil
	}
	i := m.tree.At(p)
	n := m.tree.Node(i)
	m.cur = i
	if n.Foldable() && offset == 0 {
		cx := m.rect.Min.X + 1 + int(n.Depth)*2
		if ev.X >= cx-1 && ev.X <= cx+1 { // the chevron
			if n.Collapsed {
				m.tree.Expand(i)
			} else {
				m.tree.Collapse(i)
			}
			m.snap()
			m.reveal()
		}
	}
	return m, nil
}

// ---- drawing -------------------------------------------------------------------

// oneLine makes a value fit on one line.
var oneLine = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ")

// clip shortens s for a budget of w cells, without scanning a huge string whole.
func clip(s string, w int) string {
	if w < 0 {
		w = 0
	}
	if len(s) > 4*w+8 {
		s = strings.ToValidUTF8(s[:4*w+8], "")
	}
	return ansi.Truncate(oneLine.Replace(s), w, "…")
}

// geom is where the parts of a line sit in a pane w cells wide.
type geom struct {
	indent     int    // the line's left margin
	key        string // the key as drawn (shortened to fit), without quotes
	valueStart int    // the column the value starts at
	contIndent int    // where a wrapped value's further lines start
}

func (m Model) geom(n jsontree.Node, w int) geom {
	g := geom{indent: 1 + int(n.Depth)*2}
	g.valueStart = g.indent + 2
	if n.HasKey {
		g.key = clip(n.Key, max(w-g.valueStart-6, 4))
		g.valueStart += 2 + ansi.StringWidth(g.key) + 2 // "key":␠
	}
	g.contIndent = g.indent + 2 // under the start of the key (as fx does), not the value
	if w-g.contIndent < minWrap {
		g.contIndent = min(g.indent+2, max(w-minWrap, 0))
	}
	return g
}

// token is a string value as drawn, quotes included, on one line.
func token(s string) string { return `"` + oneLine.Replace(s) + `"` }

// isASCII reports whether s is plain printable ASCII.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

// wrapToken cuts a drawn string into lines: the first c1 cells wide, the rest c2.
func wrapToken(tok string, c1, c2 int) []string {
	c1, c2 = max(c1, 1), max(c2, 1)
	if isASCII(tok) {
		var out []string
		limit := c1
		for len(tok) > limit {
			out = append(out, tok[:limit])
			tok, limit = tok[limit:], c2
		}
		return append(out, tok)
	}
	var out []string
	var cur strings.Builder
	used, limit := 0, c1
	for rest := tok; rest != ""; {
		cluster, cw := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(cluster):]
		if used+cw > limit && used > 0 {
			out = append(out, cur.String())
			cur.Reset()
			used, limit = 0, c2
		}
		cur.WriteString(cluster)
		used += cw
	}
	return append(out, cur.String())
}

// height is how many display lines a showing line takes in a pane w cells wide:
// one, unless it is a string too long for its line.
func (m Model) height(n jsontree.Node, w int) int {
	if n.Kind != jsontree.String || m.noWrap {
		return 1
	}
	g := m.geom(n, w)
	c1, c2 := w-g.valueStart, w-g.contIndent
	if isASCII(n.Text) {
		width := len(n.Text) + 2
		if width <= c1 {
			return 1
		}
		return 1 + (width-max(c1, 1)+max(c2, 1)-1)/max(c2, 1)
	}
	return len(wrapToken(token(n.Text), c1, c2))
}

// nodeLines draws a showing line as one or more display lines, each w cells wide.
func (m Model) nodeLines(i, w int) []string {
	n := m.tree.Node(i)
	bg := bgPane
	if i == m.cur {
		bg = bgCursor
		if !m.focused {
			bg = bgIdle
		}
	}
	on := func(c any, bold bool) lipgloss.Style {
		s := lipgloss.NewStyle().Background(bg)
		if c != nil {
			s = s.Foreground(c.(interface{ RGBA() (r, g, b, a uint32) }))
		}
		return s.Bold(bold)
	}
	hit := m.query != "" && m.isMatch(i)
	pick := func(c any) (any, bool) {
		if hit {
			return matchFG, true
		}
		return c, false
	}
	g := m.geom(n, w)
	var b strings.Builder
	used := 0
	put := func(text string, st lipgloss.Style) {
		if text == "" {
			return
		}
		b.WriteString(st.Render(text))
		used += ansi.StringWidth(text)
	}
	finish := func() string {
		line := b.String()
		if used > w {
			line = ansi.Truncate(line, w, "")
			used = w
		}
		out := line + on(nil, false).Render(strings.Repeat(" ", max(w-used, 0)))
		b.Reset()
		used = 0
		return out
	}
	put(strings.Repeat(" ", g.indent), on(nil, false))

	if n.Kind == jsontree.Close {
		put("  ", on(nil, false))
		if m.tree.Node(int(n.Parent)).Kind == jsontree.Array {
			put("]", on(punctFG, false))
		} else {
			put("}", on(punctFG, false))
		}
		return []string{finish()}
	}
	switch {
	case n.Foldable() && n.Collapsed:
		put("▸ ", on(dimFG, false))
	case n.Foldable():
		put("▾ ", on(dimFG, false))
	default:
		put("  ", on(nil, false))
	}
	if n.HasKey {
		fg, bold := pick(keyFG)
		put(`"`+g.key+`"`, on(fg, bold))
		put(": ", on(punctFG, false))
	}
	room := max(w-used, 1)
	switch n.Kind {
	case jsontree.Object, jsontree.Array:
		open, shut, noun := "{", "}", "key"
		if n.Kind == jsontree.Array {
			open, shut, noun = "[", "]", "item"
		}
		switch {
		case n.N == 0:
			put(open+shut, on(punctFG, false))
		case n.Collapsed:
			put(open+"…"+shut, on(punctFG, false))
			plural := ""
			if n.N != 1 {
				plural = "s"
			}
			put("  "+strconv.Itoa(int(n.N))+" "+noun+plural, on(dimFG, false))
		default:
			put(open, on(punctFG, false))
		}
	case jsontree.String:
		fg, bold := pick(stringFG)
		st := on(fg, bold)
		if m.noWrap {
			put(clip(token(n.Text), max(w-g.valueStart, 1)), st)
			return []string{finish()}
		}
		pieces := wrapToken(token(n.Text), w-g.valueStart, w-g.contIndent)
		put(pieces[0], st)
		out := []string{finish()}
		for _, piece := range pieces[1:] {
			put(strings.Repeat(" ", g.contIndent), on(nil, false))
			put(piece, st)
			out = append(out, finish())
		}
		return out
	case jsontree.Number:
		fg, bold := pick(numberFG)
		put(clip(n.Text, room), on(fg, bold))
	case jsontree.Bool:
		fg, bold := pick(boolFG)
		put(n.Text, on(fg, bold))
	default:
		fg, bold := pick(nullFG)
		put("null", on(fg, bold))
	}
	return []string{finish()}
}

// View draws the viewer: exactly its rectangle.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	lines := make([]string, h)
	lines[0] = m.header(w)
	_, bodyW, bar := m.lines()
	blank := lipgloss.NewStyle().Background(bgPane)
	for y := 1; y < h; y++ {
		lines[y] = blank.Render(strings.Repeat(" ", bodyW))
	}
	if m.tree == nil {
		if h > 2 {
			msg := ansi.Truncate(m.message, max(bodyW-2, 1), "…")
			pad := max((bodyW-ansi.StringWidth(msg))/2, 0)
			row := lipgloss.NewStyle().Foreground(dimFG).Background(bgPane).Render(msg)
			lines[1+(h-1)/2] = blank.Render(strings.Repeat(" ", pad)) + row +
				blank.Render(strings.Repeat(" ", max(bodyW-pad-ansi.StringWidth(msg), 0)))
		}
		return strings.Join(lines, "\n")
	}
	// The body: showing lines from the one that owns the first display line.
	bodyH := m.bodyH()
	p, offset := m.posAtLine(m.top)
	for y := 0; y < bodyH && p >= 0 && p < m.tree.Visible(); p++ {
		for _, l := range m.nodeLines(m.tree.At(p), bodyW)[offset:] {
			if y >= bodyH {
				break
			}
			lines[1+y] = l
			y++
		}
		offset = 0
	}
	if bar {
		start, length := m.barThumb()
		thumb := thumbSty
		if m.dragging {
			thumb = thumbDrag
		}
		for y := 0; y < bodyH; y++ {
			if y >= start && y < start+length {
				lines[1+y] += thumb.Render(" ")
			} else {
				lines[1+y] += trackSty.Render(" ")
			}
		}
	}
	if m.barShown() {
		lines[h-1] = m.statusLine(w)
	}
	return strings.Join(lines, "\n")
}

// statusLine is the bottom line: the search box, the search in force, or the
// prompt after y.
func (m Model) statusLine(w int) string {
	key := lipgloss.NewStyle().Foreground(lipgloss.Color("#5C8D99")).Background(theme.Chrome)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#4F7480")).Background(theme.Chrome)
	var text string
	switch {
	case m.yankPending:
		text = " copy:  " + m.keys.Short(keymap.ViewerYankValue) + " value   " + m.keys.Short(keymap.ViewerYankPath) + " path   " +
			m.keys.Short(keymap.ViewerYankKey) + " key   " + m.keys.Short(keymap.ViewerYankBoth) + " key and value"
	case m.searching:
		text = " / " + m.in.Render() + m.counter()
	default:
		text = " /" + m.query + m.counter() + "   " + m.keys.Short(keymap.ViewerNextMatch) + " next  " +
			m.keys.Short(keymap.ViewerPrevMatch) + " previous  esc clears"
	}
	text = ansi.Truncate(text, w, "…")
	st := key
	if m.yankPending || !m.searching {
		st = dim
	}
	return st.Render(text) + barSty.Render(strings.Repeat(" ", max(w-ansi.StringWidth(text), 0)))
}

// counter is "  3/12" for the match the cursor is on, or says there is none.
func (m Model) counter() string {
	if m.query == "" {
		return ""
	}
	if len(m.matches) == 0 {
		return "  no match"
	}
	if k := sort.SearchInts(m.matches, m.cur); k < len(m.matches) && m.matches[k] == m.cur {
		return "  " + strconv.Itoa(k+1) + "/" + strconv.Itoa(len(m.matches))
	}
	return "  " + strconv.Itoa(len(m.matches)) + " matches"
}

func (m Model) header(w int) string {
	titleFG := lipgloss.Color("#93A1A1")
	if m.focused {
		titleFG = lipgloss.Color("#FFD479")
	}
	closeFG := lipgloss.Color("#5F8791")
	if m.hoverClose {
		closeFG = lipgloss.Color("#E5A15B")
	}
	if w < 8 {
		return headerBase.Foreground(titleFG).Render(ansi.Truncate(" "+m.title, w, "…") + strings.Repeat(" ", max(w-ansi.StringWidth(" "+m.title), 0)))
	}
	title := ansi.Truncate(" { } "+m.title, w-4, "…")
	gap := max(w-4-ansi.StringWidth(title), 0)
	return headerBase.Foreground(titleFG).Bold(true).Render(title) +
		headerBase.Render(strings.Repeat(" ", gap)+" ") +
		headerBase.Foreground(closeFG).Render("×") +
		headerBase.Render("  ")
}
