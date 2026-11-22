package sidebar

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPlaceholderIsExactlyTheRightSize(t *testing.T) {
	for _, w := range []int{1, 5, 16, 28, 60} {
		for _, h := range []int{1, 2, 3, 10} {
			for _, focused := range []bool{true, false} {
				v := Placeholder(Props{Title: "Connections", Hint: "nothing here yet, add one with +", Focused: focused}, w, h)
				lines := strings.Split(v, "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d: %d lines", w, h, len(lines))
				}
				for y, l := range lines {
					if got := ansi.StringWidth(l); got != w {
						t.Errorf("%dx%d line %d is %d wide: %q", w, h, y, got, ansi.Strip(l))
					}
				}
			}
		}
	}
	if Placeholder(Props{}, 0, 5) != "" || Placeholder(Props{}, 5, 0) != "" {
		t.Error("an empty area renders nothing")
	}
}

func TestFocusChangesColourNotText(t *testing.T) {
	a := Placeholder(Props{Title: "Tables", Hint: "x", Focused: true}, 20, 4)
	b := Placeholder(Props{Title: "Tables", Hint: "x", Focused: false}, 20, 4)
	if a == b || ansi.Strip(a) != ansi.Strip(b) {
		t.Error("focus should only change colours")
	}
	if !strings.Contains(ansi.Strip(a), " Tables") {
		t.Errorf("title missing: %q", ansi.Strip(a))
	}
}
