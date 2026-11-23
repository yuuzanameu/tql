package table

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func sample(nrows, ncols int) Model {
	headers := make([]Column, ncols)
	for i := range headers {
		headers[i] = Column{Title: fmt.Sprintf("col%d", i)}
	}
	rows := make([][]string, nrows)
	for r := range rows {
		rows[r] = make([]string, ncols)
		for c := range rows[r] {
			rows[r][c] = fmt.Sprintf("r%d-c%d %s", r, c, strings.Repeat("x", 40))
		}
	}
	m := New(WithColumns(FitColumns(headers, rows, 4, 12)), WithRows(rows))
	return m
}

func TestRenderedLinesMatchSize(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {20, 5}, {200, 100}, {1, 3}, {40, 1}} {
		m := sample(50, 10)
		m.SetSize(sz[0], sz[1])
		if m.Width() == 0 {
			continue
		}
		out := m.View()
		lines := strings.Split(out, "\n")
		if len(lines) > sz[1] || m.Height() != len(lines) {
			t.Errorf("size %v: height %d, lines %d", sz, m.Height(), len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w != m.Width() || w > sz[0] {
				t.Errorf("size %v line %d width %d want %d", sz, i, w, m.Width())
			}
		}
	}
}

func TestFillsThePaneSoTheScrollbarStaysAtTheBottom(t *testing.T) {
	m := sample(3, 2)
	m.SetSize(200, 50)
	// The body is as tall as the pane, not the rows: the horizontal scrollbar is
	// anchored at the bottom (by the footer), not riding under the last row.
	if m.Height() != 50 || m.bodyH != 48 || m.vbar || !m.hbar {
		t.Fatalf("height %d bodyH %d vbar %v hbar %v", m.Height(), m.bodyH, m.vbar, m.hbar)
	}
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 50 {
		t.Fatalf("%d lines", len(lines))
	}
	if strings.TrimSpace(ansi.Strip(lines[4])) != "" || strings.TrimSpace(ansi.Strip(lines[47])) != "" {
		t.Errorf("below the last row nothing is drawn: %q", ansi.Strip(lines[4]))
	}
	if !strings.Contains(lines[49], "▀") {
		t.Errorf("the scrollbar is the last line: %q", ansi.Strip(lines[49]))
	}
	for i, l := range lines {
		if ansi.StringWidth(l) != m.Width() {
			t.Errorf("line %d is %d wide, want %d", i, ansi.StringWidth(l), m.Width())
		}
	}
}

func TestKeyboardScrollsToActive(t *testing.T) {
	m := sample(50, 10)
	m.SetSize(40, 10)
	for range 9 {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	}
	if m.active.Col != 9 || m.xOff+m.viewW != m.totalW {
		t.Fatalf("col %d xOff %d viewW %d total %d", m.active.Col, m.xOff, m.viewW, m.totalW)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.active.Row != 49 || m.yOff+m.bodyH != 50 {
		t.Fatalf("row %d yOff %d bodyH %d", m.active.Row, m.yOff, m.bodyH)
	}
}

func TestMouse(t *testing.T) {
	m := sample(50, 10)
	m.SetSize(40, 10)
	m.SetOrigin(5, 3)

	// Header and out-of-bounds hit nothing.
	if _, ok := m.cellAt(6, 3); ok {
		t.Error("header should not be a cell")
	}
	// The gutter isn't a cell.
	if _, ok := m.cellAt(5, 4); ok {
		t.Error("gutter should not be a cell")
	}
	g := m.gutterW
	// First body line, first column.
	c, ok := m.cellAt(5+g+1, 4)
	if !ok || c != (Pos{0, 0}) {
		t.Fatalf("got %v %v", c, ok)
	}

	// Hover is independent of the active cell.
	m, _ = m.Update(tea.MouseMotionMsg{X: 5 + g + 1, Y: 5})
	if !m.hasHover || m.hover != (Pos{1, 0}) || m.active != (Pos{0, 0}) {
		t.Fatalf("hover %v active %v", m.hover, m.active)
	}
	// Click sets the active cell.
	m, _ = m.Update(tea.MouseClickMsg{X: 5 + g + 1, Y: 6, Button: tea.MouseLeft})
	if m.active != (Pos{2, 0}) {
		t.Fatalf("active %v", m.active)
	}

	// Wheel: vertical, then shift = horizontal; hover follows the content.
	m, _ = m.Update(tea.MouseWheelMsg{X: 5 + g + 1, Y: 5, Button: tea.MouseWheelDown})
	if m.yOff != wheelRows || m.hover.Row != 1+wheelRows {
		t.Fatalf("yOff %d hover %v", m.yOff, m.hover)
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 5 + g + 1, Y: 5, Button: tea.MouseWheelDown, Mod: tea.ModShift})
	if m.xOff != wheelCols {
		t.Fatalf("xOff %d", m.xOff)
	}
	// Wheel outside the table is ignored.
	m, _ = m.Update(tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})
	if m.yOff != wheelRows {
		t.Fatalf("yOff %d", m.yOff)
	}
	// Pointer leaving the table clears hover.
	m, _ = m.Update(tea.MouseMotionMsg{X: 0, Y: 0})
	if m.hasHover {
		t.Fatal("hover should clear")
	}
}

func TestThumb(t *testing.T) {
	sb := scrollbar{total: 100, view: 10, track: 10}
	if s, l := sb.thumb(0); s != 0 || l != 1 {
		t.Errorf("top: %d %d", s, l)
	}
	if s, l := sb.thumb(90); s+l != 10 {
		t.Errorf("bottom: %d %d", s, l)
	}
	// offsetAt inverts thumb: the thumb stays under the pointer.
	for off := 0; off <= 90; off += 7 {
		s, l := sb.thumb(off)
		if s2, _ := sb.thumb(sb.offsetAt(s, l)); s2 != s {
			t.Errorf("off %d: thumb %d -> %d", off, s, s2)
		}
	}
}

func TestDragScrollbars(t *testing.T) {
	m := sample(50, 10)
	m.SetSize(40, 10)
	m.SetOrigin(5, 3)
	if !m.vbar || !m.hbar {
		t.Fatal("want both bars")
	}

	// Vertical bar lives right of the viewport; grab the thumb at the top.
	bx, by := 5+m.gutterW+m.viewW, 3+1
	if a, pos, ok := m.barAt(bx, by); !ok || a != axisV || pos != 0 {
		t.Fatalf("barAt %v %v %v", a, pos, ok)
	}
	m, _ = m.Update(tea.MouseClickMsg{X: bx, Y: by, Button: tea.MouseLeft})
	if m.drag.axis != axisV || m.active != (Pos{}) {
		t.Fatalf("drag %+v active %v", m.drag, m.active)
	}
	// Drag to the bottom of the track, even past it.
	m, _ = m.Update(tea.MouseMotionMsg{X: bx + 9, Y: 100, Button: tea.MouseLeft})
	if m.yOff+m.bodyH != m.rowCount() {
		t.Fatalf("yOff %d", m.yOff)
	}
	if m.hasHover {
		t.Error("no hover while dragging")
	}
	m, _ = m.Update(tea.MouseReleaseMsg{X: bx, Y: 9, Button: tea.MouseLeft})
	if m.drag.axis != axisNone {
		t.Fatal("drag should end")
	}

	// Horizontal bar: click empty track at the far right -> thumb centres there.
	hy := 3 + 1 + m.bodyH
	m, _ = m.Update(tea.MouseClickMsg{X: 5 + m.gutterW + m.viewW - 1, Y: hy, Button: tea.MouseLeft})
	if m.xOff+m.viewW != m.totalW {
		t.Fatalf("xOff %d", m.xOff)
	}
	// Lost release: motion with no button ends the drag.
	m, _ = m.Update(tea.MouseMotionMsg{X: 5, Y: hy})
	if m.drag.axis != axisNone {
		t.Fatal("drag should end on buttonless motion")
	}
}

func TestAccentBar(t *testing.T) {
	m := sample(5, 3)
	m.SetSize(80, 20)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	for i, l := range strings.Split(m.View(), "\n") {
		if has, want := strings.Contains(l, "▎"), i == 1+m.active.Row; has != want {
			t.Errorf("line %d: bar=%v want %v", i, has, want)
		}
		if w := ansi.StringWidth(l); w != m.Width() {
			t.Errorf("line %d width %d want %d", i, w, m.Width())
		}
	}
}

func prefixOf(s lipgloss.Style) string {
	r := s.Render("x")
	return r[:strings.Index(r, "x")]
}

func TestColumnSelection(t *testing.T) {
	m := sample(6, 3)
	m.SetSize(80, 20)
	m.SetOrigin(2, 1)
	st := m.styles
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown}) // active = (1,0)
	before := m.active

	// Click the header of column 1 (header is the first line).
	hx := 2 + m.gutterW + m.colStart[1] + 3
	m, _ = m.Update(tea.MouseClickMsg{X: hx, Y: 1, Button: tea.MouseLeft})
	if col, ok := m.SelectedColumn(); !ok || col != 1 {
		t.Fatalf("selected %v %v", col, ok)
	}
	if m.active != before {
		t.Fatalf("active cell moved: %v -> %v", before, m.active)
	}
	if !strings.HasPrefix(m.renderCell(-1, 1), prefixOf(st.ColHeader)) {
		t.Error("header not highlighted")
	}
	for r := 0; r < 6; r++ {
		if r == m.active.Row {
			continue
		}
		if !strings.HasPrefix(m.renderCell(r, 1), prefixOf(st.ColSelected)) {
			t.Errorf("row %d of selected column not tinted", r)
		}
		if strings.HasPrefix(m.renderCell(r, 2), prefixOf(st.ColSelected)) {
			t.Errorf("row %d of other column tinted", r)
		}
	}
	if strings.HasPrefix(m.renderCell(-1, 2), prefixOf(st.ColHeader)) {
		t.Error("other header highlighted")
	}

	// Arrow keys don't clear it; clicking the header again toggles it off.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if _, ok := m.SelectedColumn(); !ok {
		t.Error("arrow key cleared column selection")
	}
	m, _ = m.Update(tea.MouseClickMsg{X: hx, Y: 1, Button: tea.MouseLeft})
	if _, ok := m.SelectedColumn(); ok {
		t.Error("second click should deselect")
	}

	// Clicking a body cell and Esc also clear it.
	m, _ = m.Update(tea.MouseClickMsg{X: hx, Y: 1, Button: tea.MouseLeft})
	m, _ = m.Update(tea.MouseClickMsg{X: hx, Y: 3, Button: tea.MouseLeft})
	if _, ok := m.SelectedColumn(); ok || m.active != (Pos{1, 1}) {
		t.Errorf("cell click: sel cleared=%v active=%v", !ok, m.active)
	}
	m, _ = m.Update(tea.MouseClickMsg{X: hx, Y: 1, Button: tea.MouseLeft})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, ok := m.SelectedColumn(); ok {
		t.Error("esc should clear")
	}
}

func TestJumpByHalfScreen(t *testing.T) {
	m := sample(100, 3)
	m.SetSize(80, 12) // header + 10 body lines + footer strip
	if m.bodyH != 10 || m.jump() != 5 {
		t.Fatalf("bodyH %d jump %d", m.bodyH, m.jump())
	}
	down := tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	up := tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	m, _ = m.Update(down)
	if m.active.Row != 5 || m.yOff != 0 { // still on screen: no scroll
		t.Fatalf("row %d yOff %d", m.active.Row, m.yOff)
	}
	m, _ = m.Update(down)
	if m.active.Row != 10 || m.yOff != 1 { // lands on the bottom line
		t.Fatalf("row %d yOff %d", m.active.Row, m.yOff)
	}
	m, _ = m.Update(up)
	m, _ = m.Update(up)
	m, _ = m.Update(up) // clamps at the top
	if m.active.Row != 0 || m.yOff != 0 {
		t.Fatalf("row %d yOff %d", m.active.Row, m.yOff)
	}
	m.moveTo(97, 0)
	m, _ = m.Update(down) // clamps at the bottom
	if m.active.Row != 99 {
		t.Fatalf("row %d", m.active.Row)
	}
}

func TestGutter(t *testing.T) {
	m := sample(120, 10)
	m.SetSize(60, 12)
	if m.gutterW != 3+2*cellPad {
		t.Fatalf("gutterW %d", m.gutterW)
	}
	lines := strings.Split(m.View(), "\n")
	for _, c := range []struct {
		line int
		want string
	}{{1, "  1"}, {2, "  2"}} {
		if got := ansi.Strip(lines[c.line])[:m.gutterW]; strings.TrimSpace(got) != strings.TrimSpace(c.want) || !strings.HasSuffix(got, c.want+" ") {
			t.Errorf("line %d gutter %q", c.line, got)
		}
	}
	// Header gutter is blank; the gutter doesn't scroll horizontally.
	if strings.TrimSpace(ansi.Strip(lines[0])[:m.gutterW]) != "" {
		t.Error("header gutter should be blank")
	}
	m.scrollX(20)
	m.scrollY(3)
	l := strings.Split(m.View(), "\n")[1]
	if got := strings.TrimSpace(ansi.Strip(l)[:m.gutterW]); got != "4" {
		t.Errorf("after scroll, first visible row number %q want 4", got)
	}
}

func TestBottomLeftCornerIsFilled(t *testing.T) {
	m := sample(50, 10)
	m.SetSize(40, 10)
	if !m.hbar {
		t.Fatal("want a horizontal bar")
	}
	lines := strings.Split(m.View(), "\n")
	last := lines[len(lines)-1]
	// The gutter-width stretch is a half-height strip in the gutter colour,
	// like the bar next to it: coloured foreground, never bare spaces.
	if !strings.Contains(last[:40], hBarChar) {
		t.Errorf("bottom-left corner unstyled: %q", last[:20])
	}
}

// lazy is a Data whose rows can be "not loaded yet" and whose size can change,
// like a remote source behind a window.
type lazy struct {
	n      int
	exact  bool
	loaded func(i int) bool
	wants  [][2]int
}

func (d *lazy) Len() (int, bool) { return d.n, d.exact }
func (d *lazy) Row(i int) ([]Cell, bool) {
	if i < 0 || i >= d.n || (d.loaded != nil && !d.loaded(i)) {
		return nil, false
	}
	return []Cell{{Text: fmt.Sprintf("a%d", i)}, {Text: fmt.Sprintf("b%d", i)}}, true
}
func (d *lazy) Want(lo, hi int) tea.Cmd { d.wants = append(d.wants, [2]int{lo, hi}); return nil }

func lazyModel(d Data, w, h int) Model {
	m := New(WithColumns([]Column{{Title: "a", Width: 6}, {Title: "b", Width: 6}}), WithData(d))
	m.SetSize(w, h)
	return m
}

func TestPlaceholderRows(t *testing.T) {
	d := &lazy{n: 100, exact: true, loaded: func(i int) bool { return i < 3 }}
	m := lazyModel(d, 60, 8)
	lines := strings.Split(m.View(), "\n")
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != m.Width() {
			t.Errorf("line %d width %d want %d", i, w, m.Width())
		}
	}
	plain := func(i int) string { return ansi.Strip(lines[i]) }
	if !strings.Contains(plain(1), "a0") || !strings.Contains(plain(3), "a2") {
		t.Errorf("loaded rows missing:\n%s", ansi.Strip(m.View()))
	}
	if strings.Contains(plain(4), "a3") || strings.Count(plain(4), placeholder) != 2 {
		t.Errorf("row 3 should be a placeholder: %q", plain(4))
	}
	if !strings.Contains(plain(4), " 4 ") {
		t.Errorf("line numbers are known even for unloaded rows: %q", plain(4))
	}
}

func TestPrefetchFollowsTheViewport(t *testing.T) {
	d := &lazy{n: 10_000, exact: true}
	m := lazyModel(d, 60, 12) // header + 10 body lines + footer strip
	m.Prefetch()
	m, _ = m.Update(tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})
	m.SetOrigin(0, 0)
	m, _ = m.Update(tea.MouseWheelMsg{X: 5, Y: 3, Button: tea.MouseWheelDown})
	m.Prefetch()
	last := d.wants[len(d.wants)-1]
	if last != [2]int{m.yOff, m.yOff + m.bodyH} || m.yOff == 0 {
		t.Fatalf("wanted %v, viewport at %d+%d", last, m.yOff, m.bodyH)
	}
	if first := d.wants[0]; first != [2]int{0, 10} {
		t.Errorf("first want %v", first)
	}
}

func TestRowCountChangingUnderTheWidget(t *testing.T) {
	d := &lazy{n: 0, exact: false}
	m := lazyModel(d, 60, 8)
	if m.rowCount() != 0 || m.bodyH != 6 || m.Height() != 8 {
		t.Fatalf("no rows yet: the pane is still filled (header, empty body, scrollbar), got height %d", m.Height())
	}
	d.n, d.exact = 5, false // the first page arrives
	m.SetSize(60, 8)        // the host re-lays out after every message
	if m.rowCount() != 5 || m.bodyH != 6 || m.gutterW != 1+2*cellPad {
		t.Fatalf("rows %d bodyH %d gutter %d", m.rowCount(), m.bodyH, m.gutterW)
	}
	d.n = 123_456 // the total turns out to be large
	m.SetSize(60, 8)
	if m.gutterW != 6+2*cellPad || !m.vbar {
		t.Fatalf("gutter %d vbar %v", m.gutterW, m.vbar)
	}
	if n, exact := m.RowCount(); n != 123_456 || exact {
		t.Fatalf("count %d %v", n, exact)
	}
	// Shrinking (e.g. a new query) must not leave the viewport past the end.
	m.moveTo(123_000, 0)
	d.n = 10
	m.SetSize(60, 8)
	if m.yOff+m.bodyH > 10 {
		t.Fatalf("yOff %d bodyH %d past 10 rows", m.yOff, m.bodyH)
	}
}

func TestHugeTable(t *testing.T) {
	d := &lazy{n: 5_000_000, exact: true}
	m := lazyModel(d, 80, 20)
	m.SetOrigin(0, 0)

	// Drag the vertical thumb to the very bottom.
	bx := m.gutterW + m.viewW + m.fillW
	m, _ = m.Update(tea.MouseClickMsg{X: bx, Y: 1, Button: tea.MouseLeft})
	m, _ = m.Update(tea.MouseMotionMsg{X: bx, Y: 1000, Button: tea.MouseLeft})
	m, _ = m.Update(tea.MouseReleaseMsg{X: bx, Y: 1000, Button: tea.MouseLeft})
	if m.yOff+m.bodyH != 5_000_000 {
		t.Fatalf("yOff %d", m.yOff)
	}
	m.Prefetch()
	if w := d.wants[len(d.wants)-1]; w[1] != 5_000_000 {
		t.Errorf("want %v", w)
	}
	if lines := strings.Split(m.View(), "\n"); len(lines) != m.Height() || !strings.Contains(ansi.Strip(lines[len(lines)-1]), "▀") && m.hbar {
		t.Errorf("view has %d lines, height %d", len(lines), m.Height())
	}
	// G jumps to the last row, whatever its index.
	m, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.active.Row != 4_999_999 || m.yOff+m.bodyH != 5_000_000 {
		t.Fatalf("active %v yOff %d", m.active, m.yOff)
	}
}

func BenchmarkViewHugeTable(b *testing.B) {
	m := lazyModel(&lazy{n: 5_000_000, exact: true}, 200, 50)
	m.SetOrigin(0, 0)
	m.moveTo(2_500_000, 1)
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}

func TestFooterStripAlwaysPresent(t *testing.T) {
	// Content narrower than the terminal: nothing scrolls, the strip is still there.
	m := sample(3, 2)
	m.SetSize(200, 40)
	if m.vbar || !m.hbar {
		t.Fatalf("vbar %v hbar %v", m.vbar, m.hbar)
	}
	lines := strings.Split(m.View(), "\n")
	last := lines[len(lines)-1]
	if got := strings.Count(ansi.Strip(last), hBarChar); got != m.Width() {
		t.Errorf("footer has %d strip cells, want the full table width %d", got, m.Width())
	}
	// With nothing to scroll it is all track: no thumb colour is used.
	if strings.Contains(last, prefixOf(m.thinStyle(m.styles.ScrollThumb))) {
		t.Error("an empty footer must not draw a thumb")
	}
	// And it scrolls once content overflows.
	wide := sample(3, 20)
	wide.SetSize(60, 40)
	if !strings.Contains(strings.Split(wide.View(), "\n")[wide.Height()-1], prefixOf(wide.thinStyle(wide.styles.ScrollThumb))) {
		t.Error("an overflowing table should draw a thumb")
	}
	// No room for it in a tiny terminal: it is dropped rather than overflowing.
	tiny := sample(3, 2)
	tiny.SetSize(80, 2)
	if tiny.hbar || tiny.Height() > 2 {
		t.Errorf("tiny: hbar %v height %d", tiny.hbar, tiny.Height())
	}
}

func TestSliceShowsOnePageOfTheData(t *testing.T) {
	d := &lazy{n: 250, exact: true}
	s := NewSlice(d, 100)
	s.SetRange(200, 100) // the last page holds only 50 rows
	if n, exact := s.Len(); n != 50 || !exact {
		t.Fatalf("len %d %v", n, exact)
	}
	if c, ok := s.Row(0); !ok || c[0].Text != "a200" {
		t.Errorf("row 0: %v %v", c, ok)
	}
	if _, ok := s.Row(50); ok {
		t.Error("row 50 is past the end of the page")
	}
	if _, ok := s.Row(-1); ok {
		t.Error("negative rows do not exist")
	}
	if s.RowBase() != 200 {
		t.Errorf("base %d", s.RowBase())
	}
	s.Want(10, 40)
	if got := d.wants[len(d.wants)-1]; got != [2]int{210, 240} {
		t.Errorf("want %v", got)
	}
	s.Want(0, 500) // never asks beyond its own page
	if got := d.wants[len(d.wants)-1]; got != [2]int{200, 300} {
		t.Errorf("want %v", got)
	}
	// A full page of an inexact total is still exactly as long as the page.
	d.exact = false
	s.SetRange(0, 100)
	if n, exact := s.Len(); n != 100 || !exact {
		t.Errorf("full page of inexact data: %d %v", n, exact)
	}
	s.SetRange(200, 100)
	if n, exact := s.Len(); n != 50 || exact {
		t.Errorf("last page of inexact data: %d %v", n, exact)
	}
}

func TestGutterShowsGlobalRowNumbers(t *testing.T) {
	d := &lazy{n: 1_000_000, exact: true}
	s := NewSlice(d, 100)
	m := lazyModel(s, 60, 10)
	if m.gutterW != 3+2*cellPad { // numbers up to 100
		t.Fatalf("gutter %d", m.gutterW)
	}
	s.SetRange(999_900, 100) // the last page
	m.SetSize(60, 10)
	if m.gutterW != 7+2*cellPad {
		t.Fatalf("gutter %d for numbers up to 1,000,000", m.gutterW)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.Contains(lines[1], "999901") || !strings.Contains(lines[2], "999902") {
		t.Errorf("global numbers missing:\n%s", strings.Join(lines, "\n"))
	}
}

func TestToTopKeepsColumnScrollAndSelection(t *testing.T) {
	m := sample(100, 10)
	m.SetSize(40, 10)
	m.SetOrigin(0, 0)
	m.moveTo(60, 7)
	m.colSel, m.colSelIdx = true, 3
	x := m.xOff
	m.ToTop()
	if m.active != (Pos{0, 7}) || m.yOff != 0 {
		t.Errorf("active %v yOff %d", m.active, m.yOff)
	}
	if m.xOff != x || x == 0 {
		t.Errorf("horizontal scroll changed or never scrolled: %d -> %d", x, m.xOff)
	}
	if c, ok := m.SelectedColumn(); !ok || c != 3 {
		t.Error("column selection should survive a page change")
	}
}

func TestThinScrollbarRowTakesTheFooterColour(t *testing.T) {
	m := sample(3, 20) // wider than the view, so the bar has a thumb
	m.SetSize(60, 12)
	lines := strings.Split(m.View(), "\n")
	last := lines[len(lines)-1]
	chrome := "48;2;7;54;66" // #073642: every cell of the strip row has it behind the half block
	if strings.Count(last, "▀") == 0 {
		t.Fatal("no strip row")
	}
	for _, seg := range strings.Split(last, "\x1b[m") {
		if strings.Contains(seg, "▀") && !strings.Contains(seg, chrome) {
			t.Errorf("a strip segment has no footer-coloured background: %q", seg)
		}
	}
	// Without StripBG the half block keeps no background of its own (the host decides).
	st := DefaultStyles()
	st.StripBG = nil
	m.SetStyles(st)
	if bare := strings.Split(m.View(), "\n"); strings.Contains(bare[len(bare)-1], chrome) {
		t.Error("with no StripBG the strip must not invent a background")
	}
}

func TestSpaceAfterTheLastColumnIsPaintedLikeTheRows(t *testing.T) {
	m := sample(4, 2)
	m.SetSize(120, 20)
	m.SetOrigin(0, 0)
	if m.fillW <= 0 || m.totalW+m.gutterW+m.fillW != 120 {
		t.Fatalf("fill %d total %d gutter %d", m.fillW, m.totalW, m.gutterW)
	}
	if m.Width() != 120 {
		t.Errorf("the table spans the whole pane: %d", m.Width())
	}
	st := m.styles
	lines := strings.Split(m.View(), "\n")
	for i, l := range lines[:1+m.bodyH] {
		if w := ansi.StringWidth(l); w != 120 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	// The header and the zebra rows carry on to the edge in their own colours.
	if !strings.HasSuffix(lines[0], st.Header.Render(strings.Repeat(" ", m.fillW))) {
		t.Error("the header runs to the edge")
	}
	// row 1 is odd: alt colour; the active cell's row is not highlighted outside the cell
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	lines = strings.Split(m.View(), "\n")
	odd, even := prefixOf(st.AltRow), prefixOf(st.Row)
	if !strings.Contains(lines[2], odd+strings.Repeat(" ", m.fillW)) || !strings.Contains(lines[1], even+strings.Repeat(" ", m.fillW)) {
		t.Error("each row's fill matches its colour")
	}
	// The fill is not a cell: no hover, no click, no sort arrow.
	m.SetOrigin(0, 0)
	x := m.gutterW + m.viewW + 2
	if _, ok := m.cellAt(x, 2); ok {
		t.Error("the fill is not a cell")
	}
	if _, _, ok := m.headerZone(x, 0); ok {
		t.Error("nor a header")
	}
	before := m.active
	m, _ = m.Update(tea.MouseClickMsg{X: x, Y: 2, Button: tea.MouseLeft})
	if m.active != before {
		t.Error("clicking the fill selects nothing")
	}
}

func TestHighlightsStayInsideTheColumnsNotTheFill(t *testing.T) {
	m := sample(4, 2)
	m.SetSize(120, 20)
	m.SetRowMode(true)
	st := m.styles
	fill := strings.Repeat(" ", m.fillW)
	lines := strings.Split(m.View(), "\n")
	if strings.Contains(lines[1], prefixOf(st.Active)+fill) || !strings.Contains(lines[1], prefixOf(st.Row)+fill) {
		t.Error("the active row's highlight stops at the last column")
	}
	m.SetRowMode(false)
	m, _ = m.Update(tea.KeyPressMsg{Code: 'V', Text: "V"}) // select rows
	lines = strings.Split(m.View(), "\n")
	if strings.Contains(lines[1], prefixOf(st.Selected)+fill) || !strings.Contains(lines[1], prefixOf(st.Row)+fill) {
		t.Error("a row selection stops at the last column too")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, _ = m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	lines = strings.Split(m.View(), "\n")
	if strings.Contains(lines[1], prefixOf(st.Selected)+fill) {
		t.Error("and so does a cell selection")
	}
}

func TestNoFillWhenTheColumnsFillThePane(t *testing.T) {
	m := sample(4, 20)
	m.SetSize(80, 20)
	if m.fillW != 0 {
		t.Errorf("fill %d", m.fillW)
	}
	for i, l := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(l); w != m.Width() {
			t.Errorf("line %d is %d, want %d", i, w, m.Width())
		}
	}
	// With a vertical scrollbar the fill leaves room for it.
	n := sample(100, 2)
	n.SetSize(120, 10)
	if !n.vbar || n.Width() != 120 {
		t.Errorf("vbar %v width %d", n.vbar, n.Width())
	}
	for i, l := range strings.Split(n.View(), "\n") {
		if w := ansi.StringWidth(l); w != 120 {
			t.Errorf("line %d is %d", i, w)
		}
	}
}
