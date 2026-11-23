package editor

import (
	"regexp"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// search is the last search pattern, and whether its matches are highlighted.
type search struct {
	pattern string
	forward bool
	on      bool // the matches are highlighted until the next search or "space h"
}

// cmdline is the prompt at the bottom of the editor while / or ? is being typed. An
// operator that was waiting for a motion (d/foo) is kept with it.
type cmdline struct {
	kind   rune // '/' or '?'
	text   []rune
	pos    int
	origin Pos    // where the cursor was; Esc goes back, incsearch moves away from it
	op     string // the operator waiting for the match, if any
	count  int
	saved  search // the search state before this prompt, put back by Esc
}

// compile reads a pattern as a regular expression (Go's syntax, not Vim's), or as plain
// text when it is not one.
func compile(pattern string) *regexp.Regexp {
	if re, err := regexp.Compile(pattern); err == nil {
		return re
	}
	return regexp.MustCompile(regexp.QuoteMeta(pattern))
}

// lineMatches lists the matches in a line as rune ranges [from, to). Empty matches are
// left out.
func lineMatches(re *regexp.Regexp, line []rune) [][2]int {
	s := string(line)
	var out [][2]int
	ascii := len(s) == len(line)
	for _, ix := range re.FindAllStringIndex(s, -1) {
		if ix[0] == ix[1] {
			continue
		}
		a, b := ix[0], ix[1]
		if !ascii {
			a, b = utf8.RuneCountInString(s[:a]), utf8.RuneCountInString(s[:b])
		}
		out = append(out, [2]int{a, b})
	}
	return out
}

// nextMatch finds the match after (or before) from, wrapping round the end of the text.
func (m *Model) nextMatch(re *regexp.Regexp, from Pos, forward bool) (Pos, bool) {
	n := len(m.lines)
	for i := 0; i <= n; i++ {
		var r int
		if forward {
			r = (from.Row + i) % n
		} else {
			r = ((from.Row-i)%n + n) % n
		}
		ms := lineMatches(re, m.lines[r])
		if len(ms) == 0 {
			continue
		}
		switch {
		case forward && i == 0:
			for _, x := range ms {
				if x[0] > from.Col {
					return Pos{r, x[0]}, true
				}
			}
		case forward && i == n:
			for _, x := range ms {
				if x[0] <= from.Col {
					return Pos{r, x[0]}, true
				}
			}
		case forward:
			return Pos{r, ms[0][0]}, true
		case i == 0:
			for j := len(ms) - 1; j >= 0; j-- {
				if ms[j][0] < from.Col {
					return Pos{r, ms[j][0]}, true
				}
			}
		case i == n:
			for j := len(ms) - 1; j >= 0; j-- {
				if ms[j][0] >= from.Col {
					return Pos{r, ms[j][0]}, true
				}
			}
		default:
			return Pos{r, ms[len(ms)-1][0]}, true
		}
	}
	return from, false
}

// searchFrom finds the count-th match of the current pattern from a place.
func (m *Model) searchFrom(from Pos, forward bool, count int) (Pos, bool) {
	if m.srch.pattern == "" {
		return from, false
	}
	re := compile(m.srch.pattern)
	pos := from
	for i := 0; i < count; i++ {
		var ok bool
		if pos, ok = m.nextMatch(re, pos, forward); !ok {
			return from, false
		}
	}
	return pos, true
}

// searchMotion is n, N, * and # as motions.
func (m *Model) searchMotion(key string, count int) (Pos, bool) {
	p := Pos{m.row, m.col}
	switch key {
	case "*", "#":
		word := m.wordUnderCursor()
		if word == "" {
			m.msg = "No string under cursor"
			return p, false
		}
		m.srch = search{pattern: `\b` + regexp.QuoteMeta(word) + `\b`, forward: key == "*", on: true}
	case "n", "N":
		if m.srch.pattern == "" {
			m.msg = "No previous search pattern"
			return p, false
		}
		m.srch.on = true
	}
	forward := m.srch.forward
	if key == "N" || key == "#" {
		forward = !forward
		if key == "#" {
			forward = false
		}
	}
	if key == "*" {
		forward = true
	}
	to, ok := m.searchFrom(p, forward, count)
	if !ok {
		m.msg = "Pattern not found: " + m.srch.pattern
	}
	return to, ok
}

func (m *Model) wordUnderCursor() string {
	line := m.line()
	c := m.col
	for c < len(line) && class(line[c], false) != 1 {
		c++
	}
	if c >= len(line) {
		return ""
	}
	s, e := c, c
	for s > 0 && class(line[s-1], false) == 1 {
		s--
	}
	for e+1 < len(line) && class(line[e+1], false) == 1 {
		e++
	}
	return string(line[s : e+1])
}

// ---- the prompt --------------------------------------------------------------------------------

func (m *Model) startCmdline(kind rune, op string, count int) {
	m.cmd = &cmdline{kind: kind, origin: Pos{m.row, m.col}, op: op, count: count, saved: m.srch}
	m.resetPending()
}

func (m *Model) cancelCmdline() {
	c := m.cmd
	m.row, m.col = c.origin.Row, c.origin.Col
	m.srch = c.saved
	m.cmd = nil
	m.clamp()
	m.setWant()
}

func (m *Model) cmdlineKey(ev tea.KeyPressMsg) tea.Cmd {
	c := m.cmd
	key := keyName(ev)
	switch key {
	case "esc":
		m.cancelCmdline()
		return nil
	case "enter":
		return m.runCmdline()
	case "backspace", "ctrl+h":
		if len(c.text) == 0 {
			m.cancelCmdline()
			return nil
		}
		if c.pos > 0 {
			c.text = append(c.text[:c.pos-1:c.pos-1], c.text[c.pos:]...)
			c.pos--
		}
	case "ctrl+u":
		c.text, c.pos = nil, 0
	case "ctrl+w", "ctrl+backspace":
		i := c.pos
		for i > 0 && c.text[i-1] == ' ' {
			i--
		}
		for i > 0 && c.text[i-1] != ' ' {
			i--
		}
		c.text = append(c.text[:i:i], c.text[c.pos:]...)
		c.pos = i
	case "left":
		c.pos = max(c.pos-1, 0)
	case "right":
		c.pos = min(c.pos+1, len(c.text))
	case "home":
		c.pos = 0
	case "end":
		c.pos = len(c.text)
	default:
		if ev.Text == "" || ev.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
			return nil
		}
		c.text = append(c.text[:c.pos:c.pos], append([]rune(ev.Text), c.text[c.pos:]...)...)
		c.pos += len([]rune(ev.Text))
	}
	m.incsearch()
	return nil
}

// incsearch shows where the pattern typed so far matches: the matches are highlighted
// and the cursor jumps to the first.
func (m *Model) incsearch() {
	c := m.cmd
	m.row, m.col = c.origin.Row, c.origin.Col
	if len(c.text) == 0 {
		m.srch = c.saved
		return
	}
	m.srch = search{pattern: string(c.text), forward: c.kind == '/', on: true}
	if to, ok := m.searchFrom(c.origin, m.srch.forward, 1); ok && c.op == "" {
		m.row, m.col = to.Row, to.Col
	}
	m.clamp()
}

func (m *Model) runCmdline() tea.Cmd {
	c := m.cmd
	pattern := string(c.text)
	if pattern == "" {
		pattern = c.saved.pattern
	}
	m.cmd = nil
	m.row, m.col = c.origin.Row, c.origin.Col
	if pattern == "" {
		m.msg = "No previous search pattern"
		m.srch = c.saved
		return nil
	}
	m.srch = search{pattern: pattern, forward: c.kind == '/', on: true}
	count := max(c.count, 1)
	to, ok := m.searchFrom(c.origin, m.srch.forward, count)
	if !ok {
		m.msg = "Pattern not found: " + pattern
		m.clamp()
		return nil
	}
	if c.op != "" {
		return m.operate(c.op, c.origin, to, exclusive)
	}
	m.row, m.col = to.Row, to.Col
	m.clamp()
	m.setWant()
	return nil
}

// matchFlags marks the runes of a line that are part of a highlighted match.
func (m Model) matchFlags(row int, re func() *regexp.Regexp) []bool {
	if !m.srch.on || m.srch.pattern == "" {
		return nil
	}
	ms := lineMatches(re(), m.lines[row])
	if len(ms) == 0 {
		return nil
	}
	flags := make([]bool, len(m.lines[row]))
	for _, x := range ms {
		for i := x[0]; i < x[1] && i < len(flags); i++ {
			flags[i] = true
		}
	}
	return flags
}

func (c *cmdline) String() string { return string(c.kind) + string(c.text) }

var _ = strings.TrimSpace
