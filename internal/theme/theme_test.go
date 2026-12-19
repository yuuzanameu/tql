package theme

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// cells renders s back into a canvas so every cell can be inspected.
func cells(s string, w, h int) *lipgloss.Canvas {
	c := lipgloss.NewCanvas(w, h)
	c.Compose(lipgloss.NewLayer(s))
	return c
}

func sameColour(a, b interface{ RGBA() (r, g, b, a uint32) }) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestEveryCellGetsABackground(t *testing.T) {
	red := lipgloss.NewStyle().Background(lipgloss.Color("#ff0000"))
	in := strings.Join([]string{
		"plain text",
		red.Render("red") + " gap " + red.Render("red"),
		"",
		"界 wide and 🙂",
		"short",
	}, "\n")
	const w, h = 24, 7 // taller and wider than the content
	out, _, _ := Apply(in, w, h)

	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Fatalf("%d lines, want %d", len(lines), h)
	}
	for y, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Errorf("line %d is %d wide, want %d: %q", y, got, w, ansi.Strip(l))
		}
	}

	c := cells(out, w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := c.CellAt(x, y)
			if cell != nil && cell.Width == 0 {
				continue // the second half of a wide character; its first cell paints both
			}
			if cell == nil || cell.Style.Bg == nil {
				t.Fatalf("cell (%d,%d) has no background", x, y)
			}
		}
	}
	// Colours a widget chose are left alone; only unpainted cells change.
	if c.CellAt(0, 1).Style.Bg == nil || sameColour(c.CellAt(0, 1).Style.Bg, Background) {
		t.Error("a widget's own background must survive")
	}
	if !sameColour(c.CellAt(0, 0).Style.Bg, Background) || !sameColour(c.CellAt(20, 6).Style.Bg, Background) {
		t.Error("unpainted cells take the app background")
	}
	// The text itself is untouched, wide characters included.
	if got := ansi.Strip(lines[3]); !strings.HasPrefix(got, "界 wide and 🙂") {
		t.Errorf("text changed: %q", got)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	once, _, _ := Apply("abc\ndef", 10, 3)
	if twice, _, _ := Apply(once, 10, 3); twice != once {
		t.Errorf("applying twice changed the output:\n%q\n%q", once, twice)
	}
}

func TestZeroSizeIsLeftAlone(t *testing.T) {
	a, _, _ := Apply("x", 0, 5)
	b, _, _ := Apply("x", 5, 0)
	if a != "x" || b != "x" {
		t.Error("an empty screen returns its input")
	}
}
