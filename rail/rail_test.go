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
	lines := strings.Split(ansi.Strip(m.View(12, true)), "\n")
	if lines[GlyphY(Tables)] != "▎⛁ " {
		t.Errorf("tables row %q", lines[GlyphY(Tables)])
	}
	if lines[GlyphY(Connections)] != " ⇄ " {
		t.Errorf("connections row %q", lines[GlyphY(Connections)])
	}
	if lines[0] != "   " {
		t.Errorf("the top row is blank: %q", lines[0])
	}
	// Collapsed sidebar: nothing is marked active.
	lines = strings.Split(ansi.Strip(m.View(12, false)), "\n")
	if strings.Contains(strings.Join(lines, ""), "▎") {
		t.Error("no active marker when the sidebar is collapsed")
	}
}

func TestActiveFollowsTheCurrentItem(t *testing.T) {
	m := New()
	m.Current = Connections
	lines := strings.Split(ansi.Strip(m.View(12, true)), "\n")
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
	idle := m.View(12, true)
	m.SetHover(Connections, true)
	hovered := m.View(12, true)
	if idle == hovered {
		t.Error("hover should change how an item looks")
	}
	if ansi.Strip(idle) != ansi.Strip(hovered) {
		t.Error("hover changes colour only, not the text")
	}
	m.SetHover(0, false)
	if m.View(12, true) != idle {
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
		{0, 1, Tables, true}, {1, 2, Tables, true}, {2, 3, Tables, true},
		{0, 4, Connections, true}, {1, 5, Connections, true}, {2, 6, Connections, true},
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
