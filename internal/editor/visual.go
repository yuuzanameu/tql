package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) enterVisual(mode Mode) {
	m.anchor = Pos{m.row, m.col}
	m.mode = mode
	m.resetPending()
}

func (m *Model) exitVisual() {
	m.mode = Normal
	m.resetPending()
	m.clamp()
	m.setWant()
}

// visualRange is the selection, ordered: from the earlier end to the later one (both
// included).
func (m *Model) visualRange() (start, end Pos) {
	return order(m.anchor, Pos{m.row, m.col})
}

// inSelection reports whether a rune is selected.
func (m Model) inSelection(row, col int) bool {
	if m.mode != Visual && m.mode != VisualLine {
		return false
	}
	s, e := order(m.anchor, Pos{m.row, m.col})
	if row < s.Row || row > e.Row {
		return false
	}
	if m.mode == VisualLine {
		return true
	}
	if row == s.Row && col < s.Col {
		return false
	}
	if row == e.Row && col > e.Col {
		return false
	}
	return true
}

func (m *Model) visualKey(ev tea.KeyPressMsg) tea.Cmd {
	key := keyName(ev)
	if key == "esc" {
		m.exitVisual()
		return nil
	}
	if len(m.pending) == 1 && m.pending[0] == "r" {
		m.visualReplace(key)
		m.exitVisual()
		return nil
	}
	if isDigit(key) && !(key == "0" && m.count1 == 0) {
		m.count1 = m.count1*10 + int(key[0]-'0')
		return nil
	}
	if key == " " {
		key = "space"
	}
	m.pending = append(m.pending, key)
	keys := m.pending
	count, has := m.total()

	switch keys[0] {
	case "space":
		if len(keys) == 1 {
			return nil
		}
		switch keys[1] {
		case "/":
			s, e := m.visualRange()
			m.exitVisual()
			m.row, m.col = s.Row, s.Col
			m.toggleComment(s.Row, e.Row)
		case "h":
			m.srch.on = false
			m.resetPending()
		default:
			m.resetPending()
		}
		return nil
	case "i", "a":
		if len(keys) == 1 {
			return nil
		}
		m.selectObject(keys[0] == "i", keys[1], count)
		m.resetPending()
		return nil
	case "/", "?":
		m.startCmdline([]rune(keys[0])[0], "", count)
		return nil
	}
	if res := m.motion(keys, count, has, ""); res.more {
		return nil
	} else if res.ok || res.valid {
		if res.ok {
			m.moveTo(res)
		}
		m.resetPending()
		return nil
	}
	m.resetPending()
	return m.visualCommand(keys[0], count)
}

// visualCommand is what a key does to the selection.
func (m *Model) visualCommand(key string, count int) tea.Cmd {
	linewiseKey := map[string]string{"D": "d", "X": "d", "C": "c", "S": "c", "R": "c", "Y": "y"}
	switch key {
	case "v":
		if m.mode == Visual {
			m.exitVisual()
		} else {
			m.mode = Visual
		}
	case "V":
		if m.mode == VisualLine {
			m.exitVisual()
		} else {
			m.mode = VisualLine
		}
	case "o", "O":
		cur := Pos{m.row, m.col}
		m.row, m.col = m.anchor.Row, m.anchor.Col
		m.anchor = cur
		m.setWant()
	case "d", "x", "c", "s", "y", ">", "<":
		op := key
		switch key {
		case "x":
			op = "d"
		case "s":
			op = "c"
		}
		return m.visualOperate(op, m.mode == VisualLine)
	case "D", "X", "C", "S", "R", "Y":
		return m.visualOperate(linewiseKey[key], true)
	case "~", "u", "U":
		s, e := m.visualRange()
		lw := m.mode == VisualLine
		m.exitVisual()
		m.changeCase(s, e, lw, key)
	case "J":
		s, e := m.visualRange()
		m.exitVisual()
		m.row = s.Row
		m.joinLines(max(e.Row-s.Row+1, 2))
		m.clamp()
		m.setWant()
	case "r":
		m.pending = []string{"r"}
	case "p", "P":
		m.visualPaste()
	case "ctrl+d", "ctrl+u":
		m.command([]string{key}, count, false)
	}
	return nil
}

// visualOperate applies an operator to the selection and leaves Visual mode.
func (m *Model) visualOperate(op string, linewise bool) tea.Cmd {
	s, e := m.visualRange()
	m.row, m.col = s.Row, s.Col // undo puts the cursor back at the start of what was selected
	if m.mode == VisualLine {
		linewise = true
	}
	m.mode = Normal
	if linewise {
		return m.operate(op, Pos{s.Row, 0}, Pos{e.Row, 0}, linewise2kind())
	}
	return m.operate(op, s, e, inclusive)
}

func linewise2kind() kind { return linewise }

// selectObject makes the selection the text object around the cursor.
func (m *Model) selectObject(inner bool, key string, count int) {
	res := m.textObject(inner, key, count)
	if !res.ok {
		return
	}
	switch res.k {
	case linewise:
		m.mode = VisualLine
		m.anchor = Pos{res.start.Row, 0}
		m.row, m.col = res.end.Row, 0
	case exclusive:
		if res.end == res.start {
			return // nothing between (the quotes of "")
		}
		end := res.end
		if end.Col > 0 {
			end.Col--
		} else if end.Row > 0 {
			end = Pos{end.Row - 1, max(len(m.lines[end.Row-1])-1, 0)}
		}
		m.anchor, m.row, m.col = res.start, end.Row, end.Col
	default:
		m.anchor, m.row, m.col = res.start, res.end.Row, res.end.Col
	}
	m.clamp()
	m.setWant()
}

// visualReplace is r in Visual mode: every selected character becomes key.
func (m *Model) visualReplace(key string) {
	r := []rune(key)
	if len(r) != 1 {
		return
	}
	s, e := m.visualRange()
	m.row, m.col = s.Row, s.Col
	m.checkpoint()
	for row := s.Row; row <= e.Row; row++ {
		from, to := 0, len(m.lines[row])
		if m.mode == Visual {
			if row == s.Row {
				from = s.Col
			}
			if row == e.Row {
				to = min(e.Col+1, to)
			}
		}
		for c := from; c < to; c++ {
			m.lines[row][c] = r[0]
		}
	}
	m.row, m.col = s.Row, s.Col
	if m.mode == VisualLine {
		m.col = 0
	}
}

// changeCase is ~, u and U over a range.
func (m *Model) changeCase(s, e Pos, linewise bool, how string) {
	m.row, m.col = s.Row, s.Col
	m.checkpoint()
	for row := s.Row; row <= e.Row; row++ {
		from, to := 0, len(m.lines[row])
		if !linewise {
			if row == s.Row {
				from = s.Col
			}
			if row == e.Row {
				to = min(e.Col+1, to)
			}
		}
		for c := from; c < to; c++ {
			r := m.lines[row][c]
			switch how {
			case "u":
				r = unicode.ToLower(r)
			case "U":
				r = unicode.ToUpper(r)
			default:
				if unicode.IsUpper(r) {
					r = unicode.ToLower(r)
				} else {
					r = unicode.ToUpper(r)
				}
			}
			m.lines[row][c] = r
		}
	}
	m.row, m.col = s.Row, s.Col
	if linewise {
		m.col = 0
	}
	m.clamp()
	m.setWant()
}

// visualPaste is p in Visual mode: the selection is replaced by the register, and
// what was selected goes into the register.
func (m *Model) visualPaste() {
	m.pullClipboard()
	if len(m.reg.lines) == 0 {
		m.exitVisual()
		return
	}
	saved := m.reg
	s, e := m.visualRange()
	lw := m.mode == VisualLine
	m.mode = Normal
	if lw {
		m.operate("d", Pos{s.Row, 0}, Pos{e.Row, 0}, linewise)
	} else {
		m.operate("d", s, e, inclusive)
	}
	deleted := m.reg
	m.reg = saved
	switch {
	case saved.linewise:
		// Lines go where the selection was.
		at := min(s.Row, len(m.lines))
		if lw && s.Row >= len(m.lines) {
			at = len(m.lines)
		}
		block := copyLines(saved.lines)
		if len(m.lines) == 1 && len(m.lines[0]) == 0 && lw {
			m.lines = block // the buffer was only the selection
		} else {
			m.lines = append(m.lines[:at], append(block, m.lines[at:]...)...)
		}
		m.row, m.col = min(at, len(m.lines)-1), 0
	default:
		m.row, m.col = s.Row, s.Col
		if lw {
			m.row, m.col = min(s.Row, len(m.lines)-1), 0
		}
		parts := make([]string, len(saved.lines))
		for i, l := range saved.lines {
			parts[i] = string(l)
		}
		m.insertText(strings.Join(parts, "\n"))
		m.col = max(m.col-1, 0)
	}
	m.reg = deleted
	m.clamp()
	m.setWant()
}

// toggleComment comments the lines r1..r2 with "-- ", or uncomments them when they all
// already are (the author's <leader>/).
func (m *Model) toggleComment(r1, r2 int) {
	r2 = min(r2, len(m.lines)-1)
	allCommented, minIndent, any := true, 1<<30, false
	for r := r1; r <= r2; r++ {
		l := m.lines[r]
		if len(strings.TrimSpace(string(l))) == 0 {
			continue
		}
		any = true
		in := len(indentOf(l))
		minIndent = min(minIndent, in)
		if !strings.HasPrefix(string(l[in:]), "--") {
			allCommented = false
		}
	}
	if !any {
		return
	}
	m.checkpoint()
	for r := r1; r <= r2; r++ {
		l := m.lines[r]
		if len(strings.TrimSpace(string(l))) == 0 {
			continue
		}
		if allCommented {
			in := len(indentOf(l))
			rest := l[in:]
			n := 2
			if len(rest) > 2 && rest[2] == ' ' {
				n = 3
			}
			m.lines[r] = append(append([]rune(nil), l[:in]...), rest[n:]...)
		} else {
			m.lines[r] = append(append(append([]rune(nil), l[:minIndent]...), []rune("-- ")...), l[minIndent:]...)
		}
	}
	m.clamp()
	m.setWant()
}
