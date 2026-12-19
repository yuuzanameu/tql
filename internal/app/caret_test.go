package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The cursor in a one-line box is the terminal's own: moving it does not move the text.
func TestTheCursorTakesNoRoomInABox(t *testing.T) {
	h := multi(t, 120, 40)
	h.press('n', tea.ModCtrl)
	for _, k := range "abc" {
		h.key(string(k))
	}
	at := func() (int, int) {
		c := h.m.View().Cursor
		if c == nil || c.Shape != tea.CursorBar {
			t.Fatalf("no cursor:\n%s", h.text())
		}
		return c.Position.X, c.Position.Y
	}
	x, y := at()
	before := h.screen()[y]
	h.key("left")
	if nx, ny := at(); nx != x-1 || ny != y || h.screen()[y] != before || !strings.Contains(before, "abc") {
		t.Errorf("%d,%d then %d,%d\n%q\n%q", x, y, nx, ny, before, h.screen()[y])
	}
	if strings.Contains(h.m.View().Content, "58;2;1;2;3") {
		t.Error("the mark is left on screen")
	}
	h.press(tea.KeyEscape, 0)
	if h.m.View().Cursor != nil {
		t.Error("a cursor with no box")
	}
}
