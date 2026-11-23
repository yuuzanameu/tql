package table

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// KeyKind marks a column as a primary or foreign key.
type KeyKind int

const (
	KeyNone KeyKind = iota
	KeyPrimary
	KeyForeign
)

// Align is the horizontal alignment of a column's values.
type Align int

const (
	AlignLeft Align = iota
	AlignRight
)

// SortKey orders by one column (an index into the table's columns).
type SortKey struct {
	Col  int
	Desc bool
}

// SortMsg is sent when the user changes the sort by clicking a header's arrow.
// The table does not reorder anything itself: the host applies Keys to its data
// source and calls SetSort.
type SortMsg struct{ Keys []SortKey }

const (
	glyphPK   = "⚷"
	glyphFK   = "⚿"
	arrowAsc  = "▲"
	arrowDesc = "▼"
	nullText  = "(NULL)"

	// arrowW is the room a sortable column's header reserves at its right end:
	// a gap, the arrow, and a digit slot that numbers the keys of a multi-column
	// sort. arrowZone adds the cell padding: that is the clickable area.
	arrowW    = 3
	arrowZone = arrowW + cellPad
)

func keyGlyph(k KeyKind) string {
	if k == KeyForeign {
		return glyphFK
	}
	return glyphPK
}

// headerNaturalWidth is how wide a header needs to be to show everything:
// [key glyph] name [label] [arrow].
func headerNaturalWidth(c Column) int {
	w := ansi.StringWidth(c.Title)
	if c.Label != "" {
		w += 1 + ansi.StringWidth(c.Label)
	}
	if c.Key != KeyNone {
		w += 2
	}
	if c.Sortable {
		w += arrowW
	}
	return w
}

// headerParts is a header laid out for a given width.
type headerParts struct {
	glyph string // "" when dropped
	name  string
	label string // "" when dropped
	fill  int    // spaces between the label and the arrow
	arrow bool   // whether the arrow slot is present
}

// layoutHeader fits a header into c.Width. When it is too narrow things are
// dropped in this order: the key glyph first, then the type label, then the
// arrow; the name is kept longest and truncated last.
func layoutHeader(c Column, sortable bool) headerParts {
	w := c.Width
	p := headerParts{arrow: sortable && ansi.StringWidth(c.Title)+arrowW <= w}
	avail := w
	if p.arrow {
		avail -= arrowW
	}
	p.name = ansi.Truncate(c.Title, avail, ellipsis)
	rem := avail - ansi.StringWidth(p.name)
	if lw := ansi.StringWidth(c.Label); c.Label != "" && rem >= 1+lw {
		p.label = c.Label
		rem -= 1 + lw
	}
	if c.Key != KeyNone && rem >= 2 {
		p.glyph = keyGlyph(c.Key)
		rem -= 2
	}
	p.fill = rem
	return p
}

// sortable reports whether column c has a sort arrow.
func (m Model) sortable(c int) bool { return m.cols[c].Sortable && m.maxSort > 0 }

// arrowShown reports whether column c's header has room for its arrow.
func (m Model) arrowShown(c int) bool {
	return m.sortable(c) && layoutHeader(m.cols[c], true).arrow
}

// sortIndex is the position of column c in the current sort, or -1.
func (m Model) sortIndex(c int) int {
	for i, k := range m.sort {
		if k.Col == c {
			return i
		}
	}
	return -1
}

// SetSort tells the table which sort the data currently has, so it can draw
// the arrows.
func (m *Model) SetSort(keys []SortKey) { m.sort = append([]SortKey(nil), keys...) }

// Sort returns the sort shown in the headers.
func (m Model) Sort() []SortKey { return append([]SortKey(nil), m.sort...) }

// SetMaxSortKeys sets how many columns can be sorted at once; 0 turns sorting
// (and the arrows) off.
// MaxSortKeys is how many columns the table may be sorted by (0: no sort arrows).
func (m Model) MaxSortKeys() int { return m.maxSort }

func (m *Model) SetMaxSortKeys(n int) {
	m.maxSort = max(n, 0)
	m.layout()
}

// nextSort is what a click on column col's arrow turns the sort into. There
// are only two directions, so ▲ stands both for "not sorted" (the source's own
// order) and for an explicit ascending sort: the first click on a column sorts
// it descending, and every click after that just flips the direction.
//
// A plain click makes col the only sort key. With add (shift or alt held) it
// edits the multi-column sort instead: a new column is appended descending, a
// column already in the sort is flipped in place. changed is false when the
// click does nothing (adding past the limit).
func nextSort(cur []SortKey, col int, add bool, limit int) (keys []SortKey, changed bool) {
	idx := -1
	for i, k := range cur {
		if k.Col == col {
			idx = i
		}
	}
	if !add {
		desc := true
		if idx >= 0 {
			desc = !cur[idx].Desc
		}
		return []SortKey{{Col: col, Desc: desc}}, true
	}
	keys = append([]SortKey(nil), cur...)
	switch {
	case idx < 0:
		if len(cur) >= limit {
			return cur, false
		}
		return append(keys, SortKey{Col: col, Desc: true}), true
	default:
		keys[idx].Desc = !keys[idx].Desc
		return keys, true
	}
}

// withoutSort is cur with column col removed (the right-click on an arrow).
// changed is false when col was not part of the sort.
func withoutSort(cur []SortKey, col int) (keys []SortKey, changed bool) {
	for i, k := range cur {
		if k.Col == col {
			keys = append(keys, cur[:i]...)
			return append(keys, cur[i+1:]...), true
		}
	}
	return cur, false
}

// headerZone maps a screen position to a header cell. arrow is true over the
// sort arrow's click zone at the right end of a sortable column's header.
func (m Model) headerZone(sx, sy int) (col int, arrow, ok bool) {
	x, y := sx-m.originX-m.gutterW, sy-m.originY
	if y != 0 || x < 0 || x >= m.viewW || len(m.cols) == 0 {
		return 0, false, false
	}
	col = m.colAt(x)
	end := m.colStart[col] + m.cols[col].Width + 2*cellPad
	return col, m.arrowShown(col) && x+m.xOff >= end-arrowZone, true
}

// renderHeaderCell draws column c's header: [key glyph] name type-label ... arrow.
func (m Model) renderHeaderCell(c int) string {
	col := m.cols[c]
	base := m.styles.Header
	if m.colSel && m.colSelIdx == c {
		base = m.styles.ColHeader
	}
	p := layoutHeader(col, m.sortable(c))
	fg := func(c color.Color) lipgloss.Style { return base.Foreground(c) }

	var sb strings.Builder
	pad := strings.Repeat(" ", cellPad)
	sb.WriteString(base.Render(pad))
	if p.glyph != "" {
		keyColor := m.styles.KeyPK
		if col.Key == KeyForeign {
			keyColor = m.styles.KeyFK
		}
		sb.WriteString(fg(keyColor).Render(p.glyph) + base.Render(" "))
	}
	sb.WriteString(base.Render(p.name))
	if p.label != "" {
		sb.WriteString(base.Render(" ") + fg(m.styles.HeaderLabel).Bold(false).Render(p.label))
	}
	if p.fill > 0 {
		sb.WriteString(base.Render(strings.Repeat(" ", p.fill)))
	}
	if p.arrow {
		sb.WriteString(m.renderArrow(c, base, fg))
	}
	sb.WriteString(base.Render(pad))
	return sb.String()
}

// renderArrow is the gap, arrow and multi-sort digit at a header's right end.
// An unsorted column shows ▲ in a faint colour (the source's own order, which
// is also what "ascending" looks like); a sorted one shows ▲ or ▼ in the accent
// colour. Hovering brightens a faint arrow so it reads as clickable.
func (m Model) renderArrow(c int, base lipgloss.Style, fg func(color.Color) lipgloss.Style) string {
	idx := m.sortIndex(c)
	if idx < 0 {
		color := m.styles.SortIdle
		if m.hdrHover && m.hdrCol == c {
			color = m.styles.SortHover
		}
		return base.Render(" ") + fg(color).Render(arrowAsc) + base.Render(" ")
	}
	glyph := arrowAsc
	if m.sort[idx].Desc {
		glyph = arrowDesc
	}
	digit := " "
	if len(m.sort) > 1 {
		digit = strconv.Itoa(idx + 1)
	}
	return base.Render(" ") + fg(m.styles.SortActive).Render(glyph) + fg(m.styles.SortIdle).Bold(false).Render(digit)
}
