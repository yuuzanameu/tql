package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type cmdResult struct {
	cmd  tea.Cmd
	more bool
}

// command runs a Normal-mode command that is not a motion or an operator.
func (m *Model) command(keys []string, count int, has bool) cmdResult {
	if len(keys) != 1 {
		return cmdResult{}
	}
	line := m.line()
	run := func(op string, motion ...string) cmdResult {
		return cmdResult{cmd: m.operatorPending(op, motion, count, has)}
	}
	switch keys[0] {
	case "r":
		return cmdResult{more: true}
	case "v":
		m.enterVisual(Visual)
		return cmdResult{}
	case "V":
		m.enterVisual(VisualLine)
		return cmdResult{}
	case "/", "?":
		m.startCmdline([]rune(keys[0])[0], "", count)
		return cmdResult{}
	case "i":
		m.checkpoint()
		m.mode = Insert
	case "a":
		m.checkpoint()
		if len(line) > 0 {
			m.col++
		}
		m.mode = Insert
	case "I":
		m.checkpoint()
		m.col = firstNonBlankOrEnd(line)
		m.mode = Insert
	case "A":
		m.checkpoint()
		m.col = len(line)
		m.mode = Insert
	case "o", "O":
		m.checkpoint()
		indent := indentOf(line)
		at := m.row + 1
		if keys[0] == "O" {
			at = m.row
		}
		m.lines = append(m.lines[:at], append([][]rune{append([]rune(nil), indent...)}, m.lines[at:]...)...)
		m.row, m.col = at, len(indent)
		m.mode = Insert
	case "x":
		return run("d", "l")
	case "X":
		return run("d", "h")
	case "D":
		return run("d", "$")
	case "C":
		return run("c", "$")
	case "s":
		if len(line) == 0 {
			m.checkpoint()
			m.mode = Insert
			break
		}
		return run("c", "l")
	case "S":
		return run("c", "c")
	case "Y":
		return run("y", "y")
	case "J":
		m.joinLines(max(count, 2))
	case "p", "P":
		m.paste(keys[0] == "P", count)
	case "u":
		m.undoOne()
	case "ctrl+r":
		m.redoOne()
	case "~":
		m.toggleCase(count)
	case "ctrl+d", "ctrl+u":
		d := max(m.height/2, 1)
		if keys[0] == "ctrl+u" {
			d = -d
		}
		m.row = min(max(m.row+d, 0), len(m.lines)-1)
		m.col = m.colAtCell(m.row, m.want)
		m.clamp()
	}
	m.clamp()
	m.setWant()
	return cmdResult{}
}

func firstNonBlankOrEnd(l []rune) int {
	for i, r := range l {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return len(l)
}

// replaceChars is r: the next count characters become key.
func (m *Model) replaceChars(key string) {
	r := []rune(key)
	if len(r) != 1 {
		return
	}
	n, _ := m.total()
	line := m.line()
	if m.col+n > len(line) {
		return
	}
	m.checkpoint()
	for i := 0; i < n; i++ {
		line[m.col+i] = r[0]
	}
	m.col += n - 1
	m.setWant()
}

func (m *Model) toggleCase(n int) {
	line := m.line()
	if len(line) == 0 {
		return
	}
	m.checkpoint()
	for i := 0; i < n && m.col < len(line); i++ {
		r := line[m.col]
		switch {
		case unicode.IsUpper(r):
			line[m.col] = unicode.ToLower(r)
		case unicode.IsLower(r):
			line[m.col] = unicode.ToUpper(r)
		}
		if m.col < len(line)-1 {
			m.col++
		}
	}
}

// joinLines is J: the next n-1 lines are appended to this one, with one space.
func (m *Model) joinLines(n int) {
	if m.row+1 >= len(m.lines) {
		return
	}
	m.checkpoint()
	last := min(m.row+n-1, len(m.lines)-1)
	for r := m.row; r < last; r++ {
		cur := m.lines[m.row]
		next := m.lines[m.row+1]
		i := 0
		for i < len(next) && unicode.IsSpace(next[i]) {
			i++
		}
		next = next[i:]
		at := len(cur)
		if len(cur) > 0 && len(next) > 0 && !unicode.IsSpace(cur[len(cur)-1]) && next[0] != ')' {
			cur = append(cur, ' ')
			at = len(cur) - 1
		}
		m.lines[m.row] = append(cur, next...)
		m.lines = append(m.lines[:m.row+1], m.lines[m.row+2:]...)
		m.col = at
	}
}

// paste is p and P.
func (m *Model) paste(before bool, count int) {
	m.pullClipboard()
	if len(m.reg.lines) == 0 {
		return
	}
	m.checkpoint()
	if m.reg.linewise {
		at := m.row + 1
		if before {
			at = m.row
		}
		var block [][]rune
		for i := 0; i < count; i++ {
			block = append(block, copyLines(m.reg.lines)...)
		}
		m.lines = append(m.lines[:at], append(block, m.lines[at:]...)...)
		m.row = at
		m.col = firstNonBlank(m.lines[at])
		return
	}
	var parts []string
	for i := 0; i < count; i++ {
		for j, l := range m.reg.lines {
			if j > 0 {
				parts = append(parts, "\n")
			}
			parts = append(parts, string(l))
		}
	}
	text := strings.Join(parts, "")
	if !before && len(m.line()) > 0 {
		m.col++
	}
	start := Pos{m.row, m.col}
	m.insertText(text)
	if len(m.reg.lines) == 1 {
		m.col = max(m.col-1, 0) // on the last pasted character
	} else {
		m.row, m.col = start.Row, start.Col
	}
}

// insertText puts text (which may hold newlines) at the cursor and leaves the cursor
// after it.
func (m *Model) insertText(s string) {
	ls := splitLines(s)
	line := m.line()
	tail := append([]rune(nil), line[m.col:]...)
	if len(ls) == 1 {
		m.lines[m.row] = append(append(line[:m.col:m.col], ls[0]...), tail...)
		m.col += len(ls[0])
		return
	}
	m.lines[m.row] = append(line[:m.col:m.col], ls[0]...)
	mid := ls[1 : len(ls)-1]
	lastLine := append(append([]rune(nil), ls[len(ls)-1]...), tail...)
	rows := append(append([][]rune(nil), mid...), lastLine)
	m.lines = append(m.lines[:m.row+1], append(rows, m.lines[m.row+1:]...)...)
	m.row += len(ls) - 1
	m.col = len(ls[len(ls)-1])
}

// ---- Insert mode ------------------------------------------------------------------------------

func (m *Model) insertKey(ev tea.KeyPressMsg) {
	key := keyName(ev)
	if m.completionKey(key) {
		m.clamp()
		m.setWant()
		return
	}
	m.insertEdit(ev, key)
	// The popup follows what was typed; any other key puts it away.
	typed := ev.Text != "" && ev.Mod&(tea.ModCtrl|tea.ModAlt) == 0
	switch {
	case typed && isWordRune([]rune(ev.Text)[0]) || key == "backspace" || key == "ctrl+h":
		m.refreshCompletion(false)
	case key == "tab" || key == "ctrl+n" || key == "ctrl+p":
	default:
		m.comp.open = false
	}
}

func (m *Model) insertEdit(ev tea.KeyPressMsg, key string) {
	switch key {
	case "esc":
		m.mode = Normal
		if m.col > 0 {
			m.col--
		}
		m.clamp()
		m.setWant()
		return
	case "enter":
		line := m.line()
		indent := indentOf(line[:m.col])
		tail := append([]rune(nil), line[m.col:]...)
		m.lines[m.row] = line[:m.col:m.col]
		m.lines = append(m.lines[:m.row+1], append([][]rune{append(append([]rune(nil), indent...), tail...)}, m.lines[m.row+1:]...)...)
		m.row++
		m.col = len(indent)
	case "backspace", "ctrl+h":
		switch {
		case m.col > 0:
			line := m.line()
			m.lines[m.row] = append(line[:m.col-1:m.col-1], line[m.col:]...)
			m.col--
		case m.row > 0:
			prev := m.lines[m.row-1]
			m.col = len(prev)
			m.lines[m.row-1] = append(prev[:len(prev):len(prev)], m.line()...)
			m.lines = append(m.lines[:m.row], m.lines[m.row+1:]...)
			m.row--
		}
	case "delete":
		line := m.line()
		switch {
		case m.col < len(line):
			m.lines[m.row] = append(line[:m.col:m.col], line[m.col+1:]...)
		case m.row+1 < len(m.lines):
			m.lines[m.row] = append(line[:len(line):len(line)], m.lines[m.row+1]...)
			m.lines = append(m.lines[:m.row+1], m.lines[m.row+2:]...)
		}
	case "ctrl+w", "ctrl+backspace", "alt+backspace":
		m.deleteWordBack()
	case "ctrl+u":
		line := m.line()
		m.lines[m.row] = append([]rune(nil), line[m.col:]...)
		m.col = 0
	case "tab":
		n := tabStop - m.cellCol(m.row, m.col)%tabStop
		m.insertText(strings.Repeat(" ", n))
	case "left":
		if m.col > 0 {
			m.col--
		}
	case "right":
		if m.col < len(m.line()) {
			m.col++
		}
	case "home":
		m.col = 0
	case "end":
		m.col = len(m.line())
	case "up", "down":
		d := 1
		if key == "up" {
			d = -1
		}
		if r := m.row + d; r >= 0 && r < len(m.lines) {
			m.row = r
			m.col = m.colAtCell(r, m.want)
			return // the wanted column stays
		}
	case "ctrl+left":
		m.col = m.wordBackward(Pos{m.row, m.col}, false).Col
	case "ctrl+right":
		if p := m.wordForward(Pos{m.row, m.col}, false); p.Row == m.row {
			m.col = p.Col
		} else {
			m.col = len(m.line())
		}
	default:
		if ev.Text != "" && ev.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			m.insertText(ev.Text)
		} else {
			return
		}
	}
	m.clamp()
	m.setWant()
}

// deleteWordBack is ctrl+w (and ctrl+backspace): the word before the cursor, or the
// line break before it.
func (m *Model) deleteWordBack() {
	if m.col == 0 {
		if m.row > 0 {
			prev := m.lines[m.row-1]
			m.col = len(prev)
			m.lines[m.row-1] = append(prev[:len(prev):len(prev)], m.line()...)
			m.lines = append(m.lines[:m.row], m.lines[m.row+1:]...)
			m.row--
		}
		return
	}
	line := m.line()
	c := m.col
	for c > 0 && unicode.IsSpace(line[c-1]) {
		c--
	}
	if c > 0 {
		k := class(line[c-1], false)
		for c > 0 && class(line[c-1], false) == k {
			c--
		}
	}
	m.lines[m.row] = append(line[:c:c], line[m.col:]...)
	m.col = c
}
