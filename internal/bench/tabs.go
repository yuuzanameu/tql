package bench

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/theme"
)

// The tab strip: the first line of the bench.
//
//	[bar] [ title  × ][ title  × ] ...        (everything fits)
//	[bar][‹][ title  × ][ title  × ][›]        (it does not: buttons at both ends)
//
// A tab is  pad title gap × pad  and is at most tabMaxW cells wide. When the tabs
// do not fit they shrink, down to tabMinW, and only then does the strip scroll.
const (
	tabMaxW   = 22
	tabMinW   = 12
	closeMinW = 6 // narrowest tab that still has room for a title and the ×
)

var (
	tabIdle    = lipgloss.NewStyle().Background(theme.Chrome)
	scrollLive = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1")).Background(theme.Chrome)
	scrollDead = lipgloss.NewStyle().Foreground(lipgloss.Color("#2F4A52")).Background(theme.Chrome)
)

// slot is where one tab sits in the strip, x relative to the bench's left edge.
type slot struct{ idx, x, w int }

// closeX is the × cell's offset in the bench, or -1 for a tab with no room for it.
func (s slot) closeX() int {
	if s.w < closeMinW {
		return -1
	}
	return s.x + s.w - 2
}

// strip is the computed layout of the tab line.
type strip struct {
	slots             []slot
	scrolls           bool // the tabs do not all fit: ‹ and › are shown
	offset            int  // the first tab shown (clamped)
	canLeft, canRight bool
	leftX, rightX     int // the buttons' cells
}

// natural is a tab's width with room for its whole title, up to the maximum.
func natural(label string) int { return min(ansi.StringWidth(label)+5, tabMaxW) }

// labels are the tab titles as shown. A title that two or more tabs share gets the
// name of the connection it came from after it ("books · prod"), so the object's own
// name stays at the front where truncation reaches last. Nothing is added otherwise.
func (m Model) labels() []string {
	count := map[string]int{}
	for _, t := range m.tabs {
		count[t.title]++
	}
	out := make([]string, len(m.tabs))
	for i, t := range m.tabs {
		out[i] = t.title
		if count[t.title] > 1 && t.origin != "" {
			out[i] = t.title + " · " + t.origin
		}
	}
	return out
}

// TabTip is the full name of the tab under the pointer, for a tooltip, and where its
// box goes (the cell below the tab's left edge). ok is false when no tab is hovered.
func (m Model) TabTip() (text string, x, y int, ok bool) {
	if m.hoverTab < 0 || m.hoverTab >= len(m.tabs) {
		return "", 0, 0, false
	}
	t := m.tabs[m.hoverTab]
	text = t.title
	if t.origin != "" && t.origin != t.title {
		text = t.origin + " : " + t.title
	}
	for _, s := range m.strip(m.rect.Dx()).slots {
		if s.idx == m.hoverTab {
			return text, m.rect.Min.X + s.x, m.rect.Min.Y + 1, true
		}
	}
	return "", 0, 0, false
}

// strip lays the tab line out for a bench w cells wide, starting from m.scroll.
func (m Model) strip(w int) strip {
	n := len(m.tabs)
	labels := m.labels()
	avail := w - 1 // one cell of bar before the first tab
	if n == 0 || avail <= 0 {
		return strip{}
	}
	if n == 1 { // a lone tab is cut to the room there is; there is nothing to scroll to
		return strip{slots: []slot{{0, 1, min(natural(labels[0]), avail)}}}
	}
	// Everything fits at some cap between the maximum and the minimum?
	for cap := tabMaxW; cap >= tabMinW; cap-- {
		sum := 0
		for i := range m.tabs {
			sum += min(natural(labels[i]), cap)
		}
		if sum <= avail {
			st := strip{}
			x := 1
			for i := range m.tabs {
				sw := min(natural(labels[i]), cap)
				st.slots = append(st.slots, slot{i, x, sw})
				x += sw
			}
			return st
		}
	}
	// No: scroll. Buttons take a cell at each end; tabs are all the minimum width.
	inner := avail - 2
	if inner < 1 {
		inner = max(avail, 1)
	}
	widths := make([]int, n)
	for i := range m.tabs {
		widths[i] = min(natural(labels[i]), tabMinW)
	}
	// The furthest the strip may scroll: the first tab from which the rest fit.
	maxOff, sum := n-1, 0
	for i := n - 1; i >= 0; i-- {
		sum += widths[i]
		if sum > inner {
			break
		}
		maxOff = i
	}
	off := min(max(m.scroll, 0), maxOff)
	st := strip{scrolls: true, offset: off, leftX: 1, rightX: w - 1}
	x := 2
	for i := off; i < n; i++ {
		sw := widths[i]
		if x+sw > 2+inner {
			if i == off { // always show at least one tab, cut to fit
				st.slots = append(st.slots, slot{i, x, 2 + inner - x})
				i++
			}
			break
		}
		st.slots = append(st.slots, slot{i, x, sw})
		x += sw
	}
	last := st.slots[len(st.slots)-1].idx
	st.canLeft, st.canRight = off > 0, last < n-1
	return st
}

// reveal scrolls the strip, if it scrolls, until the active tab is on it.
func (m *Model) reveal() {
	w := m.rect.Dx()
	for range len(m.tabs) + 1 {
		st := m.strip(w)
		m.scroll = st.offset
		if !st.scrolls || m.active < 0 || len(st.slots) == 0 {
			return
		}
		switch last := st.slots[len(st.slots)-1].idx; {
		case m.active < st.offset:
			m.scroll = m.active
		case m.active > last:
			m.scroll = st.offset + 1
		default:
			return
		}
	}
}

// scrollStrip moves the strip by d tabs (the wheel and the ‹ › buttons).
func (m *Model) scrollStrip(d int) {
	st := m.strip(m.rect.Dx())
	if !st.scrolls {
		return
	}
	m.scroll = st.offset + d
	m.scroll = m.strip(m.rect.Dx()).offset // clamp
}

// tabAt returns the tab under a screen position on the tab line.
func (m Model) tabAt(x, y int) (idx int, onClose bool, ok bool) {
	if y != m.rect.Min.Y {
		return 0, false, false
	}
	rx := x - m.rect.Min.X
	for _, s := range m.strip(m.rect.Dx()).slots {
		if rx >= s.x && rx < s.x+s.w {
			cx := s.closeX()
			return s.idx, cx >= 0 && rx >= cx-1 && rx <= cx+1, true
		}
	}
	return 0, false, false
}

// closeAt is the tab whose close button is under the position, or -1.
func (m Model) closeAt(x, y int) int {
	if i, c, ok := m.tabAt(x, y); ok && c {
		return i
	}
	return -1
}

// inCloseZone reports whether a screen position is on the active tab's close
// button: the × and the cell either side, so it is easy to hit.
func (m Model) inCloseZone(x, y int) bool {
	i, c, ok := m.tabAt(x, y)
	return ok && c && i == m.active
}

// clickTabBar handles a click on the tab line; it reports whether it was one.
func (m *Model) clickTabBar(ev tea.MouseClickMsg) bool {
	if ev.Y != m.rect.Min.Y || ev.X < m.rect.Min.X || ev.X >= m.rect.Max.X {
		return false
	}
	st := m.strip(m.rect.Dx())
	rx := ev.X - m.rect.Min.X
	if st.scrolls && ev.Button == tea.MouseLeft {
		switch rx {
		case st.leftX:
			m.scrollStrip(-1)
			return true
		case st.rightX:
			m.scrollStrip(1)
			return true
		}
	}
	i, onClose, ok := m.tabAt(ev.X, ev.Y)
	if !ok {
		return true // empty strip: nothing to do, and not the table's click either
	}
	switch {
	case ev.Button == tea.MouseMiddle:
		m.CloseAt(i)
	case ev.Button == tea.MouseLeft && onClose:
		m.CloseAt(i)
	case ev.Button == tea.MouseLeft:
		m.Activate(i)
	}
	return true
}

// ---- the set of tabs --------------------------------------------------------

// Editing reports whether the active tab's filter box is capturing the keyboard.
func (m Model) Editing() bool { return m.Tab() != nil && m.Tab().Editing() }

// settle makes sure only the active tab can be typing in a filter box.
func (m *Model) settle() {
	for i, t := range m.tabs {
		if i != m.active {
			t.editing = false
		}
		t.setBenchFocus(m.focused && i == m.active)
	}
}

// Tabs returns the open tabs in strip order.
func (m Model) Tabs() []*Tab { return m.tabs }

// ActiveIndex is the active tab's position, or -1.
func (m Model) ActiveIndex() int { return m.active }

// Find returns the position of the tab showing the object k, or -1.
func (m Model) Find(k Key) int {
	for i, t := range m.tabs {
		if t.hasKey && t.key == k {
			return i
		}
	}
	return -1
}

// Mounted lists the objects that have a tab.
func (m Model) Mounted() []Key {
	var ks []Key
	for _, t := range m.tabs {
		if t.hasKey {
			ks = append(ks, t.key)
		}
	}
	return ks
}

// AddTab puts t at the end of the strip and activates it.
func (m *Model) AddTab(t *Tab) {
	m.tabs = append(m.tabs, t)
	m.active, m.hoverClose = len(m.tabs)-1, -1
	m.settle()
	m.SetRect(m.rect)
}

// Activate makes tab i the active one (an unknown index changes nothing).
func (m *Model) Activate(i int) {
	if i < 0 || i >= len(m.tabs) {
		return
	}
	m.active = i
	m.settle()
	m.reveal()
}

// CycleTab activates the next tab (d = 1) or the previous one (d = -1), wrapping
// around at the ends.
func (m *Model) CycleTab(d int) {
	if n := len(m.tabs); n > 1 {
		m.Activate((m.active + d + n) % n)
	}
}

// CloseAt unmounts tab i: its requests are cancelled and it leaves the strip.
// Closing the active tab activates its right neighbour, else its left.
func (m *Model) CloseAt(i int) {
	if i < 0 || i >= len(m.tabs) {
		return
	}
	m.tabs[i].Close()
	m.tabs = append(m.tabs[:i:i], m.tabs[i+1:]...)
	m.hoverClose, m.hoverTab = -1, -1
	switch {
	case len(m.tabs) == 0:
		m.active = -1
	case i < m.active:
		m.active-- // same tab, new position
	case i == m.active:
		m.active = min(i, len(m.tabs)-1) // the right neighbour slid into i; none: the left one
	}
	m.settle()
	m.reveal()
}

// CloseTab unmounts the active tab; the bench shows its empty state when it was
// the last one.
func (m *Model) CloseTab() { m.CloseAt(m.active) }

// CloseConn closes every tab of connection conn (its settings changed, so what
// it offered may too).
func (m *Model) CloseConn(conn int) {
	for i := len(m.tabs) - 1; i >= 0; i-- {
		if c, ok := m.tabs[i].ConnIndex(); ok && c == conn {
			m.CloseAt(i)
		}
	}
}

// DropConn is CloseConn for a connection that is being removed: the connections
// after it move up one, and the tabs that belong to them follow.
func (m *Model) DropConn(conn int) {
	m.CloseConn(conn)
	for _, t := range m.tabs {
		if t.hasKey && t.key.Conn > conn {
			t.key.Conn--
		}
		if t.query != nil && t.query.conn > conn {
			t.query.conn--
		}
	}
}

// SetTab replaces the active tab with t (or adds it when nothing is open); nil
// closes the active tab. The old tab is closed, which cancels its requests.
func (m *Model) SetTab(t *Tab) {
	switch {
	case t == nil:
		m.CloseTab()
	case m.Tab() == nil:
		m.AddTab(t)
	default:
		m.tabs[m.active].Close()
		m.tabs[m.active], m.hoverClose = t, -1
		m.SetRect(m.rect)
	}
}

// ---- drawing ------------------------------------------------------------------

// tabBar is the top line.
func (m Model) tabBar(w int) string {
	if len(m.tabs) == 0 {
		return barFill.Render(strings.Repeat(" ", w))
	}
	st := m.strip(w)
	var b strings.Builder
	b.WriteString(barFill.Render(" "))
	x := 1
	if st.scrolls {
		b.WriteString(arrow("‹", st.canLeft))
		x++
	}
	for _, s := range st.slots {
		b.WriteString(m.renderTab(s))
		x += s.w
	}
	if st.scrolls {
		b.WriteString(barFill.Render(strings.Repeat(" ", max(st.rightX-x, 0))))
		b.WriteString(arrow("›", st.canRight))
	} else {
		b.WriteString(barFill.Render(strings.Repeat(" ", max(w-x, 0))))
	}
	return b.String()
}

func arrow(g string, live bool) string {
	if live {
		return scrollLive.Render(g)
	}
	return scrollDead.Render(g)
}

// renderTab draws one tab, exactly s.w cells.
func (m Model) renderTab(s slot) string {
	active := s.idx == m.active
	style, fg := tabIdle, tabIdleFG
	if active {
		style = tabActive
		if m.focused {
			fg = tabFocusedFG
		}
	}
	title := m.labels()[s.idx]
	if s.closeX() < 0 {
		label := ansi.Truncate(title, max(s.w-2, 0), "…")
		return style.Foreground(fg).Render(padTo(" "+label, s.w))
	}
	closeFG := closeIdleFG
	if m.hoverClose == s.idx {
		closeFG = closeHotFG
	}
	label := padTo(" "+ansi.Truncate(title, s.w-5, "…"), s.w-4) // up to where the gap begins
	return style.Foreground(fg).Render(label+"  ") +
		style.Foreground(closeFG).Render(closeGlyph) +
		style.Render(" ")
}
