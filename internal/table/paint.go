package table

import (
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Drawing a table redraws every visible cell on every message, so the cost of one
// cell matters. Two things dominate it and are avoided here: building a styled
// string through lipgloss (the same few styles are used again and again, so each
// one is turned into its escape sequences once), and measuring and cutting text
// with a Unicode-aware routine when almost all of it is plain ASCII.

// lookBase is which of the table's cell styles a cell has.
type lookBase uint8

const (
	lookActive lookBase = iota
	lookSelected
	lookHover
	lookColSelected
	lookRow
	lookAltRow
	lookBases
)

// fgKind is the text colour a cell overrides its style's with.
type fgKind uint8

const (
	fgNone fgKind = iota
	fgPlaceholder
	fgNull
	fgMatch
	fgKinds
)

// lookStyle is the lipgloss style for a base and a colour override.
func (s Styles) lookStyle(base lookBase, fg fgKind) lipgloss.Style {
	var st lipgloss.Style
	switch base {
	case lookActive:
		st = s.Active
	case lookSelected:
		st = s.Selected
	case lookHover:
		st = s.Hover
	case lookColSelected:
		st = s.ColSelected
	case lookRow:
		st = s.Row
	default:
		st = s.AltRow
	}
	switch fg {
	case fgPlaceholder:
		st = st.Foreground(s.PlaceholderFG)
	case fgNull:
		st = st.Foreground(s.NullFG)
	case fgMatch:
		st = st.Foreground(s.MatchFG).Bold(true)
	}
	return st
}

// painter wraps text in the escape sequences of one style.
type painter struct {
	pre, suf string
	slow     bool           // the style could not be reduced to a prefix and suffix
	style    lipgloss.Style // so it is rendered each time
}

func (p painter) wrap(s string) string {
	if p.slow {
		return p.style.Render(s)
	}
	return p.pre + s + p.suf
}

// paintCache holds a painter for each look. It is shared by every copy of the
// model (the model is passed by value) and rebuilt when the styles change.
type paintCache struct {
	mu sync.Mutex
	p  [lookBases][fgKinds]*painter
}

func newPaintCache() *paintCache { return &paintCache{} }

// get returns the painter for a look, building it from styles on first use.
func (c *paintCache) get(styles Styles, base lookBase, fg fgKind) painter {
	if c == nil { // a Model that was not made by New: no cache, build every time
		return paintOf(styles.lookStyle(base, fg))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.p[base][fg]; p != nil {
		return *p
	}
	p := paintOf(styles.lookStyle(base, fg))
	c.p[base][fg] = &p
	return p
}

// paintOf finds a style's escape sequences by rendering a marker through it.
func paintOf(st lipgloss.Style) painter {
	const marker = "\x01"
	out := st.Render(marker)
	i := strings.Index(out, marker)
	if i < 0 { // a style that rewrites its text: fall back to rendering each time
		return painter{slow: true, style: st}
	}
	return painter{pre: out[:i], suf: out[i+len(marker):]}
}

// longSpaces is where runs of spaces are sliced from.
var longSpaces = strings.Repeat(" ", 512)

// spaces returns n spaces (none for n <= 0) without allocating for modest n.
func spaces(n int) string {
	switch {
	case n <= 0:
		return ""
	case n <= len(longSpaces):
		return longSpaces[:n]
	}
	return strings.Repeat(" ", n)
}

// fitText makes a cell's text fit w cells: line breaks and tabs become spaces and
// anything too long ends in an ellipsis. It returns the text and its width. Plain
// ASCII, nearly all of it, is handled without the Unicode machinery.
func fitText(s string, w int) (string, int) {
	ascii, plain := true, true
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; {
		case ch >= 0x80:
			ascii = false
		case ch < 0x20 || ch == 0x7f:
			plain = false // control characters, tabs and newlines included
		}
	}
	if ascii && plain && w >= 2 {
		if len(s) <= w {
			return s, len(s)
		}
		return s[:w-1] + ellipsis, w
	}
	s = ansi.Truncate(oneLine.Replace(s), w, ellipsis)
	return s, ansi.StringWidth(s)
}
