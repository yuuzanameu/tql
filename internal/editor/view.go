package editor

import (
	"image/color"
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/yuuzanameu/tql/internal/theme"
)

var (
	selBG   = lipgloss.Color("#1F5766") // the Visual selection
	matchBG = lipgloss.Color("#5C4A00") // a search match
	msgSty  = bg.Foreground(lipgloss.Color("#E5A15B"))
	promptS = bg.Foreground(lipgloss.Color("#B5C0C0"))
)

// rows is how many rows show text: the search prompt takes the last one while it is open.
func (m Model) rows() int {
	if m.cmd != nil {
		return max(m.height-1, 1)
	}
	return m.height
}

// viewTop is the first display row shown, so that the cursor row is in view.
func (m Model) viewTop(segs []seg, cr int) int {
	rows := m.rows()
	top := m.top
	if cr < top {
		top = cr
	}
	if cr >= top+rows {
		top = cr - rows + 1
	}
	return min(max(top, 0), max(len(segs)-rows, 0))
}

// scroll keeps the cursor on screen.
func (m *Model) scroll() {
	segs := m.segments()
	m.top = m.viewTop(segs, m.cursorRow(segs))
}

// View draws exactly height lines of width cells.
func (m Model) View() string {
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.viewTop(segs, cr)
	gw := m.gutterW()
	cats := m.categories()
	var re *regexp.Regexp
	getRe := func() *regexp.Regexp {
		if re == nil {
			re = compile(m.srch.pattern)
		}
		return re
	}
	out := make([]string, 0, m.height)
	for y := 0; y < m.rows(); y++ {
		i := top + y
		if i >= len(segs) {
			out = append(out, bg.Render(strings.Repeat(" ", m.width)))
			continue
		}
		s := segs[i]
		var lineBG color.Color = lipgloss.Color(theme.HexContent)
		if s.row == m.row && m.focused {
			lineBG = cursorLn
		}
		var b strings.Builder
		b.WriteString(m.gutter(s, s.row == m.row, lineBG, gw))
		used := 0
		text := m.lines[s.row]
		var rowCats []cat
		if cats != nil && s.row < len(cats) {
			rowCats = cats[s.row]
		}
		flags := m.matchFlags(s.row, getRe)

		var run strings.Builder
		cur, curBG := catText, lineBG
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(palette[cur].Background(curBG).Render(run.String()))
				run.Reset()
			}
		}
		for c := s.from; c < s.to; c++ {
			k := catText
			if c < len(rowCats) {
				k = rowCats[c]
			}
			var cellBG color.Color = lineBG
			switch {
			case m.inSelection(s.row, c):
				cellBG = selBG
			case c < len(flags) && flags[c]:
				cellBG = matchBG
			}
			if k != cur || cellBG != curBG {
				flush()
				cur, curBG = k, cellBG
			}
			run.WriteRune(text[c])
			used += rw(text[c])
		}
		flush()
		if pad := m.width - gw - used; pad > 0 {
			padBG := lineBG
			if m.mode == VisualLine && m.inSelection(s.row, 0) {
				padBG = selBG
			}
			b.WriteString(textSty.Background(padBG).Render(strings.Repeat(" ", pad)))
		}
		out = append(out, b.String())
	}
	for len(out) < m.height-b2i(m.cmd != nil || m.msg != "") {
		out = append(out, bg.Render(strings.Repeat(" ", m.width)))
	}
	m.overlayPopup(out, top, segs, cr)
	switch {
	case m.cmd != nil:
		out = append(out, m.promptRow(m.cmd.String(), promptS))
	case m.msg != "":
		out[len(out)-1] = m.promptRow(m.msg, msgSty) // over the last row, until the next key
	}
	return strings.Join(out[:min(len(out), m.height)], "\n")
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m Model) promptRow(text string, st lipgloss.Style) string {
	r := []rune(text)
	if len(r) > m.width {
		r = r[:m.width]
	}
	return st.Render(string(r)) + bg.Render(strings.Repeat(" ", max(m.width-len(r), 0)))
}

// CursorCell is where the cursor is, in cells from the top left of the view (ok is
// false when the editor does not have the keyboard). The editor draws no cursor of its
// own: the program puts the terminal's real cursor there (see BarCursor).
func (m Model) CursorCell() (x, y int, ok bool) {
	if !m.focused {
		return 0, 0, false
	}
	if m.cmd != nil {
		return min(1+m.cmd.pos, m.width-1), m.height - 1, true
	}
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.viewTop(segs, cr)
	s := segs[cr]
	w := 0
	for c := s.from; c < m.col && c < s.to; c++ {
		w += rw(m.lines[s.row][c])
	}
	return min(m.gutterW()+w, m.width-1), cr - top, true
}

// Typing reports whether keys are text right now (Insert mode, or the search prompt),
// so that ctrl+w deletes a word instead of being the app's close-tab key.
func (m Model) Typing() bool { return m.mode == Insert || m.cmd != nil }

// BarCursor reports whether the cursor is a bar (typing: Insert mode and the search
// prompt) rather than a block.
func (m Model) BarCursor() bool { return m.mode == Insert || m.cmd != nil }

// Message is the one-line note ("Pattern not found: x") shown over the last row until
// the next key.
func (m Model) Message() string { return m.msg }

func (m Model) gutterW() int { return max(len(strconv.Itoa(len(m.lines))), 2) + 2 }

func (m Model) textW() int { return max(m.width-m.gutterW(), 1) }

// seg is one display row: runes [from, to) of a line.
type seg struct{ row, from, to int }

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
	if m.cmd != nil {
		return
	}
	segs := m.segments()
	cr := m.cursorRow(segs)
	top := m.viewTop(segs, cr)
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
	if col >= s.to && s.to > s.from && m.mode != Insert {
		col = s.to - 1
	}
	m.row, m.col = s.row, col
	m.clamp()
	m.setWant()
	m.resetPending()
}
