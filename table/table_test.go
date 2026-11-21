package table

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
	// First body line, first column.
	c, ok := m.cellAt(6, 4)
	if !ok || c != (Cell{0, 0}) {
		t.Fatalf("got %v %v", c, ok)
	}

	// Hover is independent of the active cell.
	m, _ = m.Update(tea.MouseMotionMsg{X: 6, Y: 5})
	if !m.hasHover || m.hover != (Cell{1, 0}) || m.active != (Cell{0, 0}) {
		t.Fatalf("hover %v active %v", m.hover, m.active)
	}
	// Click sets the active cell.
	m, _ = m.Update(tea.MouseClickMsg{X: 6, Y: 6, Button: tea.MouseLeft})
	if m.active != (Cell{2, 0}) {
		t.Fatalf("active %v", m.active)
	}

	// Wheel: vertical, then shift = horizontal; hover follows the content.
	m, _ = m.Update(tea.MouseWheelMsg{X: 6, Y: 5, Button: tea.MouseWheelDown})
	if m.yOff != wheelRows || m.hover.Row != 1+wheelRows {
		t.Fatalf("yOff %d hover %v", m.yOff, m.hover)
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 6, Y: 5, Button: tea.MouseWheelDown, Mod: tea.ModShift})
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
	bx, by := 5+m.viewW, 3+1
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
	m, _ = m.Update(tea.MouseClickMsg{X: 5 + m.viewW - 1, Y: hy, Button: tea.MouseLeft})
	if m.xOff+m.viewW != m.totalW {
		t.Fatalf("xOff %d", m.xOff)
	}
	// Lost release: motion with no button ends the drag.
	m, _ = m.Update(tea.MouseMotionMsg{X: 5, Y: hy})
	if m.drag.axis != axisNone {
		t.Fatal("drag should end on buttonless motion")
	}
}

func TestActiveCellOutline(t *testing.T) {
	m := sample(5, 3)
	m.SetSize(80, 20)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	lines := strings.Split(m.View(), "\n")
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != m.Width() {
			t.Errorf("line %d width %d want %d", i, w, m.Width())
		}
		// Underline colour (SGR 58) appears on the active row (bottom edge)
		// and the row above it (top edge), and nowhere else.
		got := strings.Contains(l, "58;")
		want := i == m.active.Row || i == m.active.Row+1
		if got != want {
			t.Errorf("line %d: underline colour=%v want %v", i, got, want)
		}
	}

	// Disabled: no outline artefacts.
	st := DefaultStyles()
	st.OutlineColor = nil
	m.SetStyles(st)
	if strings.Contains(m.View(), "58;") {
		t.Error("outline should be off")
	}
}
