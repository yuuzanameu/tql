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
	headers := make([]string, ncols)
	for i := range headers {
		headers[i] = fmt.Sprintf("col%d", i)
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

func TestShrinksToContent(t *testing.T) {
	m := sample(3, 2)
	m.SetSize(200, 50)
	if m.Height() != 4 || m.vbar || m.hbar {
		t.Fatalf("height %d vbar %v hbar %v", m.Height(), m.vbar, m.hbar)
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
	if !ok || c != (Cell{0, 0}) {
		t.Fatalf("got %v %v", c, ok)
	}

	// Hover is independent of the active cell.
	m, _ = m.Update(tea.MouseMotionMsg{X: 5 + g + 1, Y: 5})
	if !m.hasHover || m.hover != (Cell{1, 0}) || m.active != (Cell{0, 0}) {
		t.Fatalf("hover %v active %v", m.hover, m.active)
	}
	// Click sets the active cell.
	m, _ = m.Update(tea.MouseClickMsg{X: 5 + g + 1, Y: 6, Button: tea.MouseLeft})
	if m.active != (Cell{2, 0}) {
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
	if m.drag.axis != axisV || m.active != (Cell{}) {
		t.Fatalf("drag %+v active %v", m.drag, m.active)
	}
	// Drag to the bottom of the track, even past it.
	m, _ = m.Update(tea.MouseMotionMsg{X: bx + 9, Y: 100, Button: tea.MouseLeft})
	if m.yOff+m.bodyH != len(m.rows) {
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
	if _, ok := m.SelectedColumn(); ok || m.active != (Cell{1, 1}) {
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
	m.SetSize(80, 11) // 10 body lines (no horizontal bar)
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
