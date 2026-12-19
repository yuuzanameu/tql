package connlist

import (
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func items(n int) []Item {
	var out []Item
	for i := 0; i < n; i++ {
		out = append(out, Item{Index: i, Name: fmt.Sprintf("conn-%02d.csv", i), Kind: "file"})
	}
	return out
}

func build(w, h, n int) Model {
	m := New()
	m.SetItems(items(n))
	m.SetRect(image.Rect(4, 2, 4+w, 2+h))
	return m
}

func lines(m Model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

func msgOf(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestViewIsExactlyItsRectangle(t *testing.T) {
	for _, n := range []int{0, 1, 30} {
		for _, w := range []int{1, 5, 8, 12, 28, 60} {
			for _, h := range []int{1, 2, 3, 5, 20} {
				m := build(w, h, n)
				m.hover = 0
				ls := strings.Split(m.View(), "\n")
				if len(ls) != h {
					t.Fatalf("n=%d %dx%d: %d lines", n, w, h, len(ls))
				}
				for y, l := range ls {
					if got := ansi.StringWidth(l); got != w {
						t.Fatalf("n=%d %dx%d line %d is %d wide: %q", n, w, h, y, got, ansi.Strip(l))
					}
				}
			}
		}
	}
	if New().View() != "" {
		t.Error("no rectangle, nothing drawn")
	}
}

func TestListsConnectionsWithTheirKind(t *testing.T) {
	m := build(30, 8, 3)
	ls := lines(m)
	if !strings.Contains(ls[0], "Connections") || !strings.Contains(ls[0], "+") {
		t.Errorf("title and add button: %q", ls[0])
	}
	if !strings.HasPrefix(ls[2], " conn-00.csv") || !strings.Contains(ls[2], "file") {
		t.Errorf("first row: %q", ls[2])
	}
	if strings.TrimSpace(ls[5]) != "" {
		t.Errorf("nothing below the last connection: %q", ls[5])
	}
	e := build(30, 8, 0)
	if v := strings.Join(lines(e), "\n"); !strings.Contains(v, "click + to add one") {
		t.Errorf("empty state:\n%s", v)
	}
}

func TestClicksAskForAddAndEdit(t *testing.T) {
	m := build(30, 8, 3)
	btn := m.AddButton()
	if btn.Empty() {
		t.Fatal("room for the button")
	}
	_, cmd := m.Update(tea.MouseClickMsg{X: btn.Min.X + 1, Y: btn.Min.Y, Button: tea.MouseLeft})
	if _, ok := msgOf(cmd).(AddMsg); !ok {
		t.Error("+ asks to add")
	}
	_, cmd = m.Update(tea.MouseClickMsg{X: 8, Y: m.RowY(1), Button: tea.MouseLeft})
	if got, ok := msgOf(cmd).(OpenMsg); !ok || got.Index != 1 {
		t.Errorf("row 1 asks to open connection 1, got %v", msgOf(cmd))
	}
	for _, ev := range []tea.MouseClickMsg{
		{X: 8, Y: m.RowY(1), Button: tea.MouseMiddle},
		{X: 8, Y: m.RowY(2) + 4, Button: tea.MouseLeft}, // below the last row
		{X: 8, Y: 3, Button: tea.MouseLeft},             // the spacer under the title
		{X: 1, Y: m.RowY(1), Button: tea.MouseLeft},     // left of the list
	} {
		if _, cmd := m.Update(ev); cmd != nil {
			t.Errorf("%+v should do nothing", ev)
		}
	}
}

func TestEditingIsThePencilARightClickOrE(t *testing.T) {
	m := build(30, 8, 3)
	m.SetFocused(true)
	for name, ev := range map[string]tea.Msg{
		"pencil":      tea.MouseClickMsg{X: m.PencilX(), Y: m.RowY(1), Button: tea.MouseLeft},
		"right-click": tea.MouseClickMsg{X: 8, Y: m.RowY(1), Button: tea.MouseRight},
	} {
		_, cmd := m.Update(ev)
		if got, ok := msgOf(cmd).(EditMsg); !ok || got.Index != 1 {
			t.Errorf("%s edits connection 1, got %v", name, msgOf(cmd))
		}
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if got, ok := msgOf(cmd).(EditMsg); !ok || got.Index != 0 {
		t.Errorf("e edits the cursor's connection: %v", msgOf(cmd))
	}
	// The pencil is drawn on the highlighted row.
	if l := lines(m); !strings.Contains(l[2], "✎") || strings.Contains(l[3], "✎") {
		t.Errorf("%q %q", l[2], l[3])
	}
}

func TestAnOpenConnectionIsMarked(t *testing.T) {
	m := New()
	m.SetItems([]Item{{Name: "a", Open: true}, {Name: "b"}})
	m.SetRect(image.Rect(0, 0, 30, 8))
	if l := lines(m); !strings.HasPrefix(l[2], "•a") || !strings.HasPrefix(l[3], " b") {
		t.Errorf("%q %q", l[2], l[3])
	}
}

func TestHoverRecoloursOnly(t *testing.T) {
	m := build(30, 8, 3)
	idle := m.View()
	h, _ := m.Update(tea.MouseMotionMsg{X: 8, Y: m.RowY(0)})
	if h.View() == idle || !strings.Contains(ansi.Strip(h.View()), "✎") {
		t.Error("hovering a row recolours it and offers editing")
	}
	btn := m.AddButton()
	b, _ := m.Update(tea.MouseMotionMsg{X: btn.Min.X, Y: btn.Min.Y})
	if b.View() == idle || ansi.Strip(b.View()) != ansi.Strip(idle) {
		t.Error("hovering + recolours it")
	}
	away, _ := h.Update(tea.MouseMotionMsg{X: 100, Y: 100})
	if away.View() != idle {
		t.Error("leaving restores the idle look")
	}
}

func TestTheWheelScrollsAndStopsAtTheEnds(t *testing.T) {
	m := build(30, 7, 20) // 5 rows visible
	for range 20 {
		m, _ = m.Update(tea.MouseWheelMsg{X: 8, Y: 5, Button: tea.MouseWheelDown})
	}
	if m.offset != 15 {
		t.Errorf("scrolled to the last page: offset %d", m.offset)
	}
	if !strings.Contains(lines(m)[2], "conn-15") || !strings.Contains(lines(m)[6], "conn-19") {
		t.Errorf("last page: %q", lines(m))
	}
	for range 20 {
		m, _ = m.Update(tea.MouseWheelMsg{X: 8, Y: 5, Button: tea.MouseWheelUp})
	}
	if m.offset != 0 {
		t.Error("and back to the top")
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 100, Y: 5, Button: tea.MouseWheelDown})
	if m.offset != 0 {
		t.Error("the wheel elsewhere does nothing")
	}
	// A click after scrolling reaches the row that is drawn there.
	m, _ = m.Update(tea.MouseWheelMsg{X: 8, Y: 5, Button: tea.MouseWheelDown})
	_, cmd := m.Update(tea.MouseClickMsg{X: 8, Y: m.RowY(4), Button: tea.MouseLeft})
	if got, ok := msgOf(cmd).(OpenMsg); !ok || got.Index != 4 {
		t.Errorf("clicked row 4, got %v", msgOf(cmd))
	}
}

func TestSetItemsClampsTheScroll(t *testing.T) {
	m := build(30, 7, 20)
	m.offset = 15
	m.SetItems(items(3))
	if m.offset != 0 {
		t.Errorf("fewer items than fit: offset %d", m.offset)
	}
}

func TestOpenReportsTheItemsOwnIndex(t *testing.T) {
	m := New()
	m.SetItems([]Item{{Index: 4, Name: "kept-a"}, {Index: 9, Name: "kept-b"}})
	m.SetRect(image.Rect(0, 0, 30, 8))
	_, cmd := m.Update(tea.MouseClickMsg{X: 5, Y: m.RowY(1), Button: tea.MouseLeft})
	if got, ok := msgOf(cmd).(OpenMsg); !ok || got.Index != 9 {
		t.Errorf("the second row is connection 9 in the shell's list, got %v", msgOf(cmd))
	}
}

func TestKeysMoveTheCursorAndEnterOpens(t *testing.T) {
	m := New()
	m.SetItems([]Item{{Index: 3, Name: "a"}, {Index: 7, Name: "b"}, {Index: 8, Name: "c"}})
	m.SetRect(image.Rect(0, 0, 30, 8))
	m.SetFocused(true)
	press := func(s string) {
		m, _ = m.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
	}
	press("j")
	press("j")
	press("j") // stops at the last row
	if m.Cursor() != 2 {
		t.Errorf("cursor %d", m.Cursor())
	}
	press("k")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got, ok := msgOf(cmd).(OpenMsg); !ok || got.Index != 7 {
		t.Errorf("enter opens the cursor's connection (shell index 7): %v", msgOf(cmd))
	}
	press("g")
	if m.Cursor() != 0 {
		t.Error("g goes to the top")
	}
	press("G")
	if m.Cursor() != 2 {
		t.Error("G goes to the bottom")
	}
	// The cursor row is highlighted only while the list has the keyboard.
	focused := m.View()
	m.SetFocused(false)
	if m.View() == focused {
		t.Error("the cursor row is coloured only when focused")
	}
	// Enter with nothing listed does nothing.
	e := New()
	e.SetRect(image.Rect(0, 0, 30, 8))
	if _, cmd := e.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Error("nothing to open")
	}
}

func TestTheCursorScrollsIntoView(t *testing.T) {
	m := build(30, 5, 20) // 3 rows visible
	m.SetFocused(true)
	for range 10 {
		m, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	if y := m.RowY(m.Cursor()); y < 0 {
		t.Errorf("the cursor row %d is out of view (offset %d)", m.Cursor(), m.offset)
	}
	for range 10 {
		m, _ = m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	}
	if m.Cursor() != 0 || m.RowY(0) < 0 {
		t.Error("and back")
	}
}
