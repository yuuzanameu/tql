package rail

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestViewIsExactlyTheRightSize(t *testing.T) {
	for _, h := range []int{0, 1, 3, 5, 6, 7, 24, 80} {
		for _, open := range []bool{true, false} {
			m := New()
			m.SetHover(Connections, true)
			lines := strings.Split(m.View(h, open), "\n")
			if h == 0 {
				continue
			}
			if len(lines) != h {
				t.Fatalf("height %d: %d lines", h, len(lines))
			}
			for y, l := range lines {
				if w := ansi.StringWidth(l); w != Width {
					t.Errorf("height %d line %d is %d wide", h, y, w)
				}
			}
		}
	}
}

func TestGlyphsAreWhereTheyShouldBe(t *testing.T) {
	m := New()
	lines := strings.Split(ansi.Strip(m.View(14, true)), "\n")
	if lines[GlyphY(Tables)] != "▎⛁ " {
		t.Errorf("tables row %q", lines[GlyphY(Tables)])
	}
	if lines[GlyphY(Connections)] != " ⇄ " {
		t.Errorf("connections row %q", lines[GlyphY(Connections)])
	}
	if lines[0] != "   " {
		t.Errorf("the top row is blank: %q", lines[0])
	}
	if GlyphY(Connections) >= GlyphY(Tables) {
		t.Error("Connections is the first item, Tables the second")
	}
	// Collapsed sidebar: nothing is marked active.
	lines = strings.Split(ansi.Strip(m.View(14, false)), "\n")
	if strings.Contains(strings.Join(lines, ""), "▎") {
		t.Error("no active marker when the sidebar is collapsed")
	}
}

func TestActiveFollowsTheCurrentItem(t *testing.T) {
	m := New()
	m.Current = Connections
	lines := strings.Split(ansi.Strip(m.View(14, true)), "\n")
	if lines[GlyphY(Connections)] != "▎⇄ " || lines[GlyphY(Tables)] != " ⛁ " {
		t.Errorf("%q %q", lines[GlyphY(Tables)], lines[GlyphY(Connections)])
	}
	// The whole 3-row target of the active item carries the marker.
	for r := 0; r < itemH; r++ {
		if !strings.HasPrefix(lines[firstRow+int(Connections)*itemH+r], "▎") {
			t.Errorf("row %d of the active item lacks the marker", r)
		}
	}
}

func TestHoverAndActiveLookDifferent(t *testing.T) {
	m := New()
	idle := m.View(14, true)
	m.SetHover(Connections, true)
	hovered := m.View(14, true)
	if idle == hovered {
		t.Error("hover should change how an item looks")
	}
	if ansi.Strip(idle) != ansi.Strip(hovered) {
		t.Error("hover changes colour only, not the text")
	}
	m.SetHover(0, false)
	if m.View(14, true) != idle {
		t.Error("leaving removes the hover")
	}
	if _, ok := m.Hover(); ok {
		t.Error("no hover expected")
	}
}

func TestItemAt(t *testing.T) {
	cases := []struct {
		x, y int
		want Item
		ok   bool
	}{
		{1, 0, 0, false}, // the blank top row
		{0, 1, Connections, true}, {1, 2, Connections, true}, {2, 3, Connections, true},
		{0, 4, Tables, true}, {1, 5, Tables, true}, {2, 6, Tables, true},
		{1, 7, 0, false}, // below the last item
		{3, 2, 0, false}, // right of the rail
		{-1, 2, 0, false},
	}
	for _, c := range cases {
		got, ok := ItemAt(c.x, c.y)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ItemAt(%d,%d) = %v %v, want %v %v", c.x, c.y, got, ok, c.want, c.ok)
		}
	}
	if Tables.Label() != "Tables" || Connections.Label() != "Connections" {
		t.Error("labels")
	}
}

func TestEveryGlyphIsBoldInEveryState(t *testing.T) {
	// A glyph that is bold only when selected can come from a different font
	// than the unselected one, so all of them are bold, always.
	for _, open := range []bool{true, false} {
		for _, hover := range []bool{true, false} {
			m := New()
			m.SetHover(Tables, hover)
			m.SetHoverToggle(hover)
			lines := strings.Split(m.View(14, open), "\n")
			for _, y := range []int{GlyphY(Connections), GlyphY(Tables), ToggleGlyphY(14)} {
				if !strings.Contains(lines[y], "\x1b[1") {
					t.Errorf("open=%v hover=%v row %d is not bold: %q", open, hover, y, lines[y])
				}
			}
		}
	}
	// The same glyph characters are drawn whatever the state.
	a := ansi.Strip(New().View(14, true))
	m := New()
	m.Current = Connections
	m.SetHover(Tables, true)
	b := ansi.Strip(m.View(14, true))
	for _, g := range []string{"⇄", "⛁"} {
		if strings.Count(a, g) != 1 || strings.Count(b, g) != 1 {
			t.Errorf("glyph %s should appear exactly once whatever the state", g)
		}
	}
}

func TestToggleAtTheBottom(t *testing.T) {
	const h = 20
	m := New()
	open := strings.Split(ansi.Strip(m.View(h, true)), "\n")
	closed := strings.Split(ansi.Strip(m.View(h, false)), "\n")
	if open[ToggleGlyphY(h)] != " « " || closed[ToggleGlyphY(h)] != " » " {
		t.Errorf("toggle rows %q %q", open[ToggleGlyphY(h)], closed[ToggleGlyphY(h)])
	}
	if ToggleGlyphY(h) != h-2 {
		t.Errorf("the glyph sits in the middle of the bottom 3 rows: %d", ToggleGlyphY(h))
	}
	for y := 0; y < h; y++ {
		on := ToggleAt(1, y, h)
		if on != (y >= h-3) {
			t.Errorf("row %d: toggle hit %v", y, on)
		}
	}
	if ToggleAt(3, h-2, h) || ToggleAt(-1, h-2, h) {
		t.Error("the toggle is exactly the rail's width")
	}
	// Hovering changes colour only.
	plain := m.View(h, true)
	m.SetHoverToggle(true)
	if hov := m.View(h, true); hov == plain || ansi.Strip(hov) != ansi.Strip(plain) {
		t.Error("hovering the toggle should only change its colour")
	}
	if !m.HoverToggle() {
		t.Error("HoverToggle")
	}
	// The labels name the action.
	if ToggleLabel(true) != "Collapse sidebar" || ToggleLabel(false) != "Expand sidebar" {
		t.Error("toggle labels")
	}
	// A rail too short for it leaves the items alone instead of overlapping them.
	if HasToggle(9) || !HasToggle(10) {
		t.Errorf("toggle needs 10 rows: 9=%v 10=%v", HasToggle(9), HasToggle(10))
	}
	short := strings.Split(ansi.Strip(New().View(9, true)), "\n")
	if strings.Contains(strings.Join(short, ""), "«") {
		t.Error("no toggle on a short rail")
	}
	if ToggleAt(1, 8, 9) {
		t.Error("no toggle target on a short rail")
	}
}
