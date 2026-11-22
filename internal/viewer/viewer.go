// Package viewer is the JSON viewer: a read-only, foldable view of one JSON
// document (the active row of a table), in the manner of fx. It owns the cursor,
// the scrolling and the drawing; the document itself is a jsontree.Tree.
//
// Version one is navigate and fold: the arrow keys walk the lines, left and right
// fold and unfold, shift+left and shift+right do it for everything beneath.
package viewer

import (
	"image"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/jsontree"
	"tql/internal/theme"
)

// CloseMsg is sent when the × in the viewer's header is clicked.
type CloseMsg struct{}

// BlurMsg is sent when esc is pressed in the viewer: the keyboard goes back to
// the table.
type BlurMsg struct{}

const (
	wheelLines = 3
	// smallDoc is the size up to which a document opens fully unfolded; a bigger
	// one opens folded below the first two levels, so a huge value does not swamp
	// the screen.
	smallDoc  = 400
	openDepth = 2
	closeZone = 3 // the × and the cell either side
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

	headerBase = lipgloss.NewStyle().Background(theme.Chrome)
	trackSty   = lipgloss.NewStyle().Background(lipgloss.Color(theme.HexChrome))
	thumbSty   = lipgloss.NewStyle().Background(lipgloss.Color("#2F6F7E"))
	thumbDrag  = lipgloss.NewStyle().Background(lipgloss.Color("#4F93A3"))
)

// Model is the viewer.
type Model struct {
	tree    *jsontree.Tree
	title   string
	message string // shown instead of a document ("loading…", "no row")

	rect    image.Rectangle
	focused bool

	cur        int // the cursor's line in the tree
	top        int // the first visible position shown
	hover      int // the visible position under the pointer, or -1
	hoverClose bool

	dragging bool
	grab     int
}

// New returns an empty viewer.
func New() Model { return Model{hover: -1, message: "no row"} }

// SetRect places the viewer on screen.
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.clamp()
}

// SetFocused marks whether the viewer has the keyboard.
func (m *Model) SetFocused(f bool) { m.focused = f }

// Focused reports whether it does.
func (m Model) Focused() bool { return m.focused }

// SetTitle sets the header text.
func (m *Model) SetTitle(s string) { m.title = s }

// SetMessage shows a message instead of a document.
func (m *Model) SetMessage(s string) {
	m.tree, m.message = nil, s
	m.top, m.cur = 0, 0
}

// HasDoc reports whether a document is showing.
func (m Model) HasDoc() bool { return m.tree != nil }

// SetDoc shows a document. A big one opens folded below its first levels. If
// restore is given, the cursor goes to the same place in the new document (or the
// nearest place that exists), so stepping through rows keeps looking at the same
// column.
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

// ---- geometry ----------------------------------------------------------------

func (m Model) bodyH() int { return max(m.rect.Dy()-1, 0) }

func (m Model) total() int {
	if m.tree == nil {
		return 0
	}
	return m.tree.Visible()
}

func (m Model) hasBar() bool { return m.total() > m.bodyH() && m.rect.Dx() > 4 }

func (m Model) bodyW() int { return m.rect.Dx() - b2i(m.hasBar()) }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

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

// reveal scrolls the least that shows the cursor.
func (m *Model) reveal() {
	h := m.bodyH()
	if h <= 0 {
		return
	}
	p := m.pos()
	switch {
	case p < m.top:
		m.top = p
	case p >= m.top+h:
		m.top = p - h + 1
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

// ---- keys ----------------------------------------------------------------------

// Update handles keys (while focused) and the mouse.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		return m.key(ev)
	case tea.MouseMotionMsg:
		m.hoverClose = m.onClose(ev.X, ev.Y)
		m.hover = m.posAt(ev.X, ev.Y)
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
		m.hover = m.posAt(ev.X, ev.Y)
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
	if m.tree == nil {
		if ev.String() == "esc" {
			return m, func() tea.Msg { return BlurMsg{} }
		}
		return m, nil
	}
	t := m.tree
	p := m.pos()
	n := t.Node(m.cur)
	switch ev.String() {
	case "esc":
		return m, func() tea.Msg { return BlurMsg{} }
	case "down", "j":
		if q := t.NextStop(p); q >= 0 {
			m.move(q)
		}
	case "up", "k":
		if q := t.PrevStop(p); q >= 0 {
			m.move(q)
		}
	case "g", "home":
		m.move(0)
	case "G", "end":
		m.move(t.Visible() - 1) // the root's closing bracket
	case "pgdown", "ctrl+d":
		m.stepBy(max(m.bodyH()/2, 1))
	case "pgup", "ctrl+u":
		m.stepBy(-max(m.bodyH()/2, 1))
	case "right", "l", "enter":
		// Unfolds the line under the cursor (fx does the same: it never steps in).
		// A closing bracket belongs to an open container: nothing to unfold.
		if t.Expand(m.cur) {
			m.snap()
			m.reveal()
		}
	case "left", "h", "backspace":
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
	case "shift+right", "L":
		if c := t.Container(m.cur); c >= 0 {
			t.ExpandAll(c)
			m.snap()
			m.reveal()
		}
	case "shift+left", "H":
		if c := t.Container(m.cur); c >= 0 {
			t.CollapseInside(c)
			m.snap()
			m.reveal()
		}
	}
	return m, nil
}

// stepBy moves the cursor d stops down (or up when negative).
func (m *Model) stepBy(d int) {
	p := m.pos()
	for ; d > 0; d-- {
		q := m.tree.NextStop(p)
		if q < 0 {
			break
		}
		p = q
	}
	for ; d < 0; d++ {
		q := m.tree.PrevStop(p)
		if q < 0 {
			break
		}
		p = q
	}
	m.move(p)
}

// ---- mouse ---------------------------------------------------------------------

func (m Model) onClose(x, y int) bool {
	cx := m.rect.Max.X - 3
	return y == m.rect.Min.Y && x >= cx-1 && x <= cx+1 && m.rect.Dx() >= 8
}

// posAt is the visible position drawn at a screen point, or -1.
func (m Model) posAt(x, y int) int {
	if m.tree == nil || x < m.rect.Min.X || x >= m.rect.Min.X+m.bodyW() {
		return -1
	}
	p := m.top + y - m.rect.Min.Y - 1
	if y < m.rect.Min.Y+1 || p < 0 || p >= m.tree.Visible() {
		return -1
	}
	return p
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
	if m.hasBar() && ev.X == m.rect.Max.X-1 && ev.Y > m.rect.Min.Y {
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
	p := m.posAt(ev.X, ev.Y)
	if p < 0 {
		return m, nil
	}
	i := m.tree.At(p)
	n := m.tree.Node(i)
	m.cur = i
	if n.Foldable() {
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

// line draws the line at visible position p, exactly w cells wide.
func (m Model) line(p, w int) string {
	n := m.tree.Node(m.tree.At(p))
	bg := bgPane
	if m.tree.At(p) == m.cur {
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
	indent := 1 + int(n.Depth)*2
	var b strings.Builder
	used := 0
	put := func(text string, st lipgloss.Style) {
		if text == "" {
			return
		}
		b.WriteString(st.Render(text))
		used += ansi.StringWidth(text)
	}
	put(strings.Repeat(" ", indent), on(nil, false))

	switch {
	case n.Kind == jsontree.Close:
		put("  ", on(nil, false))
		if m.tree.Node(int(n.Parent)).Kind == jsontree.Array {
			put("]", on(punctFG, false))
		} else {
			put("}", on(punctFG, false))
		}
	default:
		switch {
		case n.Foldable() && n.Collapsed:
			put("▸ ", on(dimFG, false))
		case n.Foldable():
			put("▾ ", on(dimFG, false))
		default:
			put("  ", on(nil, false))
		}
		if n.HasKey {
			put(`"`+clip(n.Key, max(w-used-6, 4))+`"`, on(keyFG, false))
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
			put(`"`+clip(n.Text, max(room-2, 1))+`"`, on(stringFG, false))
		case jsontree.Number:
			put(clip(n.Text, room), on(numberFG, false))
		case jsontree.Bool:
			put(n.Text, on(boolFG, false))
		default:
			put("null", on(nullFG, false))
		}
	}
	line := b.String()
	if used > w {
		line = ansi.Truncate(line, w, "")
		used = w
	}
	return line + on(nil, false).Render(strings.Repeat(" ", max(w-used, 0)))
}

// View draws the viewer: exactly its rectangle.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	lines := make([]string, h)
	lines[0] = m.header(w)
	bodyW := m.bodyW()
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
	for y := 0; y < m.bodyH() && m.top+y < m.tree.Visible(); y++ {
		lines[1+y] = m.line(m.top+y, bodyW)
	}
	if m.hasBar() {
		start, length := m.barThumb()
		thumb := thumbSty
		if m.dragging {
			thumb = thumbDrag
		}
		for y := 0; y < m.bodyH(); y++ {
			if y >= start && y < start+length {
				lines[1+y] += thumb.Render(" ")
			} else {
				lines[1+y] += trackSty.Render(" ")
			}
		}
	}
	return strings.Join(lines, "\n")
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
