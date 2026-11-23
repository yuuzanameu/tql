// Package editor is the query editor: a small text buffer with Vim's modal editing.
// It is deliberately a subset (the commands that matter for a few lines of SQL),
// written for this program instead of embedding Neovim, so that the buffer, the
// colours and, later, completion all belong to us.
//
// What is here: Normal and Insert modes; the motions h j k l w W b B e E 0 ^ $ gg G
// { } % f F t T ; , with counts; the operators d c y > < over any of them; x X D C s S
// Y J r ~ p P u ctrl+r i a I A o O; hybrid line numbers and a cursor line (as the
// author's Neovim has); soft wrapping; autoindent; and persistent-in-session undo.
// Not yet: Visual mode, text objects, search, dot repeat and the colon commands.
package editor

import (
	"image/color"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/theme"
)

// Mode is what the keys mean.
type Mode int

const (
	Normal Mode = iota
	Insert
)

// Name is how the mode is shown ("NORMAL").
func (m Mode) Name() string {
	if m == Insert {
		return "INSERT"
	}
	return "NORMAL"
}

const (
	tabStop    = 4 // Tab inserts spaces up to the next multiple of this
	shiftWidth = 2 // > and < move a line by this many spaces
	maxUndo    = 500
)

// Pos is a place in the buffer: a line and a rune index in it.
type Pos struct{ Row, Col int }

type snapshot struct {
	lines    [][]rune
	row, col int
}

type register struct {
	lines    [][]rune // the text; one entry per line
	linewise bool
}

// Model is the editor.
type Model struct {
	lines    [][]rune
	row, col int
	want     int // the column j and k try to keep, in cells
	mode     Mode
	focused  bool
	width    int
	height   int
	top      int // the first display row shown

	// A command in progress: counts and the keys typed so far.
	count1  int      // the count typed before the operator (or the command)
	count2  int      // the count typed after the operator
	pending []string // keys typed so far that wait for more (d, then g, then g)

	lastFind struct {
		kind string // "f", "F", "t" or "T"
		ch   rune
	}
	lang      string   // the Chroma lexer used for colours ("" or unknown: generic SQL)
	hl        *hlCache // the colours of the text, worked out when it last changed
	repeating bool     // a ; or , is running (t and T must not stay put)
	reg       register
	undo      []snapshot
	redo      []snapshot
	wasCmd    bool // the last key started a change that insert mode continues (one undo unit)
}

// New returns an empty editor, in Insert mode: a new query is typed into at once.
func New() Model {
	return Model{lines: [][]rune{{}}, mode: Insert, width: 40, height: 5, lang: "sql", hl: &hlCache{}}
}

// ---- the buffer as text -------------------------------------------------------------

// Value is the text.
func (m Model) Value() string {
	parts := make([]string, len(m.lines))
	for i, l := range m.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// SetValue replaces the text, clears the undo history and puts the cursor at the end.
func (m *Model) SetValue(s string) {
	m.lines = splitLines(s)
	m.undo, m.redo = nil, nil
	m.row = len(m.lines) - 1
	m.col = len(m.lines[m.row])
	m.clamp()
	m.setWant()
}

func splitLines(s string) [][]rune {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabStop))
	parts := strings.Split(s, "\n")
	out := make([][]rune, len(parts))
	for i, p := range parts {
		out[i] = []rune(p)
	}
	return out
}

// Mode is the current mode.
func (m Model) Mode() Mode { return m.mode }

// Cursor is the cursor's line and rune index.
func (m Model) Cursor() Pos { return Pos{m.row, m.col} }

// Lines is how many lines there are.
func (m Model) Lines() int { return len(m.lines) }

// SetSize sets the size of the view in cells.
func (m *Model) SetSize(w, h int) {
	m.width, m.height = max(w, 1), max(h, 1)
	m.scroll()
}

// SetFocused says whether the editor has the keyboard (it draws no cursor otherwise).
func (m *Model) SetFocused(f bool) { m.focused = f }

// Focused reports it.
func (m Model) Focused() bool { return m.focused }

// ---- small helpers -----------------------------------------------------------------------

func (m *Model) line() []rune { return m.lines[m.row] }

func (m *Model) clamp() {
	m.row = min(max(m.row, 0), len(m.lines)-1)
	n := len(m.lines[m.row])
	limit := n
	if m.mode == Normal {
		limit = max(n-1, 0)
	}
	m.col = min(max(m.col, 0), limit)
}

func (m *Model) setWant() { m.want = m.cellCol(m.row, m.col) }

func rw(r rune) int {
	if r < 0x7f {
		return 1
	}
	return ansi.StringWidth(string(r))
}

// cellCol is the display column of rune index col in line row.
func (m Model) cellCol(row, col int) int {
	w := 0
	for i := 0; i < col && i < len(m.lines[row]); i++ {
		w += rw(m.lines[row][i])
	}
	return w
}

// colAtCell is the rune index of the character covering display column cell.
func (m Model) colAtCell(row, cell int) int {
	w := 0
	for i, r := range m.lines[row] {
		if w+rw(r) > cell {
			return i
		}
		w += rw(r)
	}
	return len(m.lines[row])
}

func copyLines(ls [][]rune) [][]rune {
	out := make([][]rune, len(ls))
	for i, l := range ls {
		out[i] = append([]rune(nil), l...)
	}
	return out
}

func (m *Model) checkpoint() {
	m.undo = append(m.undo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	if len(m.undo) > maxUndo {
		m.undo = m.undo[1:]
	}
	m.redo = nil
}

func (m *Model) restore(s snapshot) {
	m.lines, m.row, m.col = copyLines(s.lines), s.row, s.col
	m.clamp()
	m.setWant()
}

func (m *Model) undoOne() {
	if len(m.undo) == 0 {
		return
	}
	m.redo = append(m.redo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	s := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.restore(s)
}

func (m *Model) redoOne() {
	if len(m.redo) == 0 {
		return
	}
	m.undo = append(m.undo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	s := m.redo[len(m.redo)-1]
	m.redo = m.redo[:len(m.redo)-1]
	m.restore(s)
}

func firstNonBlank(l []rune) int {
	for i, r := range l {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return max(len(l)-1, 0)
}

func indentOf(l []rune) []rune {
	i := 0
	for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	return append([]rune(nil), l[:i]...)
}

// ---- viewing --------------------------------------------------------------------------------

var (
	bg        = lipgloss.NewStyle().Background(theme.Content)
	textSty   = bg.Foreground(lipgloss.Color("#B5C0C0"))
	lineNumSt = bg.Foreground(lipgloss.Color("#3F6671"))
	curNumSt  = bg.Bold(true).Foreground(lipgloss.Color("#93A1A1"))
	cursorLn  = lipgloss.Color("#053541") // the cursor line, a shade lighter than the pane
)

// seg is one display row: runes [from, to) of a line.
type seg struct{ row, from, to int }

func (m Model) gutterW() int { return max(len(strconv.Itoa(len(m.lines))), 2) + 2 }

func (m Model) textW() int { return max(m.width-m.gutterW(), 1) }

// segments wraps every line to the text width.
func (m Model) segments() []seg {
	tw := m.textW()
	var out []seg
	for r, l := range m.lines {
		if len(l) == 0 {
			out = append(out, seg{r, 0, 0})
			continue
		}
		start, w := 0, 0
		for i, ch := range l {
			cw := rw(ch)
			if w+cw > tw && i > start {
				out = append(out, seg{r, start, i})
				start, w = i, 0
			}
			w += cw
		}
		out = append(out, seg{r, start, len(l)})
	}
	return out
}

// cursorRow is the display row the cursor is on.
func (m Model) cursorRow(segs []seg) int {
	for i, s := range segs {
		if s.row != m.row {
			continue
		}
		last := i+1 >= len(segs) || segs[i+1].row != m.row
		if m.col >= s.from && (m.col < s.to || last) {
			return i
		}
	}
	return 0
}

// scroll keeps the cursor on screen.
func (m *Model) scroll() {
	segs := m.segments()
	cr := m.cursorRow(segs)
	if cr < m.top {
		m.top = cr
	}
	if cr >= m.top+m.height {
		m.top = cr - m.height + 1
	}
	m.top = min(max(m.top, 0), max(len(segs)-m.height, 0))
}

// View draws exactly height lines of width cells.
func (m Model) View() string {
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.top
	if cr < top {
		top = cr
	}
	if cr >= top+m.height {
		top = cr - m.height + 1
	}
	top = min(max(top, 0), max(len(segs)-m.height, 0))
	gw := m.gutterW()
	cats := m.categories()
	out := make([]string, 0, m.height)
	for y := 0; y < m.height; y++ {
		i := top + y
		if i >= len(segs) {
			out = append(out, bg.Render(strings.Repeat(" ", m.width)))
			continue
		}
		s := segs[i]
		onCursorLine := s.row == m.row
		var lineBG color.Color = lipgloss.Color(theme.HexContent)
		if onCursorLine && m.focused {
			lineBG = cursorLn
		}
		var b strings.Builder
		b.WriteString(m.gutter(s, onCursorLine, lineBG, gw))
		used := 0
		text := m.lines[s.row]
		var run strings.Builder
		cur := catText
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(palette[cur].Background(lineBG).Render(run.String()))
				run.Reset()
			}
		}
		var rowCats []cat
		if cats != nil && s.row < len(cats) {
			rowCats = cats[s.row]
		}
		for c := s.from; c < s.to; c++ {
			k := catText
			if c < len(rowCats) {
				k = rowCats[c]
			}
			if k != cur {
				flush()
				cur = k
			}
			run.WriteRune(text[c])
			used += rw(text[c])
		}
		flush()
		if pad := m.width - gw - used; pad > 0 {
			b.WriteString(textSty.Background(lineBG).Render(strings.Repeat(" ", pad)))
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n")
}

// CursorCell is where the cursor is, in cells from the top left of the view (ok is
// false when it is scrolled out of sight or the editor does not have the keyboard). The
// editor draws no cursor of its own: the program puts the terminal's real cursor there,
// a bar in Insert mode and a block in Normal mode, as Neovim does.
func (m Model) CursorCell() (x, y int, ok bool) {
	if !m.focused {
		return 0, 0, false
	}
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.top
	if cr < top {
		top = cr
	}
	if cr >= top+m.height {
		top = cr - m.height + 1
	}
	top = min(max(top, 0), max(len(segs)-m.height, 0))
	s := segs[cr]
	w := 0
	for c := s.from; c < m.col && c < s.to; c++ {
		w += rw(m.lines[s.row][c])
	}
	return min(m.gutterW()+w, m.width-1), cr - top, true
}

// gutter is the line number column: relative numbers, the cursor's line absolute
// (Neovim's number + relativenumber), on the first display row of a line only.
func (m Model) gutter(s seg, onCursorLine bool, lineBG color.Color, gw int) string {
	st := lineNumSt.Background(lineBG)
	if onCursorLine {
		st = curNumSt.Background(lineBG)
	}
	text := strings.Repeat(" ", gw)
	if s.from == 0 {
		var n string
		if onCursorLine {
			n = strconv.Itoa(s.row + 1)
			text = " " + n + strings.Repeat(" ", max(gw-2-len(n), 0)) + " "
		} else {
			d := s.row - m.row
			if d < 0 {
				d = -d
			}
			n = strconv.Itoa(d)
			text = " " + strings.Repeat(" ", max(gw-2-len(n), 0)) + n + " "
		}
	}
	return st.Render(text)
}

// Click puts the cursor where the cell (x, y), relative to the view, is.
func (m *Model) Click(x, y int) {
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.top
	if cr < top {
		top = cr
	}
	if cr >= top+m.height {
		top = cr - m.height + 1
	}
	top = min(max(top, 0), max(len(segs)-m.height, 0))
	i := min(max(top+y, 0), len(segs)-1)
	s := segs[i]
	cell := max(x-m.gutterW(), 0)
	w, col := 0, s.from
	for c := s.from; c < s.to; c++ {
		if w+rw(m.lines[s.row][c]) > cell {
			break
		}
		w += rw(m.lines[s.row][c])
		col = c + 1
	}
	if col >= s.to && s.to > s.from && m.mode == Normal {
		col = s.to - 1
	}
	m.row, m.col = s.row, col
	m.clamp()
	m.setWant()
	m.resetPending()
}
