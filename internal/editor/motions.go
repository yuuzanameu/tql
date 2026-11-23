package editor

import "unicode"

// kind says what a motion covers when an operator is applied to it.
type kind int

const (
	exclusive kind = iota // up to, not including, the target
	inclusive             // including the target
	linewise              // whole lines
)

func class(r rune, big bool) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case big:
		return 1
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

func (m *Model) charAt(p Pos) rune {
	if p.Row < 0 || p.Row >= len(m.lines) || p.Col < 0 || p.Col >= len(m.lines[p.Row]) {
		return ' '
	}
	return m.lines[p.Row][p.Col]
}

// wordForward is w (or W): the start of the next word. An empty line is a word.
func (m *Model) wordForward(p Pos, big bool) Pos {
	r, c := p.Row, p.Col
	line := m.lines[r]
	if c < len(line) {
		if k := class(line[c], big); k != 0 {
			for c < len(line) && class(line[c], big) == k {
				c++
			}
		}
	}
	for {
		for c < len(line) && class(line[c], big) == 0 {
			c++
		}
		if c < len(line) {
			return Pos{r, c}
		}
		if r+1 >= len(m.lines) {
			return Pos{r, len(line)}
		}
		r++
		line, c = m.lines[r], 0
		if len(line) == 0 {
			return Pos{r, 0}
		}
	}
}

// wordBackward is b (or B): the start of the word before the cursor.
func (m *Model) wordBackward(p Pos, big bool) Pos {
	r, c := p.Row, p.Col
	for {
		if c > 0 {
			c--
		} else {
			if r == 0 {
				return Pos{0, 0}
			}
			r--
			if len(m.lines[r]) == 0 {
				return Pos{r, 0}
			}
			c = len(m.lines[r]) - 1
		}
		if c < len(m.lines[r]) && class(m.lines[r][c], big) != 0 {
			break
		}
	}
	k := class(m.lines[r][c], big)
	for c > 0 && class(m.lines[r][c-1], big) == k {
		c--
	}
	return Pos{r, c}
}

// wordEnd is e (or E): the end of the word under or after the cursor.
func (m *Model) wordEnd(p Pos, big bool) Pos {
	r, c := p.Row, p.Col
	advance := func() bool {
		if c+1 < len(m.lines[r]) {
			c++
			return true
		}
		if r+1 >= len(m.lines) {
			return false
		}
		r++
		c = 0
		return true
	}
	if !advance() {
		return p
	}
	for c >= len(m.lines[r]) || class(m.lines[r][c], big) == 0 {
		if !advance() {
			return Pos{r, max(len(m.lines[r])-1, 0)}
		}
	}
	k := class(m.lines[r][c], big)
	for c+1 < len(m.lines[r]) && class(m.lines[r][c+1], big) == k {
		c++
	}
	return Pos{r, c}
}

// paragraph is } (dir 1) or { (dir -1): the next or previous empty line.
func (m *Model) paragraph(p Pos, dir int) Pos {
	r := p.Row
	n := len(m.lines)
	for r >= 0 && r < n && len(m.lines[r]) == 0 { // leave the blank lines we start in
		r += dir
	}
	for r >= 0 && r < n && len(m.lines[r]) != 0 {
		r += dir
	}
	switch {
	case r < 0:
		return Pos{0, 0}
	case r >= n:
		return Pos{n - 1, len(m.lines[n-1])}
	}
	return Pos{r, 0}
}

// match is %: the bracket that pairs with the one under (or after) the cursor.
func (m *Model) match(p Pos) (Pos, bool) {
	open, close := "([{", ")]}"
	line := m.lines[p.Row]
	c := p.Col
	for c < len(line) && !isBracket(line[c]) {
		c++
	}
	if c >= len(line) {
		return p, false
	}
	ch := line[c]
	dir, want := 1, rune(0)
	for i, o := range open {
		if ch == o {
			want = rune(close[i])
		}
		if ch == rune(close[i]) {
			dir, want = -1, o
		}
	}
	depth := 0
	r := p.Row
	i := c
	for {
		cur := m.lines[r]
		for ; i >= 0 && i < len(cur); i += dir {
			switch cur[i] {
			case ch:
				depth++
			case want:
				depth--
				if depth == 0 {
					return Pos{r, i}, true
				}
			}
		}
		r += dir
		if r < 0 || r >= len(m.lines) {
			return p, false
		}
		if dir == 1 {
			i = 0
		} else {
			i = len(m.lines[r]) - 1
		}
	}
}

func isBracket(r rune) bool {
	switch r {
	case '(', ')', '[', ']', '{', '}':
		return true
	}
	return false
}

// find is f, F, t and T on the current line, count times.
func (m *Model) find(p Pos, kindKey string, ch rune, count int) (Pos, bool) {
	line := m.lines[p.Row]
	c := p.Col
	step := 1
	if kindKey == "F" || kindKey == "T" {
		step = -1
	}
	for n := 0; n < count; n++ {
		i := c + step
		// t and T stop short of the character; repeating them must not stay put.
		if (kindKey == "t" || kindKey == "T") && n == 0 && m.lastFind.kind == kindKey && m.lastFind.ch == ch && m.repeating {
			i += step
		}
		for ; i >= 0 && i < len(line) && line[i] != ch; i += step {
		}
		if i < 0 || i >= len(line) {
			return p, false
		}
		c = i
	}
	if kindKey == "t" {
		c--
	} else if kindKey == "T" {
		c++
	}
	return Pos{p.Row, c}, true
}
