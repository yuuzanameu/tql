// Package table is a 2-D, cell-addressable, mouse-aware table widget for
// Bubble Tea v2. Rows are one terminal line tall; the table scrolls smoothly
// (per character horizontally, per row vertically) and draws its own
// scrollbars.
package table

import (
	"sort"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	cellPad    = 1 // spaces on each side of a cell's content
	wheelRows  = 3 // rows per vertical wheel tick
	wheelCols  = 6 // characters per horizontal wheel tick
	minThumb   = 1
	ellipsis   = "…"
	scrollChar = " "
	hBarChar   = "▀" // upper half block: hugs the table, spare half goes below
)

type Column struct {
	Title string
	Width int // content width, excluding padding
}

// Pos addresses one cell of the data grid (row and column index).
type Pos struct{ Row, Col int }

type Model struct {
	KeyMap KeyMap
	Help   help.Model

	styles Styles
	cols   []Column
	rows   [][]string

	colStart []int // x of each column on the virtual canvas
	totalW   int   // width of the virtual canvas

	maxW, maxH int // bounds given by the parent

	// Computed by layout().
	viewW, bodyH int
	gutterW      int // width of the frozen line-number column
	vbar, hbar   bool

	xOff, yOff int

	// active is the cell moved by arrow keys and set by mouse clicks.
	active Pos
	// hover is tracked independently: it follows the mouse pointer only.
	hover    Pos
	hasHover bool

	// colSel is a column selected by clicking its header. It is independent
	// of the active cell: selecting a column never moves the active cell.
	colSel    bool
	colSelIdx int

	drag drag // scrollbar thumb being dragged, if any

	originX, originY int // screen position of the table's top-left corner
	mouseX, mouseY   int
	hasMouse         bool
}

type Option func(*Model)

func WithColumns(c []Column) Option { return func(m *Model) { m.SetColumns(c) } }
func WithRows(r [][]string) Option  { return func(m *Model) { m.SetRows(r) } }
func WithStyles(s Styles) Option    { return func(m *Model) { m.SetStyles(s) } }

func New(opts ...Option) Model {
	m := Model{
		KeyMap: DefaultKeyMap(),
		Help:   help.New(),
	}
	m.SetStyles(DefaultStyles())
	for _, o := range opts {
		o(&m)
	}
	return m
}

// ---- data ----------------------------------------------------------------

var oneLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

func sanitize(rows [][]string) [][]string {
	out := make([][]string, len(rows))
	for i, r := range rows {
		nr := make([]string, len(r))
		for j, v := range r {
			nr[j] = oneLine.Replace(v)
		}
		out[i] = nr
	}
	return out
}

// FitColumns sizes columns to their content, clamped to [minW, maxW].
func FitColumns(headers []string, rows [][]string, minW, maxW int) []Column {
	cols := make([]Column, len(headers))
	for i, h := range headers {
		cols[i] = Column{Title: h, Width: max(minW, ansi.StringWidth(h))}
	}
	for _, r := range rows {
		for i, v := range r {
			if i >= len(cols) || cols[i].Width >= maxW {
				continue
			}
			cols[i].Width = max(cols[i].Width, ansi.StringWidth(oneLine.Replace(v)))
		}
	}
	for i := range cols {
		cols[i].Width = min(cols[i].Width, maxW)
	}
	return cols
}

func (m *Model) SetColumns(c []Column) {
	m.cols = c
	m.colStart = make([]int, len(c))
	m.colSel = false
	x := 0
	for i, col := range c {
		m.colStart[i] = x
		x += col.Width + 2*cellPad
	}
	m.totalW = x
	m.layout()
}

func (m *Model) SetRows(r [][]string) {
	m.rows = sanitize(r)
	m.active, m.hasHover = Pos{}, false
	m.layout()
}

func (m *Model) SetStyles(s Styles) {
	m.styles = s
	m.Help.Styles = s.Help
}

// SetSize gives the maximum area the table may occupy. The table shrinks to
// its content if it is smaller; see Width and Height.
func (m *Model) SetSize(w, h int) {
	m.maxW, m.maxH = max(w, 0), max(h, 0)
	m.layout()
	m.refreshHover()
}

// SetOrigin tells the table where its top-left corner is on screen, which is
// needed to translate mouse coordinates into cells.
func (m *Model) SetOrigin(x, y int) {
	m.originX, m.originY = x, y
	m.refreshHover()
}

// Width and Height are the table's rendered size (scrollbars included).
func (m Model) Width() int {
	if m.viewW <= 0 {
		return 0
	}
	return m.gutterW + m.viewW + b2i(m.vbar)
}

func (m Model) Height() int {
	if m.viewW <= 0 {
		return 0
	}
	return 1 + m.bodyH + b2i(m.hbar)
}

func (m Model) HelpView() string { return m.Help.View(m.KeyMap) }

// Active returns the active cell and whether there is one.
func (m Model) Active() (Pos, bool) { return m.active, len(m.rows) > 0 && len(m.cols) > 0 }

// SelectedColumn returns the column selected by clicking its header, if any.
func (m Model) SelectedColumn() (int, bool) { return m.colSelIdx, m.colSel }

func (m Model) SelectedRow() []string {
	if c, ok := m.Active(); ok {
		return m.rows[c.Row]
	}
	return nil
}

// ---- layout & scrolling --------------------------------------------------

func (m *Model) layout() {
	n := len(m.rows)
	bodyMax := max(m.maxH-1, 0) // header takes one line
	m.gutterW = len(strconv.Itoa(n)) + 2*cellPad
	availW := max(m.maxW-m.gutterW, 0) // width left for the scrolling columns

	hbar, vbar := false, false
	for range 3 {
		w := availW - b2i(vbar)
		h := bodyMax - b2i(hbar)
		nh, nv := m.totalW > w, n > h
		if nh == hbar && nv == vbar {
			break
		}
		hbar, vbar = nh, nv
	}
	// A horizontal bar needs at least one body line to be worth its row.
	hbar = hbar && bodyMax >= 2
	m.hbar, m.vbar = hbar, vbar
	m.viewW = max(min(m.totalW, availW-b2i(vbar)), 0)
	m.bodyH = max(min(n, bodyMax-b2i(hbar)), 0)
	m.clampOffsets()
}

func (m *Model) clampOffsets() {
	m.xOff = clamp(m.xOff, 0, max(m.totalW-m.viewW, 0))
	m.yOff = clamp(m.yOff, 0, max(len(m.rows)-m.bodyH, 0))
}

func (m *Model) scrollX(d int) { m.xOff += d; m.clampOffsets() }
func (m *Model) scrollY(d int) { m.yOff += d; m.clampOffsets() }

// ensureVisible scrolls the minimum amount needed to fully reveal the active
// cell. Horizontal scrolling is per character, never per column.
func (m *Model) ensureVisible() {
	c := m.active
	x0 := m.colStart[c.Col]
	x1 := x0 + m.cols[c.Col].Width + 2*cellPad
	switch {
	case x1-x0 >= m.viewW || x0 < m.xOff:
		m.xOff = x0
	case x1 > m.xOff+m.viewW:
		m.xOff = x1 - m.viewW
	}
	switch {
	case c.Row < m.yOff:
		m.yOff = c.Row
	case c.Row >= m.yOff+m.bodyH:
		m.yOff = c.Row - m.bodyH + 1
	}
	m.clampOffsets()
}

// jump is how far shift+up/down move: half a screen of rows.
func (m Model) jump() int { return max(m.bodyH/2, 1) }

func (m *Model) moveTo(row, col int) {
	if len(m.rows) == 0 || len(m.cols) == 0 {
		return
	}
	m.active = Pos{clamp(row, 0, len(m.rows)-1), clamp(col, 0, len(m.cols)-1)}
	m.ensureVisible()
}

// ---- mouse ---------------------------------------------------------------

func (m Model) inBounds(sx, sy int) bool {
	x, y := sx-m.originX, sy-m.originY
	return x >= 0 && y >= 0 && x < m.Width() && y < m.Height()
}

// cellAt maps a screen position to a data cell (header, scrollbars and empty
// space map to nothing).
func (m Model) cellAt(sx, sy int) (Pos, bool) {
	x, y := sx-m.originX-m.gutterW, sy-m.originY-1
	if x < 0 || y < 0 || x >= m.viewW || y >= m.bodyH {
		return Pos{}, false
	}
	row := m.yOff + y
	if row >= len(m.rows) {
		return Pos{}, false
	}
	return Pos{row, m.colAt(x)}, true
}

// colAt returns the column under viewport x.
func (m Model) colAt(x int) int {
	vx := x + m.xOff
	return max(sort.Search(len(m.colStart), func(i int) bool { return m.colStart[i] > vx })-1, 0)
}

// headerAt returns the column whose header is at a screen position.
func (m Model) headerAt(sx, sy int) (int, bool) {
	x, y := sx-m.originX-m.gutterW, sy-m.originY
	if y != 0 || x < 0 || x >= m.viewW || len(m.cols) == 0 {
		return 0, false
	}
	return m.colAt(x), true
}

func (m *Model) refreshHover() {
	m.hasHover = false
	if m.hasMouse && m.drag.axis == axisNone {
		m.hover, m.hasHover = m.cellAt(m.mouseX, m.mouseY)
	}
}

// ---- update --------------------------------------------------------------

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		a := m.active
		switch {
		case key.Matches(msg, m.KeyMap.Up):
			m.moveTo(a.Row-1, a.Col)
		case key.Matches(msg, m.KeyMap.Down):
			m.moveTo(a.Row+1, a.Col)
		case key.Matches(msg, m.KeyMap.Left):
			m.moveTo(a.Row, a.Col-1)
		case key.Matches(msg, m.KeyMap.Right):
			m.moveTo(a.Row, a.Col+1)
		case key.Matches(msg, m.KeyMap.JumpUp):
			m.moveTo(a.Row-m.jump(), a.Col)
		case key.Matches(msg, m.KeyMap.JumpDown):
			m.moveTo(a.Row+m.jump(), a.Col)
		case key.Matches(msg, m.KeyMap.Top):
			m.moveTo(0, a.Col)
		case key.Matches(msg, m.KeyMap.Bottom):
			m.moveTo(len(m.rows)-1, a.Col)
		case key.Matches(msg, m.KeyMap.RowStart):
			m.moveTo(a.Row, 0)
		case key.Matches(msg, m.KeyMap.RowEnd):
			m.moveTo(a.Row, len(m.cols)-1)
		case key.Matches(msg, m.KeyMap.ClearColumn):
			m.colSel = false
		case key.Matches(msg, m.KeyMap.ToggleHelp):
			m.Help.ShowAll = !m.Help.ShowAll
		}
		m.refreshHover()

	case tea.MouseMotionMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		switch {
		case m.drag.axis == axisNone:
		case msg.Button != tea.MouseLeft:
			m.drag = drag{} // button released outside the window
		case m.drag.axis == axisV:
			m.dragTo(msg.Y - m.originY - 1)
		default:
			m.dragTo(msg.X - m.originX - m.gutterW)
		}
		m.refreshHover()

	case tea.MouseReleaseMsg:
		m.drag = drag{}
		m.refreshHover()

	case tea.MouseClickMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		if msg.Button == tea.MouseLeft {
			if a, pos, ok := m.barAt(msg.X, msg.Y); ok {
				m.beginDrag(a, pos)
			} else if col, ok := m.headerAt(msg.X, msg.Y); ok {
				// Toggle whole-column selection; the active cell is untouched.
				m.colSel = !(m.colSel && m.colSelIdx == col)
				m.colSelIdx = col
			} else if c, ok := m.cellAt(msg.X, msg.Y); ok {
				m.moveTo(c.Row, c.Col)
				m.colSel = false
			}
		}
		m.refreshHover()

	case tea.MouseWheelMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		if !m.inBounds(msg.X, msg.Y) {
			break
		}
		// Shift (or Alt) + wheel scrolls horizontally, like web apps.
		horiz := msg.Mod&(tea.ModShift|tea.ModAlt) != 0
		switch msg.Button {
		case tea.MouseWheelUp:
			if horiz {
				m.scrollX(-wheelCols)
			} else {
				m.scrollY(-wheelRows)
			}
		case tea.MouseWheelDown:
			if horiz {
				m.scrollX(wheelCols)
			} else {
				m.scrollY(wheelRows)
			}
		case tea.MouseWheelLeft:
			m.scrollX(-wheelCols)
		case tea.MouseWheelRight:
			m.scrollX(wheelCols)
		}
		m.refreshHover()
	}
	return m, nil
}

// ---- view ----------------------------------------------------------------

func (m Model) View() string {
	if m.viewW <= 0 {
		return ""
	}
	lines := make([]string, 0, m.Height())

	header := m.gutter(-1) + m.renderLine(-1)
	if m.vbar {
		header += m.styles.Header.Render(" ")
	}
	lines = append(lines, header)

	vsb, _ := m.bar(axisV)
	vs, vl := vsb.thumb(m.yOff)
	vThumb := m.thumbStyle(axisV)
	for i := 0; i < m.bodyH; i++ {
		line := m.gutter(m.yOff+i) + m.renderLine(m.yOff+i)
		if m.vbar {
			if i >= vs && i < vs+vl {
				line += vThumb.Render(scrollChar)
			} else {
				line += m.styles.ScrollTrack.Render(scrollChar)
			}
		}
		lines = append(lines, line)
	}

	if m.hbar {
		// A terminal cell is about twice as tall as it is wide, so a full-height
		// bar looks twice as thick as the vertical one. Half blocks match it.
		hsb, _ := m.bar(axisH)
		hs, hl := hsb.thumb(m.xOff)
		track, thumb := thinStyle(m.styles.ScrollTrack), thinStyle(m.thumbStyle(axisH))
		bar := thinStyle(m.styles.Gutter).Render(strings.Repeat(hBarChar, m.gutterW)) + // the gutter doesn't scroll
			track.Render(strings.Repeat(hBarChar, hs)) +
			thumb.Render(strings.Repeat(hBarChar, hl)) +
			track.Render(strings.Repeat(hBarChar, m.viewW-hs-hl))
		if m.vbar {
			bar += track.Render(hBarChar)
		}
		lines = append(lines, bar)
	}
	return strings.Join(lines, "\n")
}

// gutter renders the frozen line-number cell for row r (-1 = header, blank).
func (m Model) gutter(r int) string {
	if r < 0 {
		return m.styles.Header.Render(strings.Repeat(" ", m.gutterW))
	}
	style := m.styles.Gutter
	if r == m.active.Row {
		style = m.styles.GutterActive
	}
	num := strconv.Itoa(r + 1)
	pad := strings.Repeat(" ", cellPad)
	return style.Render(pad + strings.Repeat(" ", m.gutterW-2*cellPad-len(num)) + num + pad)
}

// renderLine renders row r (-1 = header) cropped horizontally to the
// viewport. Only columns that intersect the viewport are rendered.
func (m Model) renderLine(r int) string {
	var sb strings.Builder
	first := -1
	for c := range m.cols {
		start := m.colStart[c]
		end := start + m.cols[c].Width + 2*cellPad
		if end <= m.xOff {
			continue
		}
		if start >= m.xOff+m.viewW {
			break
		}
		if first < 0 {
			first = start
		}
		sb.WriteString(m.renderCell(r, c))
	}
	if first < 0 {
		return ""
	}
	return ansi.Cut(sb.String(), m.xOff-first, m.xOff-first+m.viewW)
}

func (m Model) renderCell(r, c int) string {
	w := m.cols[c].Width
	var text string
	var style lipgloss.Style
	active := r >= 0 && m.active == (Pos{r, c})
	colSel := m.colSel && m.colSelIdx == c
	switch {
	case r < 0:
		text, style = m.cols[c].Title, m.styles.Header
		if colSel {
			style = m.styles.ColHeader
		}
	default:
		if c < len(m.rows[r]) {
			text = m.rows[r][c]
		}
		switch {
		case active:
			style = m.styles.Active
		case m.hasHover && m.hover == (Pos{r, c}):
			style = m.styles.Hover
		case colSel:
			style = m.styles.ColSelected
		case r%2 == 0:
			style = m.styles.Row
		default:
			style = m.styles.AltRow
		}
	}
	text = ansi.Truncate(text, w, ellipsis)
	body := text + strings.Repeat(" ", w-ansi.StringWidth(text))
	pad := strings.Repeat(" ", cellPad)

	// Accent bar: replaces the first padding cell of the active cell.
	if active && m.styles.ActiveEdge != "" {
		edge := style.Foreground(m.styles.EdgeColor).Render(m.styles.ActiveEdge)
		return edge + style.Render(pad[1:]+body+pad)
	}
	return style.Render(pad + body + pad)
}

func (m Model) thumbStyle(a axis) lipgloss.Style {
	if m.drag.axis == a {
		return m.styles.ScrollThumbActive
	}
	return m.styles.ScrollThumb
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
