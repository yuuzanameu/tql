package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// Update handles a key press or a paste. It returns a command when something was
// copied (yanks go to the system clipboard too, as Neovim's clipboard=unnamedplus does).
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch ev := msg.(type) {
	case tea.PasteMsg:
		switch {
		case m.cmd != nil: // into the search prompt
			text := strings.ReplaceAll(strings.ReplaceAll(ev.Content, "\r", ""), "\n", " ")
			m.cmd.text = append(m.cmd.text[:m.cmd.pos:m.cmd.pos], append([]rune(text), m.cmd.text[m.cmd.pos:]...)...)
			m.cmd.pos += len([]rune(text))
			m.incsearch()
		case m.mode == Visual || m.mode == VisualLine:
		default:
			m.checkpoint()
			m.insertText(ev.Content)
			if m.mode == Normal && m.col > 0 {
				m.col-- // on the last pasted character, as after p
			}
			m.clamp()
			m.setWant()
		}
	case tea.KeyPressMsg:
		cmd = m.key(ev)
	}
	m.scroll()
	return cmd
}

// key handles a key press, recording the keys of a change so that . can repeat them.
func (m *Model) key(ev tea.KeyPressMsg) tea.Cmd {
	m.msg = ""
	if m.replaying {
		return m.dispatchKey(ev)
	}
	if m.idle() && keyName(ev) != "." {
		m.rec, m.recording, m.mutated = nil, true, false
	}
	if m.recording {
		m.rec = append(m.rec, ev)
	}
	cmd := m.dispatchKey(ev)
	if m.mode == Visual || m.mode == VisualLine {
		m.recording, m.rec = false, nil // a change made from Visual mode is not repeated
	}
	if m.recording && m.idle() { // the command is complete (an Insert session ends at Esc)
		if m.mutated {
			m.lastChange = append([]tea.KeyPressMsg(nil), m.rec...)
		}
		m.recording, m.rec = false, nil
	}
	return cmd
}

// idle reports whether no command is half typed.
func (m *Model) idle() bool {
	return m.mode == Normal && len(m.pending) == 0 && m.count1 == 0 && m.count2 == 0 && m.cmd == nil
}

func (m *Model) dispatchKey(ev tea.KeyPressMsg) tea.Cmd {
	switch {
	case m.cmd != nil:
		return m.cmdlineKey(ev)
	case m.mode == Insert:
		m.insertKey(ev)
		return nil
	case m.mode == Visual || m.mode == VisualLine:
		return m.visualKey(ev)
	}
	return m.normalKey(ev)
}

// repeatChange is .: the keys of the last change are typed again.
func (m *Model) repeatChange() {
	if len(m.lastChange) == 0 {
		return
	}
	m.replaying = true
	for _, k := range m.lastChange {
		m.dispatchKey(k)
	}
	m.replaying = false
}

func (m *Model) resetPending() {
	m.pending, m.count1, m.count2 = nil, 0, 0
}

// keyName is what a key press is called here: the character it types, or its name.
func keyName(ev tea.KeyPressMsg) string {
	if ev.Text != "" && ev.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		return ev.Text
	}
	return ev.String()
}

func isDigit(s string) bool { return len(s) == 1 && s[0] >= '0' && s[0] <= '9' }

// total is the count of the command: both counts multiplied, 1 if none was typed.
func (m *Model) total() (n int, has bool) {
	a, b := m.count1, m.count2
	if a == 0 && b == 0 {
		return 1, false
	}
	if a == 0 {
		a = 1
	}
	if b == 0 {
		b = 1
	}
	return a * b, true
}

var operators = map[string]bool{"d": true, "c": true, "y": true, ">": true, "<": true}

func (m *Model) normalKey(ev tea.KeyPressMsg) tea.Cmd {
	key := keyName(ev)
	if key == "esc" {
		m.resetPending()
		return nil
	}
	if len(m.pending) == 1 && m.pending[0] == "r" { // r waits for the character
		m.replaceChars(key)
		m.resetPending()
		return nil
	}
	if isDigit(key) && !(key == "0" && m.activeCount() == 0) {
		n := int(key[0] - '0')
		if len(m.pending) == 0 {
			m.count1 = m.count1*10 + n
		} else {
			m.count2 = m.count2*10 + n
		}
		return nil
	}
	if key == "." && len(m.pending) == 0 {
		m.resetPending()
		m.repeatChange()
		return nil
	}
	if key == " " {
		key = "space" // the leader
	}
	m.pending = append(m.pending, key)
	return m.dispatch()
}

func (m *Model) activeCount() int {
	if len(m.pending) == 0 {
		return m.count1
	}
	return m.count2
}

// dispatch interprets the keys typed so far.
func (m *Model) dispatch() tea.Cmd {
	keys := m.pending
	count, has := m.total()
	if keys[0] == "space" {
		return m.leader(keys, count)
	}
	if operators[keys[0]] {
		return m.operatorPending(keys[0], keys[1:], count, has)
	}
	if res := m.motion(keys, count, has, ""); res.more {
		return nil
	} else if res.ok {
		m.moveTo(res)
		m.resetPending()
		return nil
	} else if res.valid { // a motion, but it could not move
		m.resetPending()
		return nil
	}
	res := m.command(keys, count, has)
	if res.more {
		return nil
	}
	m.resetPending()
	return res.cmd
}

// moveTo moves the cursor for a plain motion.
func (m *Model) moveTo(r motionResult) {
	m.row, m.col = r.to.Row, r.to.Col
	m.clamp()
	if !r.vertical {
		m.setWant()
	}
}

type motionResult struct {
	to       Pos
	k        kind
	ok       bool // the motion moved (or has a target)
	valid    bool // it is a motion, whether or not it could move
	more     bool // more keys are needed
	vertical bool // j and k keep the wanted column
}

// motionAlias are keys that are another motion by another name: ctrl+left and
// shift+left are b (the start of the previous word), ctrl+right and shift+right are w
// (the start of the next one), as in the author's setup.
var motionAlias = map[string]string{
	"ctrl+left": "b", "shift+left": "b", "ctrl+right": "w", "shift+right": "w",
}

// motion resolves the keys as a motion from the cursor.
func (m *Model) motion(keys []string, count int, has bool, op string) motionResult {
	if a, ok := motionAlias[keys[0]]; ok {
		keys = append([]string{a}, keys[1:]...)
	}
	p := Pos{m.row, m.col}
	line := m.lines[m.row]
	ok := func(to Pos, k kind) motionResult { return motionResult{to: to, k: k, ok: true, valid: true} }
	none := motionResult{valid: true}
	switch keys[0] {
	case "h", "left", "backspace":
		if m.col == 0 {
			return none
		}
		return ok(Pos{m.row, max(m.col-count, 0)}, exclusive)
	case "l", "right", " ", "space":
		limit := len(line) - 1
		if op != "" {
			limit = len(line)
		}
		if m.col >= limit {
			return none
		}
		return ok(Pos{m.row, min(m.col+count, limit)}, exclusive)
	case "j", "down", "k", "up":
		d := 1
		if keys[0] == "k" || keys[0] == "up" {
			d = -1
		}
		r := m.row + d*count
		if r < 0 || r >= len(m.lines) {
			if (d < 0 && m.row == 0) || (d > 0 && m.row == len(m.lines)-1) {
				return none
			}
			r = min(max(r, 0), len(m.lines)-1)
		}
		res := ok(Pos{r, m.colAtCell(r, m.want)}, linewise)
		res.vertical = true
		return res
	case "0", "home":
		return ok(Pos{m.row, 0}, exclusive)
	case "^":
		return ok(Pos{m.row, firstNonBlank(line)}, exclusive)
	case "|":
		// Column count (1 by default): "|" alone is the start of the line.
		return ok(Pos{m.row, min(m.colAtCell(m.row, count-1), len(line))}, exclusive)
	case "$", "end":
		r := min(m.row+count-1, len(m.lines)-1)
		return ok(Pos{r, max(len(m.lines[r])-1, 0)}, inclusive)
	case "w", "W":
		big := keys[0] == "W"
		pos := p
		for i := 0; i < count; i++ {
			prev := pos
			pos = m.wordForward(pos, big)
			if i == count-1 && op != "" && pos.Row > prev.Row {
				pos = Pos{prev.Row, len(m.lines[prev.Row])} // an operator stops at the end of the line
			}
		}
		return ok(pos, exclusive)
	case "b", "B":
		pos := p
		for i := 0; i < count; i++ {
			pos = m.wordBackward(pos, keys[0] == "B")
		}
		return ok(pos, exclusive)
	case "e", "E":
		pos := p
		for i := 0; i < count; i++ {
			pos = m.wordEnd(pos, keys[0] == "E")
		}
		return ok(pos, inclusive)
	case "G":
		r := len(m.lines) - 1
		if has {
			r = min(count-1, r)
		}
		return ok(Pos{r, firstNonBlank(m.lines[r])}, linewise)
	case "g":
		if len(keys) == 1 {
			return motionResult{more: true, valid: true}
		}
		if keys[1] == "g" {
			r := 0
			if has {
				r = min(count-1, len(m.lines)-1)
			}
			return ok(Pos{r, firstNonBlank(m.lines[r])}, linewise)
		}
		return motionResult{}
	case "}", "ctrl+down", "{", "ctrl+up":
		dir := 1
		if keys[0] == "{" || keys[0] == "ctrl+up" {
			dir = -1
		}
		pos := p
		for i := 0; i < count; i++ {
			pos = m.paragraph(pos, dir)
		}
		return ok(pos, exclusive)
	case "n", "N", "*", "#":
		to, found := m.searchMotion(keys[0], count)
		if !found {
			return none
		}
		return ok(to, exclusive)
	case "%":
		if to, found := m.match(p); found {
			return ok(to, inclusive)
		}
		return none
	case "f", "F", "t", "T":
		if len(keys) == 1 {
			return motionResult{more: true, valid: true}
		}
		r := []rune(keys[1])
		if len(r) != 1 {
			return none
		}
		to, found := m.find(p, keys[0], r[0], count)
		if !found {
			return none
		}
		m.lastFind.kind, m.lastFind.ch = keys[0], r[0]
		k := inclusive
		if keys[0] == "F" || keys[0] == "T" {
			k = exclusive
		}
		return ok(to, k)
	case ";", ",":
		if m.lastFind.kind == "" {
			return none
		}
		kk := m.lastFind.kind
		if keys[0] == "," {
			kk = map[string]string{"f": "F", "F": "f", "t": "T", "T": "t"}[kk]
		}
		m.repeating = true
		to, found := m.find(p, kk, m.lastFind.ch, count)
		m.repeating = false
		if !found {
			return none
		}
		k := inclusive
		if kk == "F" || kk == "T" {
			k = exclusive
		}
		return ok(to, k)
	}
	return motionResult{}
}

// operatorPending runs an operator once its motion is typed.
func (m *Model) operatorPending(op string, rest []string, count int, has bool) tea.Cmd {
	if len(rest) == 0 {
		return nil
	}
	// i and a start a text object (diw, ci", da(): the keys that follow name it.
	if rest[0] == "i" || rest[0] == "a" {
		if len(rest) == 1 {
			return nil
		}
		res := m.textObject(rest[0] == "i", rest[1], count)
		m.resetPending()
		if !res.ok {
			return nil
		}
		return m.operate(op, res.start, res.end, res.k)
	}
	// d/foo: the operator waits for the search prompt.
	if rest[0] == "/" || rest[0] == "?" {
		m.startCmdline([]rune(rest[0])[0], op, count)
		return nil
	}
	// dd, cc, yy, >>, <<: the operator doubled is the current line (and count-1 below it).
	if rest[0] == op {
		last := min(m.row+count-1, len(m.lines)-1)
		m.resetPending()
		return m.operate(op, Pos{m.row, m.col}, Pos{last, 0}, linewise)
	}
	// cw is ce: change the word, not the space after it.
	if op == "c" && (rest[0] == "w" || rest[0] == "W") && len(rest) == 1 && unicode.IsSpace(m.charAt(Pos{m.row, m.col})) == false {
		big := rest[0] == "W"
		pos := Pos{m.row, m.col}
		line := m.line()
		k := class(line[pos.Col], big)
		for pos.Col+1 < len(line) && class(line[pos.Col+1], big) == k {
			pos.Col++
		}
		for i := 1; i < count; i++ {
			pos = m.wordEnd(pos, big)
		}
		m.resetPending()
		return m.operate(op, Pos{m.row, m.col}, pos, inclusive)
	}
	res := m.motion(rest, count, has, op)
	switch {
	case res.more:
		return nil
	case !res.ok:
		m.resetPending() // not a motion, or it could not move: the operator is dropped
		return nil
	}
	m.resetPending()
	return m.operate(op, Pos{m.row, m.col}, res.to, res.k)
}

func order(a, b Pos) (Pos, Pos) {
	if b.Row < a.Row || (b.Row == a.Row && b.Col < a.Col) {
		return b, a
	}
	return a, b
}

// operate applies d, c, y, > or < to the text between two places.
func (m *Model) operate(op string, from, to Pos, k kind) tea.Cmd {
	start, end := order(from, to)
	switch k {
	case inclusive:
		end.Col = min(end.Col+1, len(m.lines[end.Row]))
	case exclusive:
		// An exclusive motion that ends in column 0 of a later line stops at the end of
		// the line before, and becomes linewise when it also started at or before the
		// first non-blank (so d} takes whole lines).
		if end.Col == 0 && end.Row > start.Row {
			end = Pos{end.Row - 1, len(m.lines[end.Row-1])}
			if start.Col <= firstNonBlank(m.lines[start.Row]) {
				k = linewise
			}
		}
	}
	if k == linewise {
		return m.operateLines(op, start.Row, end.Row, from)
	}
	switch op {
	case "y":
		cmd := m.yank(m.textBetween(start, end), false)
		m.row, m.col = start.Row, start.Col
		m.clamp()
		m.setWant()
		return cmd
	case ">", "<":
		return m.operateLines(op, start.Row, end.Row, from)
	}
	m.checkpoint()
	cmd := m.yank(m.textBetween(start, end), false)
	m.deleteBetween(start, end)
	m.row, m.col = start.Row, start.Col
	if op == "c" {
		m.mode = Insert
	}
	m.clamp()
	m.setWant()
	return cmd
}

func (m *Model) operateLines(op string, r1, r2 int, from Pos) tea.Cmd {
	switch op {
	case "y":
		cmd := m.yank(copyLines(m.lines[r1:r2+1]), true)
		m.row = r1
		m.clamp()
		return cmd
	case ">", "<":
		m.checkpoint()
		for r := r1; r <= r2; r++ {
			if len(m.lines[r]) == 0 {
				continue
			}
			if op == ">" {
				m.lines[r] = append([]rune(strings.Repeat(" ", shiftWidth)), m.lines[r]...)
			} else {
				n := 0
				for n < shiftWidth && n < len(m.lines[r]) && m.lines[r][n] == ' ' {
					n++
				}
				m.lines[r] = m.lines[r][n:]
			}
		}
		m.row = r1
		m.col = firstNonBlank(m.lines[r1])
		m.clamp()
		m.setWant()
		return nil
	}
	m.checkpoint()
	cmd := m.yank(copyLines(m.lines[r1:r2+1]), true)
	if op == "c" {
		indent := indentOf(m.lines[r1])
		m.lines = append(m.lines[:r1], append([][]rune{indent}, m.lines[r2+1:]...)...)
		m.row, m.col = r1, len(indent)
		m.mode = Insert
		m.setWant()
		return cmd
	}
	m.lines = append(m.lines[:r1], m.lines[r2+1:]...)
	if len(m.lines) == 0 {
		m.lines = [][]rune{{}}
	}
	m.row = min(r1, len(m.lines)-1)
	m.col = firstNonBlank(m.lines[m.row])
	m.clamp()
	m.setWant()
	return cmd
}

// textBetween is the text from start up to (not including) end, as lines.
func (m *Model) textBetween(start, end Pos) [][]rune {
	if start.Row == end.Row {
		return [][]rune{append([]rune(nil), m.lines[start.Row][start.Col:end.Col]...)}
	}
	out := [][]rune{append([]rune(nil), m.lines[start.Row][start.Col:]...)}
	for r := start.Row + 1; r < end.Row; r++ {
		out = append(out, append([]rune(nil), m.lines[r]...))
	}
	return append(out, append([]rune(nil), m.lines[end.Row][:end.Col]...))
}

func (m *Model) deleteBetween(start, end Pos) {
	head := append([]rune(nil), m.lines[start.Row][:start.Col]...)
	tail := m.lines[end.Row][end.Col:]
	m.lines[start.Row] = append(head, tail...)
	m.lines = append(m.lines[:start.Row+1], m.lines[end.Row+1:]...)
}

// yank stores text in the register and sends it to the system clipboard.
func (m *Model) yank(lines [][]rune, linewise bool) tea.Cmd {
	m.reg = register{lines: lines, linewise: linewise}
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = string(l)
	}
	text := strings.Join(parts, "\n")
	if linewise {
		text += "\n"
	}
	if m.copyOut != nil {
		m.copyOut(text)
	}
	return tea.SetClipboard(text)
}

// leader is the space key followed by one more: <leader>h clears the search highlight
// and <leader>/ comments or uncomments the line (count lines), as in the author's
// Neovim. Anything else is dropped.
func (m *Model) leader(keys []string, count int) tea.Cmd {
	if len(keys) == 1 {
		return nil
	}
	switch keys[1] {
	case "h":
		m.srch.on = false
	case "/":
		m.toggleComment(m.row, m.row+count-1)
	case "f":
		m.wantFormat = true // the tab runs the formatter (see TakeFormat)
	}
	m.resetPending()
	return nil
}
