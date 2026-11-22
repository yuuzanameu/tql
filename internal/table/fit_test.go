package table

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func widths(m Model) []int {
	var out []int
	for _, c := range m.cols {
		out = append(out, c.Width)
	}
	return out
}

func wideTable(cols int, w int) Model {
	headers := make([]Column, cols)
	rows := make([][]string, 5)
	for i := range headers {
		headers[i] = Column{Title: "c" + string(rune('a'+i))}
	}
	for r := range rows {
		rows[r] = make([]string, cols)
		for c := range rows[r] {
			rows[r][c] = strings.Repeat("x", 20)
		}
	}
	m := New(WithColumns(FitColumns(headers, rows, 4, 28)), WithRows(rows))
	m.SetSize(w, 12)
	return m
}

func TestNarrowTablesDoNotSqueezeByDefault(t *testing.T) {
	m := wideTable(6, 60) // 6 columns of 20 need 132 cells
	for _, w := range widths(m) {
		if w != 20 {
			t.Fatalf("columns keep their width and scroll: %v", widths(m))
		}
	}
	if !m.hbar {
		t.Error("and there is a horizontal scrollbar")
	}
}

func TestFitSqueezesTheWidestColumnsDownToAFloor(t *testing.T) {
	m := wideTable(6, 100)
	natural := widths(m)
	m.SetFit(true)
	total := 0
	for _, w := range widths(m) {
		total += w + 2
		if w < squeezeFloor {
			t.Errorf("never below the floor: %v", widths(m))
		}
	}
	avail := 100 - m.gutterW - b2i(m.vbar)
	if total > avail {
		t.Errorf("6 columns squeezed to fit %d cells, they take %d: %v", avail, total, widths(m))
	}
	if m.hbar && m.totalW > m.viewW {
		t.Error("everything fits: nothing to scroll")
	}
	// The squeeze is even: the widths differ by at most one.
	lo, hi := widths(m)[0], widths(m)[0]
	for _, w := range widths(m) {
		lo, hi = min(lo, w), max(hi, w)
	}
	if hi-lo > 1 {
		t.Errorf("widest columns shrink first, so equal ones stay equal: %v", widths(m))
	}
	// Turning it off restores the natural widths exactly.
	m.SetFit(false)
	for i, w := range widths(m) {
		if w != natural[i] {
			t.Fatalf("restored: %v, was %v", widths(m), natural)
		}
	}
	if m.totalW != 6*22 {
		t.Errorf("totalW %d", m.totalW)
	}
}

func TestFitNeverGoesBelowTheFloorAndScrollsTheRest(t *testing.T) {
	m := wideTable(12, 60)
	m.SetFit(true)
	for _, w := range widths(m) {
		if w != squeezeFloor {
			t.Errorf("12 columns cannot fit in 60 even at the floor: %v", widths(m))
			break
		}
	}
	if !m.hbar || m.totalW <= m.viewW {
		t.Error("what still does not fit scrolls")
	}
}

func TestFitLeavesNarrowColumnsAloneAndFollowsTheSize(t *testing.T) {
	headers := []Column{{Title: "id"}, {Title: "name"}, {Title: "bio"}}
	rows := [][]string{{"1", strings.Repeat("n", 24), strings.Repeat("b", 28)}}
	m := New(WithColumns(FitColumns(headers, rows, 4, 28)), WithRows(rows))
	m.SetSize(40, 10)
	m.SetFit(true)
	if widths(m)[0] != 4 {
		t.Errorf("the id column is already narrow: %v", widths(m))
	}
	small := widths(m)
	m.SetSize(120, 10) // plenty of room again: natural widths come back by themselves
	if got := widths(m); got[1] != 24 || got[2] != 28 {
		t.Errorf("more room, no squeeze needed: %v (was %v)", got, small)
	}
	m.SetSize(40, 10)
	if got := widths(m); got[1] >= 24 {
		t.Errorf("and squeezed again when it shrinks: %v", got)
	}
}

func TestFitKeepsClicksAndHeadersAligned(t *testing.T) {
	m := wideTable(6, 100)
	m.SetFit(true)
	// Every column's header is drawn where a click on it lands.
	line := ansi.Strip(strings.Split(m.View(), "\n")[0])
	for c, title := range []string{"ca", "cb", "cc", "cd", "ce", "cf"} {
		x := m.gutterW + m.colStart[c] + 1
		if !strings.HasPrefix(line[x:], title) {
			t.Errorf("column %d header at x=%d: %q", c, x, line)
		}
		m, _ = m.Update(tea.MouseClickMsg{X: x + 1, Y: 2, Button: tea.MouseLeft})
		if p, _ := m.Active(); p.Col != c {
			t.Errorf("click in column %d landed on %d", c, p.Col)
		}
	}
}

func TestRowModeHighlightsTheWholeRowAndLeftRightScroll(t *testing.T) {
	m := wideTable(6, 60)
	plain := m.View()
	m.SetRowMode(true)
	if !m.RowMode() {
		t.Fatal("on")
	}
	row := m.View()
	if row == plain || ansi.Strip(row) != ansi.Strip(plain) {
		t.Error("row mode changes colours only")
	}
	// Every cell of the active row has the active highlight (#0F4A5A); other rows do not.
	lines := strings.Split(row, "\n")
	if n := strings.Count(lines[1], "48;2;15;74;90"); n < 2 {
		t.Errorf("the active row is highlighted across cells: %d runs", n)
	}
	if strings.Contains(lines[3], "48;2;15;74;90") {
		t.Error("only the active row")
	}
	// Left and right scroll the table instead of moving a cell cursor.
	before, _ := m.Active()
	x0 := m.xOff
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if after, _ := m.Active(); after != before || m.xOff <= x0 {
		t.Errorf("right scrolls: cursor %v -> %v, xOff %d -> %d", before, after, x0, m.xOff)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.xOff != x0 {
		t.Errorf("left scrolls back: %d", m.xOff)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.xOff != m.totalW-m.viewW {
		t.Errorf("end scrolls to the far side: %d", m.xOff)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	if m.xOff != 0 {
		t.Error("home scrolls back")
	}
	// Up and down move the row without chasing the column sideways.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	x1 := m.xOff
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if p, _ := m.Active(); p.Row != 1 || m.xOff != x1 {
		t.Errorf("down: row %d, xOff %d -> %d", p.Row, x1, m.xOff)
	}
	// An explicit Goto (the filter focusing a match) does reveal the column.
	m.Goto(1, 5)
	if m.xOff <= x1 {
		t.Error("Goto scrolls to the column")
	}
	m.SetRowMode(false)
	if m.View() == row {
		t.Error("off restores the single-cell highlight")
	}
}
