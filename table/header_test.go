package table

import (
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func k(col int, desc bool) SortKey { return SortKey{Col: col, Desc: desc} }

func TestNextSort(t *testing.T) {
	cases := []struct {
		name    string
		cur     []SortKey
		col     int
		add     bool
		limit   int
		want    []SortKey
		changed bool
	}{
		// Two directions only: the first click sorts descending, then it flips.
		{"first click sorts descending", nil, 2, false, 3, []SortKey{k(2, true)}, true},
		{"descending flips to ascending", []SortKey{k(2, true)}, 2, false, 3, []SortKey{k(2, false)}, true},
		{"ascending flips to descending", []SortKey{k(2, false)}, 2, false, 3, []SortKey{k(2, true)}, true},
		{"another column replaces the sort, descending", []SortKey{k(1, false)}, 2, false, 3, []SortKey{k(2, true)}, true},
		{"one key of several becomes the only key, flipped", []SortKey{k(1, false), k(2, true)}, 2, false, 3, []SortKey{k(2, false)}, true},
		{"add appends descending", []SortKey{k(1, true)}, 2, true, 3, []SortKey{k(1, true), k(2, true)}, true},
		{"add flips a column already in the sort", []SortKey{k(1, true), k(2, true)}, 2, true, 3, []SortKey{k(1, true), k(2, false)}, true},
		{"add flips back", []SortKey{k(1, true), k(2, false)}, 2, true, 3, []SortKey{k(1, true), k(2, true)}, true},
		{"add keeps the others' order", []SortKey{k(0, false), k(1, false), k(2, false)}, 1, true, 3, []SortKey{k(0, false), k(1, true), k(2, false)}, true},
		{"add past the limit does nothing", []SortKey{k(0, false), k(1, false), k(2, false)}, 3, true, 3, []SortKey{k(0, false), k(1, false), k(2, false)}, false},
		{"limit 1: adding a second column does nothing", []SortKey{k(0, false)}, 1, true, 1, []SortKey{k(0, false)}, false},
		{"add on empty", nil, 1, true, 3, []SortKey{k(1, true)}, true},
	}
	for _, c := range cases {
		cur := append([]SortKey(nil), c.cur...)
		got, changed := nextSort(c.cur, c.col, c.add, c.limit)
		if changed != c.changed || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v changed=%v, want %v changed=%v", c.name, got, changed, c.want, c.changed)
		}
		if !reflect.DeepEqual(c.cur, cur) {
			t.Errorf("%s: nextSort modified its input", c.name)
		}
	}
}

func TestWithoutSort(t *testing.T) {
	cases := []struct {
		name    string
		cur     []SortKey
		col     int
		want    []SortKey
		changed bool
	}{
		{"only key", []SortKey{k(2, true)}, 2, nil, true},
		{"first of several", []SortKey{k(0, true), k(1, false), k(2, true)}, 0, []SortKey{k(1, false), k(2, true)}, true},
		{"middle", []SortKey{k(0, true), k(1, false), k(2, true)}, 1, []SortKey{k(0, true), k(2, true)}, true},
		{"last", []SortKey{k(0, true), k(1, false)}, 1, []SortKey{k(0, true)}, true},
		{"not sorted", []SortKey{k(0, true)}, 3, []SortKey{k(0, true)}, false},
		{"empty", nil, 0, nil, false},
	}
	for _, c := range cases {
		cur := append([]SortKey(nil), c.cur...)
		got, changed := withoutSort(c.cur, c.col)
		if changed != c.changed || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v changed=%v, want %v changed=%v", c.name, got, changed, c.want, c.changed)
		}
		if !reflect.DeepEqual(c.cur, cur) {
			t.Errorf("%s: withoutSort modified its input", c.name)
		}
	}
}

func TestHeaderTruncationPriority(t *testing.T) {
	col := Column{Title: "name", Label: "string", Key: KeyPrimary}
	cases := []struct {
		width                   int
		glyph, label, name, arr bool
		nameText                string
	}{
		{4 + 1 + 6 + 2 + arrowW, true, true, true, true, "name"}, // everything fits
		{4 + 1 + 6 + arrowW, false, true, true, true, "name"},    // no room for the glyph
		{4 + arrowW, false, false, true, true, "name"},           // only name and arrow
		{4 + 2, true, false, true, false, "name"},                // no arrow, no label; spare cells show the glyph
		{4 + 1, false, false, true, false, "name"},
		{4, false, false, true, false, "name"},
		{3, false, false, true, false, "na…"}, // finally the name itself is cut
	}
	for _, c := range cases {
		col.Width = c.width
		p := layoutHeader(col, true)
		if (p.glyph != "") != c.glyph || (p.label != "") != c.label || p.arrow != c.arr || p.name != c.nameText {
			t.Errorf("width %d: %+v, want glyph=%v label=%v arrow=%v name=%q", c.width, p, c.glyph, c.label, c.arr, c.nameText)
		}
		used := ansi.StringWidth(p.name) + p.fill
		if p.arrow {
			used += arrowW
		}
		if p.label != "" {
			used += 1 + len(p.label)
		}
		if p.glyph != "" {
			used += 2
		}
		if used != c.width {
			t.Errorf("width %d: header lays out %d cells", c.width, used)
		}
	}
	// Not sortable: no arrow slot is ever reserved.
	col.Width = 20
	if p := layoutHeader(col, false); p.arrow {
		t.Error("unsortable column got an arrow")
	}
}

func metaModel(rows int) Model {
	data := make([][]string, rows)
	for i := range data {
		data[i] = []string{fmt.Sprint(i + 1), fmt.Sprintf("name%d", i), "x", "y"}
	}
	cols := FitColumns([]Column{
		{Title: "id", Label: "int64", Key: KeyPrimary, Sortable: true, Align: AlignRight},
		{Title: "name", Label: "string", Sortable: true},
		{Title: "city", Label: "string", Key: KeyForeign, Sortable: true},
		{Title: "notes", Label: "string"}, // not sortable
	}, data, 4, 30)
	m := New(WithColumns(cols), WithData(NewStaticData(data)))
	m.SetMaxSortKeys(3)
	m.SetSize(120, 20)
	m.SetOrigin(0, 0)
	return m
}

func headerLine(m Model) string { return strings.Split(ansi.Strip(m.View()), "\n")[0] }

// arrow renders column c's arrow slot as the header would.
func arrow(m Model, c int) string {
	return m.renderArrow(c, m.styles.Header, func(col color.Color) lipgloss.Style { return m.styles.Header.Foreground(col) })
}

func TestHeaderShowsGlyphsLabelsAndArrows(t *testing.T) {
	m := metaModel(5)
	h := headerLine(m)
	for _, want := range []string{"⚷ id int64", "name string", "⚿ city string", "notes string"} {
		if !strings.Contains(h, want) {
			t.Errorf("%q missing from header %q", want, h)
		}
	}

	// Every sortable header shows ▲ at rest (the source's own order reads as
	// "ascending"); the unsortable "notes" column never has an arrow.
	if strings.Count(h, "▲") != 3 || strings.Contains(h, "▼") || strings.Contains(h, "↕") {
		t.Errorf("idle arrows: %q", h)
	}
	if strings.Index(h, "notes") < strings.LastIndex(h, "▲") {
		t.Errorf("the unsortable column must not carry an arrow: %q", h)
	}

	// Hovering brightens that column's arrow only; the text does not move.
	idle := arrow(m, 1)
	m, _ = m.Update(tea.MouseMotionMsg{X: m.gutterW + m.colStart[1] + 3, Y: 0})
	if headerLine(m) != h {
		t.Errorf("hovering must not move anything:\n%q\n%q", h, headerLine(m))
	}
	if hover := arrow(m, 1); hover == idle || ansi.Strip(hover) != ansi.Strip(idle) {
		t.Errorf("the hovered arrow should differ in colour only: %q vs %q", idle, hover)
	}
	if arrow(m, 2) != arrow(metaModel(5), 2) {
		t.Error("an arrow that is not hovered keeps its resting colour")
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: 500, Y: 30})
	if arrow(m, 1) != idle {
		t.Error("the arrow returns to its resting colour when the pointer leaves")
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: m.gutterW + m.colStart[3] + 3, Y: 0}) // unsortable header
	if got := headerLine(m); got != h {
		t.Errorf("hovering an unsortable header changes nothing: %q", got)
	}

	// A sorted column draws the same ▲ in the accent colour, so it stands out from
	// the faint ones; descending flips it to ▼.
	m.SetSort([]SortKey{k(1, false)})
	if got := headerLine(m); got != h {
		t.Errorf("an ascending sort looks like the idle header apart from colour: %q", got)
	}
	if a := arrow(m, 1); a == idle || ansi.Strip(a) != ansi.Strip(idle) {
		t.Errorf("ascending arrow should be the accent colour: %q vs idle %q", a, idle)
	}
	m.SetSort([]SortKey{k(1, true)})
	if got := headerLine(m); strings.Count(got, "▼") != 1 || strings.Count(got, "▲") != 2 {
		t.Errorf("descending: %q", got)
	}
	m.SetSort([]SortKey{k(2, true), k(0, true)})
	if got := headerLine(m); !strings.Contains(got, "▼1") || !strings.Contains(got, "▼2") {
		t.Errorf("multi sort numbering: %q", got)
	}
	m.SetSort([]SortKey{k(2, false), k(0, true)})
	if got := headerLine(m); !strings.Contains(got, "▲1") || !strings.Contains(got, "▼2") {
		t.Errorf("mixed directions: %q", got)
	}

	// Sorting switched off: no arrows at all, and no room reserved for them.
	m.SetMaxSortKeys(0)
	m.SetSort(nil)
	m.SetSize(120, 20)
	if got := headerLine(m); strings.ContainsAny(got, "▲▼↕") {
		t.Errorf("sorting off: %q", got)
	}
}

func TestHeaderCellsAlwaysMatchTheirColumnWidth(t *testing.T) {
	for w := 3; w <= 22; w++ {
		for _, col := range []Column{
			{Title: "name", Label: "string", Key: KeyForeign, Sortable: true},
			{Title: "a_rather_long_column_name", Label: "string[]", Sortable: true},
			{Title: "id"},
		} {
			col.Width = w
			m := New(WithColumns([]Column{col}), WithData(NewStaticData([][]string{{"x"}})))
			m.SetMaxSortKeys(3)
			m.SetSize(80, 10)
			for _, sorted := range [][]SortKey{nil, {k(0, false)}, {k(0, true), k(1, false)}} {
				m.SetSort(sorted)
				if got := ansi.StringWidth(m.renderHeaderCell(0)); got != w+2*cellPad {
					t.Errorf("%+v sort %v: header cell is %d wide, want %d", col, sorted, got, w+2*cellPad)
				}
			}
		}
	}
}

func TestFitColumnsAccountsForHeaders(t *testing.T) {
	cols := []Column{
		{Title: "id", Label: "int64", Key: KeyPrimary, Sortable: true, Align: AlignRight},
		{Title: "x"},
		{Title: "a_very_long_title_indeed", Label: "string", Sortable: true},
	}
	got := FitColumns(cols, [][]string{{"1", "wide value here", "z"}}, 4, 20)
	if got[0].Width != headerNaturalWidth(cols[0]) || got[0].Width != 2+1+5+2+arrowW {
		t.Errorf("id width %d", got[0].Width)
	}
	if got[1].Width != len("wide value here") {
		t.Errorf("content wider than the header wins: %d", got[1].Width)
	}
	if got[2].Width != 20 {
		t.Errorf("capped at maxW: %d", got[2].Width)
	}
	if got[0].Align != AlignRight || got[0].Key != KeyPrimary || !got[0].Sortable || got[0].Label != "int64" {
		t.Errorf("metadata lost: %+v", got[0])
	}
	if cols[0].Width != 0 {
		t.Error("FitColumns must not modify its input")
	}
}

// arrowXY and titleXY are screen positions inside a column's header.
func arrowXY(m Model, c int) (int, int) {
	end := m.gutterW + m.colStart[c] + m.cols[c].Width + 2*cellPad - m.xOff
	return end - 2, 0
}
func titleXY(m Model, c int) (int, int) { return m.gutterW + m.colStart[c] + 2 - m.xOff, 0 }

// click delivers a click and returns the SortMsg it produced, if any.
func click(m Model, x, y int, mod tea.KeyMod) (Model, *SortMsg) {
	m, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
	if cmd == nil {
		return m, nil
	}
	if sm, ok := cmd().(SortMsg); ok {
		return m, &sm
	}
	return m, nil
}

// rightClick delivers a right-click and returns the SortMsg it produced, if any.
func rightClick(m Model, x, y int) (Model, *SortMsg) {
	m, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
	if cmd == nil {
		return m, nil
	}
	if sm, ok := cmd().(SortMsg); ok {
		return m, &sm
	}
	return m, nil
}

func TestSortClicks(t *testing.T) {
	m := metaModel(5)

	// Clicking the arrow zone of a sortable column asks for a sort; the table
	// itself does not change until the host calls SetSort. The first click
	// sorts descending, later ones flip.
	x, y := arrowXY(m, 1)
	m, sm := click(m, x, y, 0)
	if sm == nil || !reflect.DeepEqual(sm.Keys, []SortKey{k(1, true)}) {
		t.Fatalf("first click: %+v", sm)
	}
	if len(m.Sort()) != 0 {
		t.Error("the table must not apply the sort itself")
	}
	if _, ok := m.SelectedColumn(); ok {
		t.Error("an arrow click must not select the column")
	}
	for i, want := range []bool{false, true, false} { // flips: asc, desc, asc
		m.SetSort(sm.Keys)
		m, sm = click(m, x, y, 0)
		if sm == nil || !reflect.DeepEqual(sm.Keys, []SortKey{k(1, want)}) {
			t.Fatalf("click %d: %+v, want desc=%v", i+2, sm, want)
		}
	}

	// Shift (or alt) adds a second key, descending.
	m.SetSort([]SortKey{k(1, false)})
	x0, y0 := arrowXY(m, 0)
	for _, mod := range []tea.KeyMod{tea.ModShift, tea.ModAlt} {
		_, sm = click(m, x0, y0, mod)
		if sm == nil || !reflect.DeepEqual(sm.Keys, []SortKey{k(1, false), k(0, true)}) {
			t.Fatalf("mod %v: %+v", mod, sm)
		}
	}

	// Right-click on a sorted column's arrow removes it from the sort...
	m.SetSort([]SortKey{k(1, false), k(0, true)})
	if _, sm = rightClick(m, x0, y0); sm == nil || !reflect.DeepEqual(sm.Keys, []SortKey{k(1, false)}) {
		t.Fatalf("right-click: %+v", sm)
	}
	m.SetSort([]SortKey{k(1, false)})
	if _, sm = rightClick(m, x, y); sm == nil || len(sm.Keys) != 0 {
		t.Fatalf("right-click on the only key clears the sort: %+v", sm)
	}
	// ...and does nothing on a column that is not sorted, or off the arrow.
	if _, sm = rightClick(m, x0, y0); sm != nil {
		t.Errorf("right-click on an unsorted column: %+v", sm)
	}
	tx1, ty1 := titleXY(m, 1)
	if _, sm = rightClick(m, tx1, ty1); sm != nil {
		t.Errorf("right-click on the title: %+v", sm)
	}

	// The rest of the header selects the column instead of sorting.
	tx, ty := titleXY(m, 1)
	m, sm = click(m, tx, ty, 0)
	if sm != nil {
		t.Errorf("clicking the title must not sort: %+v", sm)
	}
	if c, ok := m.SelectedColumn(); !ok || c != 1 {
		t.Errorf("title click should select the column: %v %v", c, ok)
	}

	// An unsortable column has no arrow zone: its right end selects too.
	nx, ny := arrowXY(m, 3)
	m, sm = click(m, nx, ny, 0)
	if sm != nil {
		t.Errorf("unsortable column sorted: %+v", sm)
	}
	if c, ok := m.SelectedColumn(); !ok || c != 3 {
		t.Errorf("selected %v %v", c, ok)
	}

	// Adding past the limit does nothing; sorting off disables the zone.
	m.SetSort([]SortKey{k(0, false), k(1, false), k(2, false)})
	m.SetMaxSortKeys(3)
	m.cols = append(m.cols, Column{Title: "extra", Width: 8, Sortable: true})
	m.SetColumns(m.cols)
	ex, ey := arrowXY(m, 4)
	if _, sm = click(m, ex, ey, tea.ModShift); sm != nil {
		t.Errorf("past the limit: %+v", sm)
	}
	m.SetMaxSortKeys(0)
	if _, sm = click(m, x, y, 0); sm != nil {
		t.Error("sorting off: arrow clicks do nothing")
	}
}

func TestSortZoneFollowsHorizontalScroll(t *testing.T) {
	cols := []Column{}
	for i := 0; i < 8; i++ {
		cols = append(cols, Column{Title: fmt.Sprintf("column_%d", i), Width: 14, Sortable: true})
	}
	m := New(WithColumns(cols), WithData(NewStaticData([][]string{{"x"}})))
	m.SetMaxSortKeys(2)
	m.SetSize(50, 10)
	m.SetOrigin(0, 0)
	m.scrollX(37)

	// Column 3 is on screen but its right end may be clipped: whichever it is,
	// a click where its arrow is drawn sorts, and a click on clipped space does not.
	var sorted, selected int
	for x := m.gutterW; x < m.gutterW+m.viewW; x++ {
		_, sm := click(m, x, 0, 0)
		if sm != nil {
			sorted++
		} else {
			selected++
		}
	}
	if sorted == 0 || selected == 0 {
		t.Errorf("a scrolled header should have both zones: sort=%d select=%d", sorted, selected)
	}
	// Every sort zone sits at the right end of a cell.
	for x := m.gutterW; x < m.gutterW+m.viewW; x++ {
		col, arrow, ok := m.headerZone(x, 0)
		if !ok {
			t.Fatalf("x=%d is on the header", x)
		}
		end := m.colStart[col] + m.cols[col].Width + 2*cellPad
		if arrow != (x-m.gutterW+m.xOff >= end-arrowZone) {
			t.Errorf("x=%d col %d: arrow=%v inconsistent with cell end %d", x, col, arrow, end)
		}
	}
}

func TestNullsAndAlignment(t *testing.T) {
	rows := []Cell{{Text: "7"}, {Text: "a"}, {Null: true}}
	d := &fixedRow{cells: rows}
	m := New(WithColumns([]Column{
		{Title: "n", Width: 6, Align: AlignRight},
		{Title: "s", Width: 6},
		{Title: "z", Width: 8},
	}), WithData(d))
	m.SetSize(60, 10)
	m.active = Pos{9, 9} // no visible cell is active

	plain := ansi.Strip(m.renderCell(0, 0))
	if plain != " "+"     7"+" " {
		t.Errorf("numbers are right aligned: %q", plain)
	}
	if got := ansi.Strip(m.renderCell(0, 1)); got != " a      " {
		t.Errorf("text is left aligned: %q", got)
	}
	nullCell := m.renderCell(0, 2)
	if ansi.Strip(nullCell) != " (NULL)   " {
		t.Errorf("NULL text: %q", ansi.Strip(nullCell))
	}
	if !strings.HasPrefix(nullCell, prefixOf(m.styles.Row.Foreground(m.styles.NullFG))) {
		t.Errorf("NULL should be dim: %q", nullCell)
	}

	// An active NULL keeps the active style (it must stay readable).
	m.moveTo(0, 2)
	active := m.renderCell(0, 2)
	if strings.Contains(active, prefixOf(m.styles.Row.Foreground(m.styles.NullFG))) {
		t.Error("active NULL cell should not be dimmed")
	}
	if !strings.Contains(ansi.Strip(active), "(NULL)") {
		t.Errorf("active NULL: %q", ansi.Strip(active))
	}

	// A NULL in a narrow column truncates like any text; an empty string is not NULL.
	m.cols[2].Width = 4
	if got := ansi.Strip(m.renderCell(0, 2)); !strings.Contains(got, "…") {
		t.Errorf("narrow NULL: %q", got)
	}
	d.cells[2] = Cell{Text: ""}
	m.cols[2].Width = 8
	m.moveTo(0, 0)
	if got := ansi.Strip(m.renderCell(0, 2)); strings.Contains(got, "NULL") {
		t.Errorf("an empty string is not NULL: %q", got)
	}
}

// fixedRow is a one-row Data.
type fixedRow struct{ cells []Cell }

func (d *fixedRow) Len() (int, bool) { return 1, true }
func (d *fixedRow) Row(i int) ([]Cell, bool) {
	if i != 0 {
		return nil, false
	}
	return d.cells, true
}
func (d *fixedRow) Want(int, int) tea.Cmd { return nil }
