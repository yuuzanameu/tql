package table

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func typeKey(m Model, s string) (Model, tea.Msg) {
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
	if cmd == nil {
		return m, nil
	}
	return m, cmd()
}

func step1(m Model, code rune) Model {
	m, _ = m.Update(tea.KeyPressMsg{Code: code})
	return m
}

func ready(rows, cols int) Model {
	m := sample(rows, cols)
	m.SetSize(100, 20)
	return m
}

func TestVSelectsACellRectangleFromTheAnchor(t *testing.T) {
	m := ready(10, 5)
	m.moveTo(2, 1)
	if m.Selecting() {
		t.Fatal("no selection until v")
	}
	m, _ = typeKey(m, "v")
	if !m.Selecting() || m.SelectingRows() {
		t.Fatal("v starts a cell selection")
	}
	rows, cols, _ := m.Selection()
	if rows != [2]int{2, 2} || cols != [2]int{1, 1} {
		t.Errorf("one cell to begin with: %v %v", rows, cols)
	}
	m = step1(m, tea.KeyDown)
	m = step1(m, tea.KeyDown)
	m = step1(m, tea.KeyRight)
	m = step1(m, tea.KeyRight)
	rows, cols, _ = m.Selection()
	if rows != [2]int{2, 4} || cols != [2]int{1, 3} {
		t.Errorf("the arrows extend it: %v %v", rows, cols)
	}
	// Going back past the anchor flips the rectangle, as in vim.
	m = step1(m, tea.KeyUp)
	m = step1(m, tea.KeyUp)
	m = step1(m, tea.KeyUp)
	rows, _, _ = m.Selection()
	if rows != [2]int{1, 2} {
		t.Errorf("past the anchor: %v", rows)
	}
	for _, c := range []struct{ r, c int }{{1, 1}, {2, 3}, {1, 3}} {
		if !m.inSelection(c.r, c.c) {
			t.Errorf("(%d,%d) should be selected", c.r, c.c)
		}
	}
	if m.inSelection(0, 1) || m.inSelection(3, 1) || m.inSelection(2, 0) || m.inSelection(2, 4) {
		t.Error("outside the rectangle")
	}
	m, _ = typeKey(m, "v")
	if m.Selecting() {
		t.Error("v again leaves it")
	}
	m, _ = typeKey(m, "v")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.Selecting() {
		t.Error("esc leaves it")
	}
}

func TestShiftVSelectsWholeRows(t *testing.T) {
	m := ready(10, 5)
	m.moveTo(3, 2)
	m, _ = typeKey(m, "V")
	m = step1(m, tea.KeyDown)
	m = step1(m, tea.KeyDown)
	rows, cols, ok := m.Selection()
	if !ok || !m.SelectingRows() || rows != [2]int{3, 5} || cols != [2]int{0, 4} {
		t.Errorf("rows 3-5, every column: %v %v", rows, cols)
	}
	if !m.inSelection(4, 0) || !m.inSelection(4, 4) || m.inSelection(6, 2) {
		t.Error("whole rows")
	}
	// v and V swap kinds without losing the anchor.
	m, _ = typeKey(m, "v")
	rows, cols, _ = m.Selection()
	if m.SelectingRows() || rows != [2]int{3, 5} || cols != [2]int{2, 2} {
		t.Errorf("V then v: a cell rectangle from the same anchor: %v %v", rows, cols)
	}
}

func TestSelectionLeavesWhereItShould(t *testing.T) {
	m := ready(10, 5)
	m, _ = typeKey(m, "v")
	m.ToTop()
	if m.Selecting() {
		t.Error("a new page or sort drops the selection: its rows are gone")
	}
	m, _ = typeKey(m, "V")
	m, _ = m.Update(tea.MouseClickMsg{X: 20, Y: 3, Button: tea.MouseLeft})
	if m.Selecting() {
		t.Error("a click ends the selection")
	}
	m, _ = typeKey(m, "v")
	m.SetData(NewStaticData([][]string{{"a", "b", "c", "d", "e"}}))
	if m.Selecting() {
		t.Error("new data drops the selection")
	}
	empty := New()
	empty, _ = typeKey(empty, "v")
	if empty.Selecting() {
		t.Error("nothing to select in an empty table")
	}
}

func TestYankWithoutASelection(t *testing.T) {
	m := ready(10, 5)
	m.moveTo(4, 2)
	_, msg := typeKey(m, "y")
	if got, ok := msg.(YankMsg); !ok || got.Kind != YankCell || got.Rows != [2]int{4, 4} || got.Cols != [2]int{2, 2} {
		t.Errorf("y copies the active cell: %#v", msg)
	}
	_, msg = typeKey(m, "Y")
	if got, ok := msg.(YankMsg); !ok || got.Kind != YankRow || got.Rows != [2]int{4, 4} || got.Cols != [2]int{0, 4} {
		t.Errorf("Y copies the whole row: %#v", msg)
	}
}

func TestYankInASelectionCopiesItAndEndsIt(t *testing.T) {
	for _, k := range []string{"y", "Y"} { // both do the same inside a selection
		m := ready(10, 5)
		m.moveTo(1, 1)
		m, _ = typeKey(m, "v")
		m = step1(m, tea.KeyDown)
		m = step1(m, tea.KeyRight)
		m, msg := typeKey(m, k)
		got, ok := msg.(YankMsg)
		if !ok || got.Kind != YankRange || got.Rows != [2]int{1, 2} || got.Cols != [2]int{1, 2} {
			t.Errorf("%s: %#v", k, msg)
		}
		if m.Selecting() {
			t.Errorf("%s ends the selection", k)
		}
	}
	m := ready(10, 5)
	m.moveTo(2, 3)
	m, _ = typeKey(m, "V")
	m = step1(m, tea.KeyDown)
	_, msg := typeKey(m, "y")
	if got := msg.(YankMsg); got.Rows != [2]int{2, 3} || got.Cols != [2]int{0, 4} {
		t.Errorf("a row selection copies every column: %#v", got)
	}
}

func TestSelectionIsDrawnAndOnlyColoured(t *testing.T) {
	m := ready(10, 5)
	still := ready(10, 5)
	still.moveTo(1, 0) // the same active cell, no selection
	plain := still.View()
	m, _ = typeKey(m, "V")
	m = step1(m, tea.KeyDown)
	sel := m.View()
	if sel == plain {
		t.Error("the selected rows look different")
	}
	// Same words, nothing moves. (The line-number cells change colour too.)
	if ansi.Strip(sel) != ansi.Strip(plain) {
		t.Error("selection changes colours only")
	}
	if !strings.Contains(sel, "r0-c0") {
		t.Error("still drawn")
	}
}

func TestSortKeysCycleTheActiveColumn(t *testing.T) {
	m := ready(10, 4)
	cols := m.cols
	for i := range cols {
		cols[i].Sortable = true
	}
	m.SetColumns(cols)
	m.SetMaxSortKeys(3)
	m.moveTo(0, 1)

	step := func(k string) []SortKey {
		t.Helper()
		var msg tea.Msg
		m, msg = typeKey(m, k)
		sm, ok := msg.(SortMsg)
		if !ok {
			t.Fatalf("%s produced %#v", k, msg)
		}
		m.SetSort(sm.Keys)
		return sm.Keys
	}
	if got := step("s"); len(got) != 1 || got[0] != (SortKey{1, true}) {
		t.Errorf("first s: descending: %v", got)
	}
	if got := step("s"); len(got) != 1 || got[0] != (SortKey{1, false}) {
		t.Errorf("second s: ascending: %v", got)
	}
	if got := step("s"); len(got) != 0 {
		t.Errorf("third s: back to the source's order: %v", got)
	}
	step("s") // col 1 descending again
	m.moveTo(0, 2)
	if got := step("S"); len(got) != 2 || got[0] != (SortKey{1, true}) || got[1] != (SortKey{2, true}) {
		t.Errorf("S adds a second key: %v", got)
	}
	// Plain s on another column makes it the only key.
	m.moveTo(0, 3)
	if got := step("s"); len(got) != 1 || got[0] != (SortKey{3, true}) {
		t.Errorf("s replaces the sort: %v", got)
	}
}

func TestSortKeysDoNothingWhereSortingIsOff(t *testing.T) {
	m := ready(10, 4) // no sortable columns, no sort keys allowed
	for _, k := range []string{"s", "S"} {
		if _, msg := typeKey(m, k); msg != nil {
			t.Errorf("%s: %#v", k, msg)
		}
	}
	cols := m.cols
	cols[0].Sortable = true
	m.SetColumns(cols)
	if _, msg := typeKey(m, "s"); msg != nil {
		t.Error("maxSort 0 means sorting is off")
	}
	m.SetMaxSortKeys(1)
	m.moveTo(0, 1) // column 1 is not sortable
	if _, msg := typeKey(m, "s"); msg != nil {
		t.Error("an unsortable column")
	}
	m.moveTo(0, 0)
	m2, msg := typeKey(m, "s")
	if _, ok := msg.(SortMsg); !ok {
		t.Fatal("column 0 sorts")
	}
	m2.SetSort([]SortKey{{0, true}})
	m2.moveTo(0, 0)
	_ = m2
}

func TestCtrlArrowsAreJustArrows(t *testing.T) {
	m := ready(10, 5)
	m.moveTo(3, 2)
	for _, c := range []struct {
		code     rune
		row, col int
	}{{tea.KeyDown, 4, 2}, {tea.KeyRight, 4, 3}, {tea.KeyUp, 3, 3}, {tea.KeyLeft, 3, 2}} {
		m, _ = m.Update(tea.KeyPressMsg{Code: c.code, Mod: tea.ModCtrl})
		if p, _ := m.Active(); p.Row != c.row || p.Col != c.col {
			t.Fatalf("ctrl+arrow %v should move like the arrow: at (%d,%d), want (%d,%d)", c.code, p.Row, p.Col, c.row, c.col)
		}
	}
	// shift+arrow keeps its own meaning (a half page).
	before, _ := m.Active()
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	if after, _ := m.Active(); after.Row <= before.Row+1 {
		t.Error("shift+down still jumps")
	}
}
