package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

func tabTitles(h *harness) string {
	var out []string
	for _, t := range h.m.Bench().Tabs() {
		out = append(out, t.Title())
	}
	return strings.Join(out, ", ")
}

func TestEachObjectOpensInItsOwnTabAtTheEnd(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors", "reviews")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1) // books
	h.clickTreeRow(2) // authors
	h.clickTreeRow(3) // reviews
	if n := len(h.m.Bench().Tabs()); n != 3 {
		t.Fatalf("three objects, %d tabs: %s", n, tabTitles(h))
	}
	if h.m.Bench().ActiveIndex() != 2 {
		t.Errorf("the newest tab is active, got %d", h.m.Bench().ActiveIndex())
	}
	if !strings.Contains(h.openTitle(), "reviews") {
		t.Errorf("active tab %q", h.openTitle())
	}
}

func TestOpeningAnOpenObjectJustActivatesItsTab(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1) // books
	h.clickTreeRow(2) // authors
	books := h.m.Bench().Tabs()[0]
	h.clickTreeRow(1) // books again
	if len(h.m.Bench().Tabs()) != 2 {
		t.Fatalf("no duplicate tab: %s", tabTitles(h))
	}
	if h.m.Bench().Tab() != books || h.m.Bench().ActiveIndex() != 0 {
		t.Error("its tab is activated, the very same tab")
	}
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Error("and the bench gets the keyboard once the pointer is over it")
	}
}

func TestTheSidebarMarksEveryMountedObjectAndTheActiveOneBrightest(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors", "reviews")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1) // books
	h.clickTreeRow(2) // authors; reviews is not mounted
	// look is how a row is dressed: its colour codes, not its words.
	look := func(row int) string {
		h.motion(h.geo().TableX+40, h.geo().TableTop+8) // leave the sidebar: no row hovered
		h.click(h.geo().TableX+40, h.geo().TableTop+8)  // and focus the bench: no row under the cursor
		_, y := h.treeRowXY(row)
		r := h.m.Shell().Rects().Sidebar
		line := ansi.Cut(strings.Split(h.m.View().Content, "\n")[y], r.Min.X, r.Max.X-2) // short of the edge: a cut also carries the next cell's colour codes
		return strings.Join(sgr.FindAllString(line, -1), "")
	}
	text := func(row int) string {
		_, y := h.treeRowXY(row)
		r := h.m.Shell().Rects().Sidebar
		return ansi.Strip(ansi.Cut(strings.Split(h.m.View().Content, "\n")[y], r.Min.X, r.Max.X))
	}
	books, authors, reviews := look(1), look(2), look(3)
	if books == authors || books == reviews || authors == reviews {
		t.Fatalf("the three rows should look different (active, mounted, not open)")
	}
	if !strings.Contains(text(2), "▎") {
		t.Errorf("the active row has the accent bar: %q", text(2))
	}
	if strings.Contains(text(1), "▎") || strings.Contains(text(3), "▎") {
		t.Error("only the active row has the bar")
	}
	// Activating the other tab moves the brightest mark.
	h.click(h.geo().TableX+3, h.geo().TabBarY) // first tab
	if h.m.Bench().ActiveIndex() != 0 {
		t.Fatalf("active %d", h.m.Bench().ActiveIndex())
	}
	if look(1) == books && look(2) == authors {
		t.Error("switching tabs should move the active mark")
	}
	// Closing a tab unmounts its object, and the sidebar is told.
	h.deliver(tea.MouseClickMsg{X: h.geo().TableX + 3, Y: h.geo().TabBarY, Button: tea.MouseMiddle})
	if n := len(h.m.Bench().Mounted()); n != 1 {
		t.Errorf("one object is still mounted, got %d", n)
	}
	if strings.Contains(text(2), "▎") != true {
		t.Errorf("authors is the active tab now and carries the bar: %q", text(2))
	}
}

func TestSwitchingTabsRestoresEachExactlyAsLeft(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1)
	h.clickTreeRow(2)
	// Select a row in the active (second) tab.
	h.click(h.geo().TableX+20, h.geo().TableTop+3)
	second := h.m.Bench().Tab().Table().SelectedRowIndex()
	h.click(h.geo().TableX+3, h.geo().TabBarY) // back to the first tab
	if h.m.Bench().Tab().Table().SelectedRowIndex() == second && second != 0 {
		t.Error("the first tab has its own selection")
	}
	h.clickTreeRow(2) // the sidebar can switch back too
	if h.m.Bench().Tab().Table().SelectedRowIndex() != second {
		t.Errorf("the second tab came back as it was left: row %d, was %d",
			h.m.Bench().Tab().Table().SelectedRowIndex(), second)
	}
}

func TestTwentyTabsAreAllReachableWithTheMouse(t *testing.T) {
	var objs []string
	for i := 0; i < 20; i++ {
		objs = append(objs, fmt.Sprintf("coll-%02d", i))
	}
	srv := server(t, "big", objs...)
	h := multi(t, 120, 60, srv)
	for i := 0; i < 20; i++ {
		h.clickTreeRow(1 + i)
	}
	if n := len(h.m.Bench().Tabs()); n != 20 {
		t.Fatalf("%d tabs", n)
	}
	line := ansi.Strip(h.screen()[h.geo().TabBarY])
	if !strings.Contains(line, "‹") || !strings.Contains(line, "›") {
		t.Fatalf("twenty tabs scroll: %q", line)
	}
	// Scroll all the way left with the wheel, then click each visible tab in turn
	// while walking right: every one of the twenty gets selected at some point.
	for range 30 {
		h.deliver(tea.MouseWheelMsg{X: h.geo().TableX + 30, Y: h.geo().TabBarY, Button: tea.MouseWheelUp})
	}
	selected := map[int]bool{}
	for range 30 {
		for x := h.geo().TableX + 3; x < h.geo().TableX+110; x += 12 {
			h.click(x, h.geo().TabBarY)
			selected[h.m.Bench().ActiveIndex()] = true
		}
		h.deliver(tea.MouseWheelMsg{X: h.geo().TableX + 30, Y: h.geo().TabBarY, Button: tea.MouseWheelDown})
	}
	if len(selected) != 20 {
		t.Errorf("only %d of 20 tabs could be selected with the mouse", len(selected))
	}
}

func TestClosingTabsFromTheMouseUpdatesTheSidebar(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1)
	h.clickTreeRow(2)
	h.deliver(tea.MouseClickMsg{X: h.geo().TableX + 3, Y: h.geo().TabBarY, Button: tea.MouseMiddle})
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatalf("middle-click closed the first tab: %s", tabTitles(h))
	}
	// Reopening the closed object makes a fresh tab (it was really unmounted).
	h.clickTreeRow(1)
	if len(h.m.Bench().Tabs()) != 2 || !strings.Contains(h.openTitle(), "books") {
		t.Errorf("reopened: %s / %s", tabTitles(h), h.openTitle())
	}
}
