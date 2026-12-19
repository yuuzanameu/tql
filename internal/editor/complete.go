package editor

import (
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/theme"
)

// Completion: a popup of words that continue what is being typed, in the manner of
// nvim-cmp. It opens by itself while typing in Insert mode, Tab opens it on demand,
// ctrl+n / ctrl+p (and the arrows) move through it, enter confirms the highlighted item
// (the first one when none was chosen, as nvim-cmp's confirm with select = true does),
// and anything else leaves it. esc closes it and leaves Insert mode. Candidates, in
// this order: SQL keywords, words already in the buffer, then what the owner supplies
// through SetCandidates (tables, then columns).

// Candidate is a word the owner offers: Kind is the label shown beside it ("table",
// "column").
type Candidate struct {
	Text string
	Kind string
}

type item struct{ text, kind string }

type completion struct {
	on    bool // completion is enabled for this editor
	open  bool
	items []item
	sel   int
	off   int // the first item shown
	start int // the column where the word being completed starts
	cands []Candidate
}

const (
	popupRows = 8   // items shown at once
	maxItems  = 200 // items kept
)

// SetCompletion turns the popup on or off (it is off for a bare editor).
func (m *Model) SetCompletion(on bool) {
	m.comp.on = on
	if !on {
		m.comp.open = false
	}
}

// SetCandidates sets the words the owner offers (table and column names).
func (m *Model) SetCandidates(c []Candidate) { m.comp.cands = c }

// Completing reports whether the popup is open.
func (m Model) Completing() bool { return m.comp.open && m.mode == Insert }

// WantsKey reports whether the editor takes this key although it is a ctrl key the
// app would otherwise use itself: ctrl+n and ctrl+p in Insert mode (they open or move
// in the popup, and never open the new-connection form from there).
func (m Model) WantsKey(ev tea.KeyPressMsg) bool {
	if !m.comp.on || m.mode != Insert {
		return false
	}
	s := ev.String()
	return s == "ctrl+n" || s == "ctrl+p"
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// wordStart is the column where the word ending at the cursor starts.
func (m Model) wordStart() int {
	line := m.line()
	c := m.col
	for c > 0 && isWordRune(line[c-1]) {
		c--
	}
	return c
}

// completionKey handles the keys the popup owns. It reports whether it used the key.
func (m *Model) completionKey(key string) bool {
	if !m.comp.on {
		return false
	}
	if !m.comp.open {
		if key == "ctrl+n" || key == "ctrl+p" {
			m.refreshCompletion(true) // as in Vim: ask for the popup (never the app's key here)
			return true
		}
		if key == "tab" {
			// Tab asks for the popup where there is something to complete: after a word,
			// or after a dot. Elsewhere it indents, as ever.
			line := m.line()
			if m.col > 0 && (isWordRune(line[m.col-1]) || line[m.col-1] == '.') {
				m.refreshCompletion(true)
				return m.comp.open
			}
		}
		return false
	}
	switch key {
	case "ctrl+n", "down":
		m.moveSel(1)
	case "ctrl+p", "up":
		m.moveSel(-1)
	case "enter", "tab":
		m.confirmCompletion()
	case "esc":
		m.comp.open = false
		return false // and the key leaves Insert mode as usual
	default:
		return false
	}
	return true
}

func (m *Model) moveSel(d int) {
	n := len(m.comp.items)
	if n == 0 {
		return
	}
	m.comp.sel = (m.comp.sel + d + n) % n
	if m.comp.sel < m.comp.off {
		m.comp.off = m.comp.sel
	}
	if m.comp.sel >= m.comp.off+popupRows {
		m.comp.off = m.comp.sel - popupRows + 1
	}
	if d > 0 && m.comp.sel == 0 {
		m.comp.off = 0
	}
	if d < 0 && m.comp.sel == n-1 {
		m.comp.off = max(n-popupRows, 0)
	}
}

// confirmCompletion replaces the word being typed with the highlighted item.
func (m *Model) confirmCompletion() {
	c := m.comp
	m.comp.open = false
	if c.sel < 0 || c.sel >= len(c.items) {
		return
	}
	line := m.line()
	text := []rune(c.items[c.sel].text)
	m.lines[m.row] = append(append(line[:c.start:c.start], text...), line[m.col:]...)
	m.col = c.start + len(text)
}

// refreshCompletion works out the items for the word before the cursor and opens or
// closes the popup. force opens it even for an empty word (after a dot).
func (m *Model) refreshCompletion(force bool) {
	if !m.comp.on || m.mode != Insert {
		m.comp.open = false
		return
	}
	start := m.wordStart()
	prefix := string(m.line()[start:m.col])
	if prefix == "" && !force {
		m.comp.open = false
		return
	}
	items := m.matches(prefix, start)
	// A lone match that is what was typed has nothing to add.
	if len(items) == 0 || (!force && len(items) == 1 && strings.EqualFold(items[0].text, prefix)) {
		m.comp.open = false
		return
	}
	m.comp.items, m.comp.start, m.comp.open = items, start, true
	m.comp.sel, m.comp.off = 0, 0
}

// matches lists the candidates that continue prefix, in source order.
func (m *Model) matches(prefix string, start int) []item {
	lp := strings.ToLower(prefix)
	upper := len(prefix) >= 2 && prefix == strings.ToUpper(prefix) && strings.ToLower(prefix) != strings.ToUpper(prefix)
	seen := map[string]bool{}
	var out []item
	add := func(group []item) {
		sort.SliceStable(group, func(i, j int) bool { return strings.ToLower(group[i].text) < strings.ToLower(group[j].text) })
		for _, it := range group {
			k := strings.ToLower(it.text)
			if seen[k] || !strings.HasPrefix(k, lp) || len(out) >= maxItems {
				continue
			}
			seen[k] = true
			out = append(out, it)
		}
	}
	var kw []item
	for _, k := range sqlKeywords {
		t := k
		if upper {
			t = strings.ToUpper(k)
		}
		kw = append(kw, item{t, "keyword"})
	}
	add(kw)
	var words []item
	for _, w := range m.bufferWords(start) {
		words = append(words, item{w, "word"})
	}
	add(words)
	for _, kind := range []string{"table", "column"} {
		var group []item
		for _, c := range m.comp.cands {
			if c.Kind == kind {
				group = append(group, item{c.Text, c.Kind})
			}
		}
		add(group)
	}
	var rest []item // any other kind the owner supplies
	for _, c := range m.comp.cands {
		if c.Kind != "table" && c.Kind != "column" {
			rest = append(rest, item{c.Text, c.Kind})
		}
	}
	add(rest)
	return out
}

// bufferWords are the words in the text, except the one being typed.
func (m Model) bufferWords(start int) []string {
	seen := map[string]bool{}
	var out []string
	for r, l := range m.lines {
		i := 0
		for i < len(l) {
			if !isWordRune(l[i]) {
				i++
				continue
			}
			j := i
			for j < len(l) && isWordRune(l[j]) {
				j++
			}
			w := string(l[i:j])
			typing := r == m.row && i == start
			if !typing && len(w) >= 3 && !unicode.IsDigit(l[i]) && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
			i = j
		}
	}
	return out
}

// ---- drawing -------------------------------------------------------------------------

var (
	popBG    = lipgloss.Color(theme.HexChrome)
	popSelBG = lipgloss.Color(theme.HexHighlight)
	popText  = lipgloss.NewStyle().Background(popBG).Foreground(lipgloss.Color("#B5C0C0"))
	popKind  = lipgloss.NewStyle().Background(popBG).Foreground(lipgloss.Color("#657B83"))
	popSelT  = lipgloss.NewStyle().Background(popSelBG).Foreground(lipgloss.Color("#EEE8D5")).Bold(true)
	popSelK  = lipgloss.NewStyle().Background(popSelBG).Foreground(lipgloss.Color("#93A1A1"))
)

// overlayPopup draws the popup over the rows of the view, below the word being
// completed (above it when there is no room below).
func (m Model) overlayPopup(out []string, top int, segs []seg, cr int) {
	c := m.comp
	if !c.open || !m.focused || len(c.items) == 0 {
		return
	}
	s := segs[cr]
	w := 0
	for i := max(s.from, 0); i < c.start && i < s.to; i++ {
		w += rw(m.lines[s.row][i])
	}
	x := m.gutterW() + w
	y := cr - top
	n := min(popupRows, len(c.items))
	tw, kw := 0, 0
	for _, it := range c.items {
		tw = max(tw, ansi.StringWidth(it.text))
		kw = max(kw, ansi.StringWidth(it.kind))
	}
	pw := min(tw+kw+4, m.width)
	if x+pw > m.width {
		x = max(m.width-pw, 0)
	}
	first := y + 1
	if first+n > m.rows() && y-n >= 0 {
		first = y - n
	}
	for i := 0; i < n; i++ {
		row := first + i
		if row < 0 || row >= len(out) || row >= m.rows() {
			continue
		}
		it := c.items[c.off+i]
		txt, kind := popText, popKind
		if c.off+i == c.sel {
			txt, kind = popSelT, popSelK
		}
		name := ansi.Truncate(it.text, max(pw-kw-4, 1), "…")
		gap := max(pw-2-ansi.StringWidth(name)-ansi.StringWidth(it.kind), 1)
		cell := txt.Render(" "+name+strings.Repeat(" ", gap)) + kind.Render(it.kind+" ")
		out[row] = ansi.Cut(out[row], 0, x) + cell + ansi.Cut(out[row], x+pw, m.width)
	}
}
