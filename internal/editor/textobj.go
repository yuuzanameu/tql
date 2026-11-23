package editor

import "unicode"

// objResult is the text a text object covers.
type objResult struct {
	start, end Pos
	k          kind
	ok         bool
}

var bracketPairs = map[string][2]rune{
	"(": {'(', ')'}, ")": {'(', ')'}, "b": {'(', ')'},
	"[": {'[', ']'}, "]": {'[', ']'},
	"{": {'{', '}'}, "}": {'{', '}'}, "B": {'{', '}'},
	"<": {'<', '>'}, ">": {'<', '>'},
}

// textObject resolves iw, a", i(, ap and the like, count times, around the cursor.
func (m *Model) textObject(inner bool, key string, count int) objResult {
	switch key {
	case "w", "W":
		return m.wordObject(inner, key == "W", count)
	case "\"", "'", "`":
		return m.quoteObject(inner, []rune(key)[0])
	case "p":
		return m.paragraphObject(inner, count)
	}
	if pair, ok := bracketPairs[key]; ok {
		return m.bracketObject(inner, pair[0], pair[1], count)
	}
	return objResult{}
}

// ---- words ----------------------------------------------------------------------------

func (m *Model) wordObject(inner, big bool, count int) objResult {
	line := m.line()
	if len(line) == 0 {
		return objResult{}
	}
	c := min(m.col, len(line)-1)
	runEnd := func(from int) int { // the last index of the run of the same class as line[from]
		k := class(line[from], big)
		e := from
		for e+1 < len(line) && class(line[e+1], big) == k {
			e++
		}
		return e
	}
	k := class(line[c], big)
	s := c
	for s > 0 && class(line[s-1], big) == k {
		s--
	}
	e := runEnd(c)
	blank := func(i int) bool { return class(line[i], big) == 0 }
	if inner {
		for i := 1; i < count && e+1 < len(line); i++ { // count: more runs of words and blanks
			e = runEnd(e + 1)
		}
		return objResult{Pos{m.row, s}, Pos{m.row, e}, inclusive, true}
	}
	if k == 0 { // on blanks: them and the word after, count times
		for i := 0; i < count && e+1 < len(line); i++ {
			e = runEnd(e + 1)
			if i < count-1 && e+1 < len(line) {
				e = runEnd(e + 1)
			}
		}
		return objResult{Pos{m.row, s}, Pos{m.row, e}, inclusive, true}
	}
	// On a word: it and the blanks after it; the ones before it if nothing follows.
	trail := func(from int) int {
		t := from
		for t+1 < len(line) && blank(t+1) {
			t++
		}
		return t
	}
	t := trail(e)
	hadTrailing := t > e
	e = t
	for i := 1; i < count && e+1 < len(line); i++ {
		e = trail(runEnd(e + 1))
	}
	if !hadTrailing && count == 1 {
		for s > 0 && blank(s-1) {
			s--
		}
	}
	return objResult{Pos{m.row, s}, Pos{m.row, e}, inclusive, true}
}

// ---- quotes ----------------------------------------------------------------------------

// quotePairs pairs up the quote characters of a line. A doubled quote inside a string
// is an escape, as in SQL ('it”s'), not the end of it.
func quotePairs(line []rune, q rune) [][2]int {
	var out [][2]int
	open := -1
	for i := 0; i < len(line); i++ {
		if line[i] != q {
			continue
		}
		switch {
		case open < 0:
			open = i
		case i+1 < len(line) && line[i+1] == q:
			i++
		default:
			out = append(out, [2]int{open, i})
			open = -1
		}
	}
	return out
}

func (m *Model) quoteObject(inner bool, q rune) objResult {
	line := m.line()
	var pair [2]int
	found := false
	for _, p := range quotePairs(line, q) {
		if m.col >= p[0] && m.col <= p[1] {
			pair, found = p, true
			break
		}
		if p[0] > m.col { // not inside one: the next pair on the line
			pair, found = p, true
			break
		}
	}
	if !found {
		return objResult{}
	}
	if inner {
		return objResult{Pos{m.row, pair[0] + 1}, Pos{m.row, pair[1]}, exclusive, true}
	}
	s, e := pair[0], pair[1]
	t := e
	for t+1 < len(line) && unicode.IsSpace(line[t+1]) {
		t++
	}
	if t > e {
		e = t
	} else {
		for s > 0 && unicode.IsSpace(line[s-1]) {
			s--
		}
	}
	return objResult{Pos{m.row, s}, Pos{m.row, e}, inclusive, true}
}

// ---- brackets ---------------------------------------------------------------------------

// stepBack is the position before p in the buffer (across line breaks); ok is false at
// the very start. Empty lines have no characters and are skipped.
func (m *Model) stepBack(p Pos) (Pos, bool) {
	r, c := p.Row, p.Col-1
	for c < 0 {
		r--
		if r < 0 {
			return p, false
		}
		c = len(m.lines[r]) - 1
	}
	return Pos{r, c}, true
}

func (m *Model) stepForward(p Pos) (Pos, bool) {
	r, c := p.Row, p.Col+1
	for c >= len(m.lines[r]) {
		r++
		if r >= len(m.lines) {
			return p, false
		}
		c = 0
		if len(m.lines[r]) > 0 {
			break
		}
	}
	return Pos{r, c}, true
}

// enclosing finds the count-th pair of open/close around p (or at p).
func (m *Model) enclosing(open, close rune, p Pos, count int) (o, c Pos, ok bool) {
	have, depth := 0, 0
	pos := p
	switch m.charAt(p) {
	case open:
		have, o = 1, p
	case close:
		// the pair this closes: look for its opener before it
	}
	for have < count {
		var more bool
		if pos, more = m.stepBack(pos); !more {
			return
		}
		switch m.charAt(pos) {
		case close:
			depth++
		case open:
			if depth > 0 {
				depth--
			} else {
				have++
				o = pos
			}
		}
	}
	depth = 0
	pos = o
	for {
		var more bool
		if pos, more = m.stepForward(pos); !more {
			return
		}
		switch m.charAt(pos) {
		case open:
			depth++
		case close:
			if depth == 0 {
				return o, pos, true
			}
			depth--
		}
	}
}

func (m *Model) bracketObject(inner bool, open, close rune, count int) objResult {
	o, c, ok := m.enclosing(open, close, Pos{m.row, m.col}, count)
	if !ok {
		return objResult{}
	}
	if !inner {
		return objResult{o, c, inclusive, true}
	}
	if o == (Pos{c.Row, c.Col}) {
		return objResult{}
	}
	openEOL := o.Col == len(m.lines[o.Row])-1
	closeBOL := true
	for _, r := range m.lines[c.Row][:c.Col] {
		if !unicode.IsSpace(r) {
			closeBOL = false
		}
	}
	if o.Row < c.Row && openEOL && closeBOL {
		// { on a line of its own and } on one: the inner part is the lines between (d i{ leaves
		// the braces and nothing between them).
		if o.Row+1 > c.Row-1 {
			return objResult{Pos{o.Row, o.Col + 1}, Pos{o.Row, o.Col + 1}, exclusive, true}
		}
		return objResult{Pos{o.Row + 1, 0}, Pos{c.Row - 1, 0}, linewise, true}
	}
	start := Pos{o.Row, o.Col + 1}
	if openEOL {
		start = Pos{o.Row + 1, 0}
	}
	return objResult{start, c, exclusive, true}
}

// ---- paragraphs ----------------------------------------------------------------------------

func (m *Model) paragraphObject(inner bool, count int) objResult {
	blank := func(r int) bool { return len(m.lines[r]) == 0 }
	r1 := m.row
	for r1 > 0 && blank(r1-1) == blank(m.row) {
		r1--
	}
	r2 := m.row
	extend := func(from int) int {
		e := from
		for e+1 < len(m.lines) && blank(e+1) == blank(from) {
			e++
		}
		return e
	}
	r2 = extend(m.row)
	for i := 1; i < count && r2+1 < len(m.lines); i++ {
		r2 = extend(r2 + 1)
	}
	if !inner {
		if r2+1 < len(m.lines) {
			r2 = extend(r2 + 1) // the blank lines (or the paragraph) after it
		} else if !blank(m.row) {
			for r1 > 0 && blank(r1-1) {
				r1-- // the last paragraph takes the blank lines before it
			}
		}
	}
	return objResult{Pos{r1, 0}, Pos{r2, 0}, linewise, true}
}
