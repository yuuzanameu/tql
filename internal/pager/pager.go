// Package pager is a small, mouse-driven pagination control: a row of
// clickable page numbers with previous/next buttons.
//
// It deliberately replaces bubbles' paginator, which binds h/l/pgup/pgdn (they
// collide with cell navigation), ignores an empty item count instead of
// clamping, and has no mode showing clickable page numbers. The state is the
// same few fields (Page, PerPage, TotalPages), and nothing here uses keys.
package pager

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Styles for the pager's parts.
type Styles struct {
	Button   lipgloss.Style // a page number
	Current  lipgloss.Style // the current page
	Hover    lipgloss.Style // the button under the pointer
	Disabled lipgloss.Style // prev/next at either end
	Gap      lipgloss.Style // the "…" between page ranges
}

func DefaultStyles() Styles {
	st := func(fg string) lipgloss.Style { return lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color(fg)) }
	return Styles{
		Button:   st("#7FA6B0"),
		Current:  st("#FFE08A").Background(lipgloss.Color("#0F4A5A")).Bold(true),
		Hover:    st("#D7E3E6").Background(lipgloss.Color("#1E4951")),
		Disabled: st("#2F5560"),
		Gap:      st("#2F5560"),
	}
}

type kind int

const (
	kindPage kind = iota
	kindPrev
	kindNext
	kindGap
)

type cell struct {
	kind kind
	page int // target page (0-based) for clickable cells
	text string
	x    int // offset from the pager's left edge
}

func (c cell) width() int { return ansi.StringWidth(c.text) }

// Model holds the pager's state. Page is 0-based.
type Model struct {
	Page       int
	PerPage    int
	TotalPages int
	Styles     Styles

	originX, originY int
	hover            int // index into cells(), or -1
}

func New(perPage int) Model {
	return Model{PerPage: max(perPage, 1), TotalPages: 1, Styles: DefaultStyles(), hover: -1}
}

// SetTotal sets the number of items and clamps the current page, so a shrinking
// result never leaves the pager past the end.
func (m *Model) SetTotal(items int) {
	m.TotalPages = max((items+m.PerPage-1)/m.PerPage, 1)
	m.Page = min(m.Page, m.TotalPages-1)
}

// Visible reports whether there is more than one page (the pager is hidden
// otherwise).
func (m Model) Visible() bool { return m.TotalPages > 1 }

// Start is the index of the first item on the current page.
func (m Model) Start() int { return m.Page * m.PerPage }

// SetPage goes to page p (0-based, clamped) and reports whether it changed.
func (m *Model) SetPage(p int) bool {
	p = min(max(p, 0), m.TotalPages-1)
	changed := p != m.Page
	m.Page = p
	return changed
}

// SetOrigin tells the pager where its left edge is on screen.
func (m *Model) SetOrigin(x, y int) { m.originX, m.originY = x, y }

// ---- layout ---------------------------------------------------------------

// tokens lists the page numbers to show: the first, the last and the current
// page with its neighbours, with 0-based numbers and -1 for a gap. A gap
// that would hide a single page shows that page instead.
func tokens(cur, total int) []int {
	if total <= 0 {
		return nil
	}
	want := map[int]bool{0: true, total - 1: true, cur - 1: true, cur: true, cur + 1: true}
	var pages []int
	for p := 0; p < total; p++ {
		if want[p] {
			pages = append(pages, p)
		}
	}
	var out []int
	for i, p := range pages {
		if i > 0 {
			switch gap := p - pages[i-1]; {
			case gap == 2:
				out = append(out, p-1)
			case gap > 2:
				out = append(out, -1)
			}
		}
		out = append(out, p)
	}
	return out
}

// cells lays the pager out: ‹ 1 … 4 [5] 6 … 50 ›, one space between items.
func (m Model) cells() []cell {
	var cs []cell
	add := func(c cell) {
		x := 0
		if n := len(cs); n > 0 {
			x = cs[n-1].x + cs[n-1].width() + 1
		}
		c.x = x
		cs = append(cs, c)
	}
	add(cell{kind: kindPrev, page: m.Page - 1, text: " ‹ "})
	for _, t := range tokens(m.Page, m.TotalPages) {
		if t < 0 {
			add(cell{kind: kindGap, text: " … "})
		} else {
			add(cell{kind: kindPage, page: t, text: " " + strconv.Itoa(t+1) + " "})
		}
	}
	add(cell{kind: kindNext, page: m.Page + 1, text: " › "})
	return cs
}

func (c cell) enabled(m Model) bool {
	switch c.kind {
	case kindGap:
		return false
	case kindPrev:
		return m.Page > 0
	case kindNext:
		return m.Page < m.TotalPages-1
	}
	return true
}

// Width is the rendered width of the pager (0 when hidden).
func (m Model) Width() int {
	if !m.Visible() {
		return 0
	}
	cs := m.cells()
	last := cs[len(cs)-1]
	return last.x + last.width()
}

// ---- view -----------------------------------------------------------------

func (m Model) View() string {
	if !m.Visible() {
		return ""
	}
	var sb strings.Builder
	for i, c := range m.cells() {
		if i > 0 {
			sb.WriteByte(' ')
		}
		var st lipgloss.Style
		switch {
		case c.kind == kindGap:
			st = m.Styles.Gap
		case !c.enabled(m):
			st = m.Styles.Disabled
		case c.kind == kindPage && c.page == m.Page:
			st = m.Styles.Current
		case i == m.hover:
			st = m.Styles.Hover
		default:
			st = m.Styles.Button
		}
		sb.WriteString(st.Render(c.text))
	}
	return sb.String()
}

// ---- mouse ----------------------------------------------------------------

// hit returns the index of the clickable, enabled cell at a screen position.
func (m Model) hit(sx, sy int) int {
	if !m.Visible() || sy != m.originY {
		return -1
	}
	x := sx - m.originX
	for i, c := range m.cells() {
		if x >= c.x && x < c.x+c.width() {
			if c.enabled(m) {
				return i
			}
			return -1
		}
	}
	return -1
}

// Update handles mouse messages: hovering highlights a button, a left click
// goes to its page. changed is true when the page changed.
func (m Model) Update(msg tea.Msg) (_ Model, changed bool) {
	switch msg := msg.(type) {
	case tea.MouseMotionMsg:
		m.hover = m.hit(msg.X, msg.Y)
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			break
		}
		if i := m.hit(msg.X, msg.Y); i >= 0 {
			changed = m.SetPage(m.cells()[i].page)
			m.hover = m.hit(msg.X, msg.Y) // buttons move when the page changes
		}
	}
	return m, changed
}
