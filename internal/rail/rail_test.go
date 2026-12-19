package rail

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func rail3(height, current int) Model {
	m := New()
	m.Set(height, []Entry{{"pr", "prod"}, {"st", "staging"}, {"pe", "people.csv"}}, current, "")
	return m
}

func rows(m Model, h int, open bool) []string {
	return strings.Split(ansi.Strip(m.View(h, open)), "\n")
}

func TestViewIsExactlyTheRightSize(t *testing.T) {
	for _, h := range []int{1, 3, 5, 6, 7, 10, 24, 80} {
		for _, open := range []bool{true, false} {
			m := rail3(h, 1)
			m.SetHover(Home, true)
			lines := strings.Split(m.View(h, open), "\n")
			if len(lines) != h {
				t.Fatalf("height %d: %d lines", h, len(lines))
			}
			for y, l := range lines {
				if w := ansi.StringWidth(l); w != Width {
					t.Errorf("height %d line %d is %d wide: %q", h, y, w, l)
				}
			}
		}
	}
}

func TestHomeThenTheNumberedWorkbenches(t *testing.T) {
	m := rail3(30, 1)
	l := rows(m, 30, true)
	if l[m.GlyphY(Home)] != " ⌂ " || l[m.GlyphY(0)] != " pr" || l[m.GlyphY(1)] != "▎st" || l[m.GlyphY(2)] != " pe" {
		t.Fatalf("rows:\n%s", strings.Join(l, "\n"))
	}
	if strings.TrimSpace(l[m.GlyphY(0)+1]) != "1" || strings.TrimSpace(strings.TrimPrefix(l[m.GlyphY(1)+1], "▎")) != "2" {
		t.Error("each workbench is numbered, for alt+1…9")
	}
	// Collapsed, the current workbench stays marked; home does not.
	if l = rows(m, 30, false); !strings.HasPrefix(l[m.GlyphY(1)], "▎") {
		t.Error("the current workbench says which connection the bench belongs to")
	}
	if l = rows(rail3(30, Home), 30, false); strings.Contains(strings.Join(l, ""), "▎") {
		t.Error("home is not marked with its sidebar collapsed")
	}
}

func TestItemAt(t *testing.T) {
	m := rail3(30, Home)
	for i := Home; i < 3; i++ {
		for _, dy := range []int{-1, 0, 1} {
			if got, ok := m.ItemAt(1, m.GlyphY(i)+dy); !ok || got != i {
				t.Errorf("item %d row %+d: %d %v", i, dy, got, ok)
			}
		}
	}
	for _, p := range [][2]int{{1, 0}, {1, 13}, {3, 2}, {-1, 2}} {
		if _, ok := m.ItemAt(p[0], p[1]); ok {
			t.Errorf("nothing at %v", p)
		}
	}
	if m.Label(Home) != "Connections" || m.Label(1) != "staging" {
		t.Error("labels")
	}
}

func TestMoreWorkbenchesThanRowsScrollToTheCurrentOne(t *testing.T) {
	var es []Entry
	for _, s := range []string{"a0", "a1", "a2", "a3", "a4", "a5"} {
		es = append(es, Entry{s, s})
	}
	m := New()
	m.Set(13, es, 0, "") // room for home, two workbenches and the toggle
	m.Set(13, es, 4, "")
	l := rows(m, 13, true)
	if m.GlyphY(4) < 0 || l[m.GlyphY(4)] != "▎a4" || m.GlyphY(0) != -1 {
		t.Fatalf("the current one is in view:\n%s", strings.Join(l, "\n"))
	}
	m.Scroll(-10)
	if m.GlyphY(0) < 0 {
		t.Error("the wheel goes back to the start")
	}
	m.Scroll(100)
	if m.GlyphY(5) < 0 {
		t.Error("and to the end, no further")
	}
	m.Set(13, es, 4, "") // nothing changed: the scroll stays where the wheel left it
	if m.GlyphY(5) < 0 {
		t.Error("scroll position kept")
	}
}

func TestToggleAtTheBottom(t *testing.T) {
	const h = 30
	m := rail3(h, 0)
	if rows(m, h, true)[ToggleGlyphY(h)] != " « " || rows(m, h, false)[ToggleGlyphY(h)] != " » " {
		t.Error("toggle glyphs")
	}
	for y := 0; y < h; y++ {
		if ToggleAt(1, y, h) != (y >= h-3) {
			t.Errorf("row %d", y)
		}
	}
	if HasToggle(6) || !HasToggle(7) || ToggleAt(3, h-2, h) {
		t.Error("toggle bounds")
	}
	plain := m.View(h, true)
	m.SetHoverToggle(true)
	if hov := m.View(h, true); hov == plain || ansi.Strip(hov) != ansi.Strip(plain) {
		t.Error("hovering only changes colour")
	}
}

func TestHoverChangesColourOnly(t *testing.T) {
	m := rail3(30, 0)
	idle := m.View(30, true)
	m.SetHover(1, true)
	if h := m.View(30, true); h == idle || ansi.Strip(h) != ansi.Strip(idle) {
		t.Error("hover")
	}
	m.SetHover(0, false)
	if m.View(30, true) != idle {
		t.Error("leaving removes it")
	}
}
