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
	cellPad     = 1 // spaces on each side of a cell's content
	wheelRows   = 3 // rows per vertical wheel tick
	wheelCols   = 6 // characters per horizontal wheel tick
	minThumb    = 1
	ellipsis    = "…"
	placeholder = "…" // shown in cells whose row has not loaded yet
	scrollChar  = " "
	hBarChar    = "▀" // upper half block: hugs the table, spare half goes below
)

type Column struct {
	Title string
	Width int // content width, excluding padding

	// Optional metadata, shown in the header and used for alignment.
	Label    string  // type label, e.g. "uuid" or "string[]"
	Key      KeyKind // primary/foreign key glyph
	Sortable bool    // shows a sort arrow (also needs SetMaxSortKeys > 0)
	Align    Align   // AlignRight for numbers
}

// Pos addresses one cell of the data grid (row and column index).
type Pos struct{ Row, Col int }

type Model struct {
	KeyMap KeyMap
	Help   help.Model

	styles Styles
	paints *paintCache // escape sequences for the cell styles, shared by copies
	cols   []Column
	data   Data

	colStart []int // x of each column on the virtual canvas
	totalW   int   // width of the virtual canvas

	maxW, maxH int // bounds given by the parent

	// Computed by layout().
	viewW, bodyH int
	fillW        int // width to the right of the last column that is painted like a continuation of its rows
	gutterW      int // width of the frozen line-number column
	vbar, hbar   bool

	xOff, yOff int

	// active is the cell moved by arrow keys and set by mouse clicks.
	active Pos
	// hover is tracked independently: it follows the mouse pointer only.
	hover    Pos
	hasHover bool

	sort    []SortKey // what the data is currently sorted by (display only)
	maxSort int       // how many columns may be sorted at once; 0 = sorting off

	// hdrHover is the header under the pointer (it reveals the idle sort arrow).
	hdrHover bool
	hdrCol   int

	// colSel is a column selected by clicking its header. It is independent
	// of the active cell: selecting a column never moves the active cell.
	colSel    bool
	colSelIdx int

	// natural holds the widths SetColumns was given. With fit on, the columns are
	// squeezed to the room there is (see SetFit); with it off, they are natural.
	natural  []int
	fit      bool
	squeezed bool // the widths in cols differ from natural

	// rowMode highlights the whole active row instead of one cell, and makes left
	// and right scroll sideways (there is no cell cursor to move).
	rowMode bool

	// sel is a selection in progress (v or V) and anchor where it began; the other
	// corner is the active cell.
	sel    selMode
	anchor Pos

	drag      drag // scrollbar thumb being dragged, if any
	pressed   bool // the left button went down on a cell: moving with it held selects
	pressCell Pos  // that cell

	originX, originY int // screen position of the table's top-left corner
	mouseX, mouseY   int
	hasMouse         bool
}

type Option func(*Model)

func WithColumns(c []Column) Option { return func(m *Model) { m.SetColumns(c) } }
func WithRows(r [][]string) Option  { return func(m *Model) { m.SetData(NewStaticData(r)) } }
func WithData(d Data) Option        { return func(m *Model) { m.SetData(d) } }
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

// FitColumns sizes columns to fit their header (glyph, name, type label and
// arrow) and the sample rows, clamped to [minW, maxW]. Other column fields are
// kept as given.
func FitColumns(cols []Column, rows [][]string, minW, maxW int) []Column {
	out := make([]Column, len(cols))
	copy(out, cols)
	for i := range out {
		out[i].Width = max(minW, headerNaturalWidth(out[i]))
	}
	for _, r := range rows {
		for i, v := range r {
			if i >= len(out) || out[i].Width >= maxW {
				continue
			}
			out[i].Width = max(out[i].Width, ansi.StringWidth(oneLine.Replace(v)))
		}
	}
	for i := range out {
		out[i].Width = min(out[i].Width, maxW)
	}
	return out
}

func (m *Model) SetColumns(c []Column) {
	m.cols = append([]Column(nil), c...)
	m.natural = make([]int, len(c))
	for i, col := range c {
		m.natural[i] = col.Width
	}
	m.squeezed = false
	m.colStart = make([]int, len(c))
	m.colSel = false
	m.measure()
	m.layout()
}

// measure works out where each column starts from the widths in cols.
func (m *Model) measure() {
	x := 0
	for i, col := range m.cols {
		m.colStart[i] = x
		x += col.Width + 2*cellPad
	}
	m.totalW = x
}

// squeezeFloor is the narrowest a column is squeezed to; one that is already
// narrower is left alone.
const squeezeFloor = 8

// SetFit turns column squeezing on or off. With it on, the widest columns lose
// width, a cell at a time, until the row fits the room the table has, but never
// below squeezeFloor; what still does not fit scrolls sideways. Off, the columns
// are their natural widths again. It is for a table that has been given less room
// on purpose (the JSON viewer open beside it), not for a terminal that is merely
// narrow.
func (m *Model) SetFit(on bool) {
	if m.fit == on {
		return
	}
	m.fit = on
	m.layout()
}

// fitTo applies or lifts the squeeze for avail cells of room.
func (m *Model) fitTo(avail int) {
	if !m.fit && !m.squeezed {
		return
	}
	w := append([]int(nil), m.natural...)
	if m.fit && avail > 0 {
		total := 0
		for _, x := range w {
			total += x + 2*cellPad
		}
		for total > avail {
			widest := -1
			for i, x := range w {
				if x > squeezeFloor && (widest < 0 || x > w[widest]) {
					widest = i
				}
			}
			if widest < 0 {
				break
			}
			w[widest]--
			total--
		}
	}
	changed, differs := false, false
	for i := range m.cols {
		if m.cols[i].Width != w[i] {
			m.cols[i].Width, changed = w[i], true
		}
		differs = differs || w[i] != m.natural[i]
	}
	m.squeezed = differs
	if changed {
		m.measure()
	}
}

// SetRowMode makes the whole active row the highlighted thing (see rowMode).
func (m *Model) SetRowMode(on bool) {
	m.rowMode = on
	m.refreshHover()
}

// RowMode reports whether row highlighting is on.
func (m Model) RowMode() bool { return m.rowMode }

// SetData replaces the data the table shows and resets the cursor.
func (m *Model) SetData(d Data) {
	m.data = d
	m.active, m.hasHover = Pos{}, false
	m.sel = selNone
	m.xOff, m.yOff = 0, 0
	m.layout()
}

// SetRows is shorthand for SetData(NewStaticData(rows)).
func (m *Model) SetRows(rows [][]string) { m.SetData(NewStaticData(rows)) }

// rowCount is the current number of rows (0 without data).
func (m Model) rowCount() int {
	if m.data == nil {
		return 0
	}
	n, _ := m.data.Len()
	return n
}

// rowBase is the number of rows before the first row of the data (0 unless the
// data implements Numbered).
func (m Model) rowBase() int {
	if n, ok := m.data.(Numbered); ok {
		return n.RowBase()
	}
	return 0
}

// ToTop moves the active cell to the first row and scrolls to the top, keeping
// the active column, the horizontal scroll and any selected column. Use it
// after switching pages.
func (m *Model) ToTop() {
	m.sel = selNone // the rows it covered are not the rows on screen any more
	m.active.Row = 0
	m.yOff = 0
	m.refreshHover()
}

// Goto moves the active cell, scrolling it into view (a no-op without rows).
func (m *Model) Goto(row, col int) {
	m.moveTo(row, col)
	if m.rowCount() > 0 && len(m.cols) > 0 {
		m.revealColumn() // an explicit jump shows the column even in row mode
	}
	m.refreshHover()
}

// RowCount returns the number of rows and whether that figure is exact.
func (m Model) RowCount() (n int, exact bool) {
	if m.data == nil {
		return 0, true
	}
	return m.data.Len()
}

// row returns row r of the data.
func (m Model) row(r int) ([]Cell, bool) {
	if m.data == nil {
		return nil, false
	}
	return m.data.Row(r)
}

// Prefetch asks the data for the rows currently on screen. Call it after
// every message (it is cheap when everything is already loaded) and return
// the result from your Update.
func (m Model) Prefetch() tea.Cmd {
	if m.data == nil || m.bodyH <= 0 {
		return nil
	}
	return m.data.Want(m.yOff, min(m.yOff+m.bodyH, m.rowCount()))
}

func (m *Model) SetStyles(s Styles) {
	m.styles = s
	m.paints = newPaintCache()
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
	return m.gutterW + m.viewW + m.fillW + b2i(m.vbar)
}

func (m Model) Height() int {
	if m.viewW <= 0 {
		return 0
	}
	return 1 + m.bodyH + b2i(m.hbar)
}

// Active returns the active cell and whether there is one.
func (m Model) Active() (Pos, bool) { return m.active, m.rowCount() > 0 && len(m.cols) > 0 }

// SelectedColumn returns the column selected by clicking its header, if any.
func (m Model) SelectedColumn() (int, bool) { return m.colSelIdx, m.colSel }

// SelectedRowIndex is the active cell's row (0 when there are no rows).
func (m Model) SelectedRowIndex() int { return m.active.Row }

// SelectedRow returns the active cell's row, if it has been loaded.
func (m Model) SelectedRow() ([]Cell, bool) {
	if c, ok := m.Active(); ok {
		return m.row(c.Row)
	}
	return nil, false
}

// ---- layout & scrolling --------------------------------------------------

func (m *Model) layout() {
	n := m.rowCount()
	bodyMax := max(m.maxH-1, 0) // header takes one line
	m.gutterW = len(strconv.Itoa(m.rowBase()+n)) + 2*cellPad
	availW := max(m.maxW-m.gutterW, 0) // width left for the scrolling columns

	// The bottom strip is a footer: always drawn when there is room for it
	// (a body line plus the strip), whether or not there is anything to scroll.
	hbar := bodyMax >= 2
	vbar := n > bodyMax-b2i(hbar)
	m.hbar, m.vbar = hbar, vbar
	m.fitTo(availW - b2i(vbar))
	m.viewW = max(min(m.totalW, availW-b2i(vbar)), 0)
	// When the columns do not fill the pane, the space after the last one is painted
	// like the rows and the header, as if that column simply went on (it is not part of
	// the column: hover, clicks and the sort arrow stay within its real width).
	m.fillW = 0
	if m.viewW > 0 {
		m.fillW = max(availW-b2i(vbar)-m.viewW, 0)
	}
	// The body fills the pane even when there are fewer rows than room, so the
	// horizontal scrollbar stays at the bottom, where the footer is, instead of
	// riding along under the last row.
	m.bodyH = max(bodyMax-b2i(hbar), 0)
	m.clampOffsets()
}

func (m *Model) clampOffsets() {
	m.xOff = clamp(m.xOff, 0, max(m.totalW-m.viewW, 0))
	m.yOff = clamp(m.yOff, 0, max(m.rowCount()-m.bodyH, 0))
}

func (m *Model) scrollX(d int) { m.xOff += d; m.clampOffsets() }
func (m *Model) scrollY(d int) { m.yOff += d; m.clampOffsets() }

// ensureVisible scrolls the minimum amount needed to fully reveal the active
// cell. Horizontal scrolling is per character, never per column.
func (m *Model) ensureVisible() {
	c := m.active
	if !m.rowMode { // in row mode there is no cell cursor to follow sideways
		m.revealColumn()
	}
	switch {
	case c.Row < m.yOff:
		m.yOff = c.Row
	case c.Row >= m.yOff+m.bodyH:
		m.yOff = c.Row - m.bodyH + 1
	}
	m.clampOffsets()
}

// revealColumn scrolls sideways the minimum needed to show the active cell's column.
func (m *Model) revealColumn() {
	c := m.active
	x0 := m.colStart[c.Col]
	x1 := x0 + m.cols[c.Col].Width + 2*cellPad
	switch {
	case x1-x0 >= m.viewW || x0 < m.xOff:
		m.xOff = x0
	case x1 > m.xOff+m.viewW:
		m.xOff = x1 - m.viewW
	}
	m.clampOffsets()
}

// jump is how far shift+up/down move: half a screen of rows.
func (m Model) jump() int { return max(m.bodyH/2, 1) }

func (m *Model) moveTo(row, col int) {
	if m.rowCount() == 0 || len(m.cols) == 0 {
		return
	}
	m.active = Pos{clamp(row, 0, m.rowCount()-1), clamp(col, 0, len(m.cols)-1)}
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
	if row >= m.rowCount() {
		return Pos{}, false
	}
	return Pos{row, m.colAt(x)}, true
}

// colAt returns the column under viewport x.
func (m Model) colAt(x int) int {
	vx := x + m.xOff
	return max(sort.Search(len(m.colStart), func(i int) bool { return m.colStart[i] > vx })-1, 0)
}

func (m *Model) refreshHover() {
	m.hasHover, m.hdrHover = false, false
	if m.hasMouse && m.drag.axis == axisNone {
		m.hover, m.hasHover = m.cellAt(m.mouseX, m.mouseY)
		m.hdrCol, _, m.hdrHover = m.headerZone(m.mouseX, m.mouseY)
	}
}

// ---- update --------------------------------------------------------------

// dragSelect extends a selection started by pressing the left button on a cell, as
// v (or V while the JSON viewer is open) with the arrow keys would. Outside the
// body the pointer counts as one row or column past the edge, so dragging off the
// edge scrolls as the pointer moves.
func (m *Model) dragSelect(sx, sy int) {
	if m.rowCount() == 0 || len(m.cols) == 0 {
		return
	}
	x, y := sx-m.originX-m.gutterW, sy-m.originY-1
	c := Pos{clamp(m.yOff+y, 0, m.rowCount()-1), m.colAt(x)}
	if m.sel == selNone {
		if c == m.pressCell {
			return // not dragged yet
		}
		m.sel, m.anchor = selCells, m.pressCell
		if m.rowMode {
			m.sel = selRows
		}
		m.colSel = false
	}
	m.moveTo(c.Row, c.Col)
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		// Ctrl is often held by habit while arrowing about: ctrl+arrow is just the
		// arrow. (shift+arrow keeps its own meaning, and alt+arrow belongs to the shell.)
		if msg.Mod&tea.ModCtrl != 0 && msg.Mod&(tea.ModShift|tea.ModAlt) == 0 {
			switch msg.Code {
			case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight:
				msg.Mod &^= tea.ModCtrl
			}
		}
		if c, ok := m.handleSelectKey(msg); ok {
			return m, c
		}
		if c, ok := m.handleSortKey(msg); ok {
			return m, c
		}
		a := m.active
		if m.rowMode {
			switch {
			case key.Matches(msg, m.KeyMap.Left):
				m.scrollX(-wheelCols)
				return m, nil
			case key.Matches(msg, m.KeyMap.Right):
				m.scrollX(wheelCols)
				return m, nil
			case key.Matches(msg, m.KeyMap.RowStart):
				m.scrollX(-m.totalW)
				return m, nil
			case key.Matches(msg, m.KeyMap.RowEnd):
				m.scrollX(m.totalW)
				return m, nil
			}
		}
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
			m.moveTo(m.rowCount()-1, a.Col)
		case key.Matches(msg, m.KeyMap.RowStart):
			m.moveTo(a.Row, 0)
		case key.Matches(msg, m.KeyMap.RowEnd):
			m.moveTo(a.Row, len(m.cols)-1)
		case key.Matches(msg, m.KeyMap.ClearColumn):
			m.colSel = false
			m.sel = selNone
		}
		m.refreshHover()

	case tea.MouseMotionMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		switch {
		case m.drag.axis == axisNone:
			if m.pressed && msg.Button != tea.MouseLeft {
				m.pressed = false
			} else if m.pressed {
				m.dragSelect(msg.X, msg.Y)
			}
		case msg.Button != tea.MouseLeft:
			m.drag = drag{} // button released outside the window
		case m.drag.axis == axisV:
			m.dragTo(msg.Y - m.originY - 1)
		default:
			m.dragTo(msg.X - m.originX - m.gutterW)
		}
		m.refreshHover()

	case tea.MouseReleaseMsg:
		m.drag, m.pressed = drag{}, false
		m.refreshHover()

	case tea.MouseClickMsg:
		m.mouseX, m.mouseY, m.hasMouse = msg.X, msg.Y, true
		switch msg.Button {
		case tea.MouseRight:
			// Right-click on an arrow takes that column out of the sort: the way
			// back to the source's own order, which the two arrows can't express.
			if col, arrow, ok := m.headerZone(msg.X, msg.Y); ok && arrow {
				if keys, changed := withoutSort(m.sort, col); changed {
					cmd = func() tea.Msg { return SortMsg{Keys: keys} }
				}
			}
		case tea.MouseLeft:
			if a, pos, ok := m.barAt(msg.X, msg.Y); ok {
				m.beginDrag(a, pos)
			} else if col, arrow, ok := m.headerZone(msg.X, msg.Y); ok {
				if arrow {
					// The arrow sorts. Shift or alt edits a multi-column sort.
					add := msg.Mod&(tea.ModShift|tea.ModAlt) != 0
					if keys, changed := nextSort(m.sort, col, add, m.maxSort); changed {
						cmd = func() tea.Msg { return SortMsg{Keys: keys} }
					}
				} else {
					// Anywhere else toggles whole-column selection; the active cell is untouched.
					m.colSel = !(m.colSel && m.colSelIdx == col)
					m.colSelIdx = col
				}
			} else if c, ok := m.cellAt(msg.X, msg.Y); ok {
				m.sel = selNone // a click ends a selection and lands where it points
				m.moveTo(c.Row, c.Col)
				m.colSel = false
				m.pressed, m.pressCell = true, c // moving with the button held selects from here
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
	return m, cmd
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
		var line string
		if m.yOff+i < m.rowCount() {
			line = m.gutter(m.yOff+i) + m.renderLine(m.yOff+i)
		} else {
			line = m.emptyLine() // past the last row: nothing, but the pane is still there
		}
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
		track, thumb := m.thinStyle(m.styles.ScrollTrack), m.thinStyle(m.thumbStyle(axisH))
		if !hsb.scrollable() {
			hs, hl = m.viewW, 0 // nothing to scroll: just the empty track
		}
		bar := strip(m.thinStyle(m.styles.Gutter), m.gutterW) + // the gutter doesn't scroll
			strip(track, hs) + strip(thumb, hl) + strip(track, m.viewW+m.fillW-hs-hl)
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
	if r == m.active.Row || m.rowSelected(r) {
		style = m.styles.GutterActive
	}
	num := strconv.Itoa(m.rowBase() + r + 1)
	pad := strings.Repeat(" ", cellPad)
	return style.Render(pad + strings.Repeat(" ", m.gutterW-2*cellPad-len(num)) + num + pad)
}

// renderLine renders row r (-1 = header) cropped horizontally to the
// viewport. Only columns that intersect the viewport are rendered.
func (m Model) renderLine(r int) string {
	var sb strings.Builder
	var cells []Cell
	loaded := false
	if r >= 0 {
		cells, loaded = m.row(r) // once per line, not once per cell
	}
	lo, hi := m.xOff, m.xOff+m.viewW
	any := false
	for c := range m.cols {
		start := m.colStart[c]
		end := start + m.cols[c].Width + 2*cellPad
		if end <= lo {
			continue
		}
		if start >= hi {
			break
		}
		any = true
		cell := m.renderCellIn(cells, loaded, r, c)
		// Only the cells at the two edges can stick out of the viewport; cutting
		// just those is far cheaper than cutting the whole line.
		if start < lo || end > hi {
			cell = ansi.Cut(cell, max(lo-start, 0), min(hi, end)-start)
		}
		sb.WriteString(cell)
	}
	if !any {
		return ""
	}
	if m.fillW > 0 {
		sb.WriteString(m.fill(r))
	}
	return sb.String()
}

// emptyLine is a body line below the last row: nothing is drawn, so whatever the
// host paints behind the table (the empty bench colour) shows, as it always did
// below the rows.
func (m Model) emptyLine() string { return spaces(m.gutterW + m.viewW + m.fillW) }

// fill paints the space after the last column for line r (-1 = header) as if the row
// colour simply went on: the header's, or the even/odd row colour. Highlights (the
// active cell or row, a selection) stay within the real columns.
func (m Model) fill(r int) string {
	if r < 0 {
		return m.styles.Header.Render(spaces(m.fillW))
	}
	base := lookRow
	if r%2 != 0 {
		base = lookAltRow
	}
	return m.paints.get(m.styles, base, fgNone).wrap(spaces(m.fillW))
}

// renderCell renders one cell, reading its row from the data.
func (m Model) renderCell(r, c int) string {
	var cells []Cell
	loaded := false
	if r >= 0 {
		cells, loaded = m.row(r)
	}
	return m.renderCellIn(cells, loaded, r, c)
}

// renderCellIn renders cell (r, c) given its already-fetched row. Row -1 is
// the header; rows that are not loaded yet draw a placeholder.
func (m Model) renderCellIn(cells []Cell, loaded bool, r, c int) string {
	if r < 0 {
		return m.renderHeaderCell(c)
	}
	w := m.cols[c].Width
	var text string
	null := false
	switch {
	case !loaded:
		text = placeholder
	case c < len(cells) && cells[c].Null:
		text, null = nullText, true
	case c < len(cells):
		text = cells[c].Text
	}

	active := m.active == (Pos{r, c})
	if m.rowMode {
		active = r == m.active.Row // the whole row is the highlighted thing
	}
	selected := !active && m.inSelection(r, c)
	var base lookBase
	switch {
	case active:
		base = lookActive
	case selected:
		base = lookSelected
	case m.hasHover && m.hover == (Pos{r, c}):
		base = lookHover
	case m.colSel && m.colSelIdx == c:
		base = lookColSelected
	case r%2 == 0:
		base = lookRow
	default:
		base = lookAltRow
	}
	fg := fgNone
	switch {
	case !loaded:
		fg = fgPlaceholder
	case null && !active:
		fg = fgNull
	case !active && !selected:
		if mt, ok := m.data.(Matcher); ok && mt.Matches(text) {
			fg = fgMatch // this is what the filter matched
		}
	}

	text, tw := fitText(text, w)
	gap := spaces(w - tw)
	var cell string
	if m.cols[c].Align == AlignRight && loaded && !null {
		cell = " " + gap + text + " "
	} else {
		cell = " " + text + gap + " "
	}

	// Accent bar: replaces the first padding cell of the active cell.
	if active && m.styles.ActiveEdge != "" && (!m.rowMode || c == 0) {
		style := m.styles.lookStyle(base, fg)
		edge := style.Foreground(m.styles.EdgeColor).Render(m.styles.ActiveEdge)
		return edge + style.Render(cell[1:])
	}
	return m.paints.get(m.styles, base, fg).wrap(cell)
}

// strip renders n half-block cells in style s ("" for n <= 0, so no empty
// escape sequences are emitted).
func strip(s lipgloss.Style, n int) string {
	if n <= 0 {
		return ""
	}
	return s.Render(strings.Repeat(hBarChar, n))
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
