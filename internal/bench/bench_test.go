package bench

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/source/fake"
)

// load builds a bench with a loaded tab.
func load(t *testing.T, r image.Rectangle) Model {
	t.Helper()
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(r)
	cmds := []tea.Cmd{m.Init()}
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			cmds = append(cmds, msg...)
		default:
			var cmd tea.Cmd
			m, cmd = m.Update(msg)
			cmds = append(cmds, cmd)
		}
	}
	if !m.Tab().Ready() {
		t.Fatal("tab did not load")
	}
	return m
}

func TestGeometry(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(10, 2, 70, 22))
	g := m.Geometry()
	want := Geometry{TabBarY: 2, TableX: 10, TableTop: 3, FooterX: 11, FooterY: 21, FooterW: 58}
	if g != want {
		t.Errorf("%+v, want %+v", g, want)
	}
}

func TestViewIsExactlyItsRectangle(t *testing.T) {
	rects := []image.Rectangle{
		image.Rect(0, 0, 30, 4), image.Rect(3, 0, 50, 10), image.Rect(32, 0, 160, 50),
		image.Rect(0, 0, 12, 3), image.Rect(0, 0, 40, 2), image.Rect(0, 0, 40, 1),
	}
	for _, r := range rects {
		for _, withTab := range []bool{false, true} {
			var m Model
			if withTab {
				m = load(t, r)
			} else {
				m = New(nil)
				m.SetRect(r)
			}
			for _, focused := range []bool{true, false} {
				m.SetFocused(focused)
				lines := strings.Split(m.View(), "\n")
				if len(lines) != r.Dy() {
					t.Fatalf("%v tab=%v: %d lines", r, withTab, len(lines))
				}
				for y, l := range lines {
					if w := ansi.StringWidth(l); w != r.Dx() {
						t.Fatalf("%v tab=%v focus=%v: line %d is %d wide: %q", r, withTab, focused, y, w, ansi.Strip(l))
					}
				}
			}
		}
	}
	var none Model
	if none.View() != "" {
		t.Error("a bench with no area renders nothing")
	}
}

func TestTabBarAndFooterAreAlwaysThere(t *testing.T) {
	r := image.Rect(0, 0, 80, 20)
	m := load(t, r)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.Contains(lines[0], "things") {
		t.Errorf("tab bar: %q", lines[0])
	}
	if f := lines[len(lines)-1]; !strings.Contains(f, "? help") || !strings.Contains(f, "rows 1–100 of 1,000") {
		t.Errorf("footer: %q", f)
	}
	if !strings.Contains(lines[1], "id") {
		t.Errorf("the table's header sits right under the tab bar: %q", lines[1])
	}

	empty := New(nil)
	empty.SetRect(r)
	lines = strings.Split(ansi.Strip(empty.View()), "\n")
	if strings.TrimSpace(lines[0]) != "" || !strings.Contains(lines[len(lines)-1], "? help") {
		t.Errorf("empty bench: tab bar %q footer %q", lines[0], lines[len(lines)-1])
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Nothing open") {
		t.Error("the empty state explains itself")
	}
}

func TestHelpButtonAsksTheShell(t *testing.T) {
	for _, withTab := range []bool{true, false} {
		r := image.Rect(5, 1, 85, 25)
		var m Model
		if withTab {
			m = load(t, r)
		} else {
			m = New(nil)
			m.SetRect(r)
		}
		g := m.Geometry()
		x := g.FooterX + g.FooterW - 2 // inside "? help", right-aligned in the footer
		_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: g.FooterY, Button: tea.MouseLeft})
		if cmd == nil {
			t.Fatalf("tab=%v: no command from clicking the help button", withTab)
		}
		if _, ok := cmd().(OpenHelpMsg); !ok {
			t.Errorf("tab=%v: wrong message %T", withTab, cmd())
		}
		// Elsewhere on the footer, or with the right button, it does nothing.
		for _, ev := range []tea.MouseClickMsg{
			{X: g.FooterX + 1, Y: g.FooterY, Button: tea.MouseLeft},
			{X: x, Y: g.FooterY - 1, Button: tea.MouseLeft},
			{X: x, Y: g.FooterY, Button: tea.MouseRight},
		} {
			if _, cmd := m.Update(ev); cmd != nil {
				if _, ok := cmd().(OpenHelpMsg); ok {
					t.Errorf("tab=%v: %+v should not open help", withTab, ev)
				}
			}
		}
	}
}

func TestKeysOnlyReachAFocusedBench(t *testing.T) {
	m := load(t, image.Rect(0, 0, 100, 30))
	down := tea.KeyPressMsg{Code: tea.KeyDown}

	m.SetFocused(false)
	m, _ = m.Update(down)
	if m.Tab().Table().SelectedRowIndex() != 0 {
		t.Error("an unfocused bench must ignore keys")
	}
	m.SetFocused(true)
	m, _ = m.Update(down)
	if m.Tab().Table().SelectedRowIndex() != 1 {
		t.Error("a focused bench moves")
	}

	// Mouse events always get through: a scrollbar drag must end wherever the
	// button is released, whichever pane has focus.
	m.SetFocused(false)
	m, _ = m.Update(tea.MouseMotionMsg{X: 50, Y: 10})
	m, _ = m.Update(tea.MouseReleaseMsg{X: 50, Y: 10})
}

func TestHelpGroupsComeFromTheTab(t *testing.T) {
	if g := New(nil).HelpGroups(); g != nil {
		t.Errorf("an empty bench has nothing to list: %v", g)
	}
	m := load(t, image.Rect(0, 0, 100, 30))
	var all []string
	for _, g := range m.HelpGroups() {
		for _, b := range g {
			all = append(all, b.Help().Desc)
		}
	}
	text := strings.Join(all, "|")
	for _, want := range []string{"half page up", "sort", "change page", "retry a failed load"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing from %s", want, text)
		}
	}
}

func TestCloseButton(t *testing.T) {
	r := image.Rect(0, 0, 80, 20)
	m := load(t, r)
	plain := ansi.Strip(strings.Split(m.View(), "\n")[0])
	if !strings.Contains(plain, " things  × ") {
		t.Fatalf("tab bar: %q", plain)
	}
	x := ansi.StringWidth(plain[:strings.Index(plain, "×")]) // the × cell

	// The × and the cell either side are the button; nothing else is.
	zone := func(x int) bool { return m.inCloseZone(x, 0) }
	if !zone(x-1) || !zone(x) || !zone(x+1) || zone(x-2) || zone(x+2) {
		t.Errorf("close zone should be exactly [%d,%d]", x-1, x+1)
	}
	if m.inCloseZone(x, 1) || m.inCloseZone(x, -1) {
		t.Error("the button is on the tab bar line only")
	}

	// Hovering recolours the × without moving anything.
	idle := m.View()
	hovered, _ := m.Update(tea.MouseMotionMsg{X: x, Y: 0})
	if hovered.View() == idle || ansi.Strip(hovered.View()) != ansi.Strip(idle) {
		t.Error("hovering the close button should change its colour only")
	}
	away, _ := hovered.Update(tea.MouseMotionMsg{X: 500, Y: 100}) // well off the bench (a table cell would get its own hover colour)
	if away.View() != idle {
		t.Error("the button returns to its idle colour")
	}

	// Near misses and other buttons do nothing.
	for _, ev := range []tea.MouseClickMsg{
		{X: x + 2, Y: 0, Button: tea.MouseLeft},
		{X: x, Y: 1, Button: tea.MouseLeft},
		{X: x, Y: 0, Button: tea.MouseRight},
	} {
		if m2, _ := m.Update(ev); m2.Tab() == nil {
			t.Errorf("%+v must not close the tab", ev)
		}
	}

	// A click on it unmounts the tab and the bench shows its empty state.
	m, cmd := m.Update(tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
	if cmd != nil {
		t.Error("closing needs no follow-up command")
	}
	if m.Tab() != nil {
		t.Fatal("the tab should be gone")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Nothing open") || !strings.Contains(view, "? help") {
		t.Errorf("empty bench after closing:\n%s", view)
	}
	m.CloseTab() // closing again is harmless
	if _, cmd := m.Update(tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft}); cmd != nil {
		t.Error("nothing is left to click")
	}
}

func TestNoCloseButtonWhenThereIsNoRoom(t *testing.T) {
	// 6 columns: one bar cell, then at most 5 for the tab, too little for title + ×.
	m := load(t, image.Rect(0, 0, 6, 8))
	line := ansi.Strip(strings.Split(m.View(), "\n")[0])
	if strings.Contains(line, "×") {
		t.Errorf("no room for a button: %q", line)
	}
	for x := 0; x < 6; x++ {
		if m.inCloseZone(x, 0) {
			t.Errorf("x=%d should not close a tab with no button", x)
		}
	}
	if w := ansi.StringWidth(strings.Split(m.View(), "\n")[0]); w != 6 {
		t.Errorf("tab bar is %d wide", w)
	}
	// 7 columns is the least that fits a one-character title and the button.
	m = load(t, image.Rect(0, 0, 7, 8))
	if line := ansi.Strip(strings.Split(m.View(), "\n")[0]); !strings.Contains(line, "×") {
		t.Errorf("7 columns should fit the button: %q", line)
	}
}

func TestLongTitlesLeaveRoomForTheButton(t *testing.T) {
	m := New(NewTab(strings.Repeat("very-long-name-", 10), fake.New(10), 100))
	m.SetRect(image.Rect(0, 0, 40, 10))
	line := ansi.Strip(strings.Split(m.View(), "\n")[0])
	if !strings.Contains(line, "…  × ") {
		t.Errorf("a long title is cut, the button stays: %q", line)
	}
	if ansi.StringWidth(line) != 40 {
		t.Errorf("width %d", ansi.StringWidth(line))
	}
	x := ansi.StringWidth(line[:strings.Index(line, "×")])
	if !m.inCloseZone(x, 0) {
		t.Error("the button still works with a cut title")
	}
}

func TestSetTabReplacesTheOpenTab(t *testing.T) {
	r := image.Rect(5, 0, 85, 24)
	m := load(t, r)
	old := m.Tab()
	next := NewTab("other", fake.New(10), 100)
	m.SetTab(next)
	if m.Tab() != next {
		t.Fatal("the new tab should be open")
	}
	// The new tab is laid out where the old one was.
	if g := m.Geometry(); g.TableX != 5 {
		t.Errorf("geometry %+v", g)
	}
	if first := strings.Split(ansi.Strip(m.View()), "\n")[0]; !strings.Contains(first, "other") {
		t.Errorf("tab bar: %q", first)
	}
	// The old tab was closed: its window no longer delivers anything.
	_ = old
	// Replacing with nothing gives the empty state, and closing is safe at any point.
	m.SetTab(nil)
	if !strings.Contains(ansi.Strip(m.View()), "Nothing open") {
		t.Error("no tab: empty state")
	}
	m.SetTab(nil)
}
