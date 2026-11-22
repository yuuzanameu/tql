package pager

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTokens(t *testing.T) {
	cases := []struct {
		cur, total int
		want       []int // 0-based pages, -1 = gap
	}{
		{0, 1, []int{0}},
		{0, 3, []int{0, 1, 2}},
		{2, 5, []int{0, 1, 2, 3, 4}},
		{0, 50, []int{0, 1, -1, 49}},
		{4, 50, []int{0, -1, 3, 4, 5, -1, 49}},
		{2, 50, []int{0, 1, 2, 3, -1, 49}},    // a gap hiding one page shows it
		{3, 50, []int{0, 1, 2, 3, 4, -1, 49}}, // 0..2 would leave a one-page gap, so page 1 shows
		{49, 50, []int{0, -1, 48, 49}},
		{47, 50, []int{0, -1, 46, 47, 48, 49}},
	}
	for _, c := range cases {
		if got := tokens(c.cur, c.total); !reflect.DeepEqual(got, c.want) {
			t.Errorf("tokens(%d,%d) = %v, want %v", c.cur, c.total, got, c.want)
		}
	}
}

func TestStateAndClamping(t *testing.T) {
	m := New(100)
	if m.Visible() {
		t.Error("a pager with no data is hidden")
	}
	m.SetTotal(100)
	if m.Visible() || m.TotalPages != 1 {
		t.Errorf("exactly one page: visible=%v pages=%d", m.Visible(), m.TotalPages)
	}
	m.SetTotal(101)
	if !m.Visible() || m.TotalPages != 2 {
		t.Errorf("101 rows: visible=%v pages=%d", m.Visible(), m.TotalPages)
	}
	m.SetTotal(1050)
	if m.TotalPages != 11 {
		t.Errorf("pages %d", m.TotalPages)
	}
	if !m.SetPage(10) || m.Start() != 1000 {
		t.Errorf("page %d start %d", m.Page, m.Start())
	}
	if m.SetPage(99) || m.Page != 10 {
		t.Error("going past the end must clamp, not change")
	}
	m.SetTotal(250) // the result shrank under us
	if m.Page != 2 || m.TotalPages != 3 {
		t.Errorf("shrunk: page %d of %d", m.Page, m.TotalPages)
	}
	m.SetTotal(0)
	if m.Page != 0 || m.TotalPages != 1 {
		t.Errorf("empty: page %d of %d", m.Page, m.TotalPages)
	}
}

func TestViewMatchesWidthAndShowsPages(t *testing.T) {
	m := New(100)
	m.SetTotal(5000)
	m.SetPage(4)
	v := ansi.Strip(m.View())
	if ansi.StringWidth(v) != m.Width() {
		t.Errorf("width %d, Width() %d", ansi.StringWidth(v), m.Width())
	}
	for _, want := range []string{"‹", "›", " 1 ", " 4 ", " 5 ", " 6 ", " 50 ", "…"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q missing from %q", want, v)
		}
	}
	if New(100).View() != "" {
		t.Error("hidden pager must render nothing")
	}
}

// at finds the screen x of a button's text in the rendered pager.
func at(t *testing.T, m Model, text string) int {
	t.Helper()
	plain := ansi.Strip(m.View())
	i := strings.Index(plain, text)
	if i < 0 {
		t.Fatalf("%q not in %q", text, plain)
	}
	return m.originX + ansi.StringWidth(plain[:i]) + 1 // inside the padded button
}

func TestClicking(t *testing.T) {
	m := New(100)
	m.SetTotal(5000)
	m.SetOrigin(10, 20)
	click := func(x, y int) bool {
		var ch bool
		m, ch = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		return ch
	}

	if !click(at(t, m, " 50 "), 20) || m.Page != 49 {
		t.Fatalf("clicking 50: page %d", m.Page)
	}
	if click(at(t, m, " › "), 20) || m.Page != 49 {
		t.Error("next on the last page is disabled")
	}
	if !click(at(t, m, " ‹ "), 20) || m.Page != 48 {
		t.Fatalf("prev: page %d", m.Page)
	}
	if click(at(t, m, " 49 "), 21) {
		t.Error("a click on another line must be ignored")
	}
	if click(at(t, m, " … "), 20) {
		t.Error("the gap is not a button")
	}
	if click(0, 20) {
		t.Error("a click left of the pager must be ignored")
	}
	m, ch := m.Update(tea.MouseClickMsg{X: at(t, m, " 1 "), Y: 20, Button: tea.MouseRight})
	if ch {
		t.Error("only the left button navigates")
	}
	if !click(at(t, m, " 1 "), 20) || m.Page != 0 {
		t.Fatalf("clicking 1: page %d", m.Page)
	}
	if click(at(t, m, " 1 "), 20) {
		t.Error("clicking the current page changes nothing")
	}
}

func TestHover(t *testing.T) {
	m := New(100)
	m.SetTotal(500)
	m.SetOrigin(0, 0)
	m, _ = m.Update(tea.MouseMotionMsg{X: at(t, m, " 2 "), Y: 0})
	if m.hover < 0 {
		t.Fatal("pointer over a button should hover it")
	}
	hovered := m.View()
	m, _ = m.Update(tea.MouseMotionMsg{X: 200, Y: 5})
	if m.hover != -1 || m.View() == hovered {
		t.Error("leaving the pager clears the hover")
	}
}
