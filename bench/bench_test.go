package bench

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/source/fake"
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
	want := Geometry{TabBarY: 2, TableX: 11, TableTop: 3, FooterX: 11, FooterY: 21, FooterW: 58}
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
