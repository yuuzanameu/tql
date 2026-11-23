package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func sidebarPoint(h *harness) (x, y int) {
	r := h.m.Shell().Rects().Sidebar
	return r.Min.X + 3, r.Min.Y + 6
}

func TestTheKeyboardFollowsThePointerBetweenSidebarAndBench(t *testing.T) {
	h := multi(t, 140, 40, files(t)...)
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Fatal("pointer over the table: the bench has the keyboard")
	}
	x, y := sidebarPoint(h)
	h.hover(x, y)
	if h.m.Focus() != FocusSidebar {
		t.Error("pointer over the sidebar: the sidebar has it")
	}
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Error("and back")
	}
	// Keys go where the pointer is.
	h.key("j")
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("the table takes the key")
	}
}

func TestTheRailTheDividerAndTheTabBarDoNotMoveTheKeyboardBetweenPanes(t *testing.T) {
	h := multi(t, 140, 40, files(t)...)
	x, y := sidebarPoint(h)
	h.hover(x, y)
	r := h.m.Shell().Rects()
	h.hover(r.Rail.Min.X, r.Rail.Min.Y+6)
	if h.m.Focus() != FocusSidebar {
		t.Error("the rail is a control strip: it never changes the focus")
	}
	h.hover(r.Divider.Min.X, r.Divider.Min.Y+6)
	if h.m.Focus() != FocusSidebar {
		t.Error("nor does the divider")
	}
}

func TestHoveringTheViewerAndTheTableMovesTheKeyboardBetweenThem(t *testing.T) {
	h := multi(t, 160, 40, jsonRows(t)...)
	h.press('o', tea.ModCtrl)
	if !h.m.Bench().ViewerFocused() {
		t.Fatal("the viewer is open and focused")
	}
	h.hoverBench()
	if h.m.Bench().ViewerFocused() || h.m.Focus() != FocusBench {
		t.Error("pointer over the table: the table")
	}
	v := h.tab().ViewerRect()
	h.hover(v.Min.X+4, v.Min.Y+3)
	if !h.m.Bench().ViewerFocused() {
		t.Error("pointer over the viewer: the viewer")
	}
	// Moving out to the sidebar and back over the table lands on the table.
	x, y := sidebarPoint(h)
	h.hover(x, y)
	if h.m.Focus() != FocusSidebar {
		t.Fatal("the sidebar")
	}
	h.hoverBench()
	if h.m.Bench().ViewerFocused() {
		t.Error("over the table, not the viewer")
	}
	// The divider and the tab bar leave the table/viewer choice as it is.
	h.hover(v.Min.X+4, v.Min.Y+3)
	g := h.geo()
	h.hover(g.TableX+2, g.TabBarY)
	if !h.m.Bench().ViewerFocused() {
		t.Error("the tab bar does not take the keyboard off the viewer")
	}
}

func TestTypingAndDraggingAreNeverInterruptedByThePointer(t *testing.T) {
	h := multi(t, 140, 40, files(t)...)
	h.hoverBench()
	h.key("/") // the table's filter box has the keyboard
	if !h.m.Bench().Editing() {
		t.Fatal("typing in the filter")
	}
	x, y := sidebarPoint(h)
	h.hover(x, y)
	if h.m.Focus() != FocusBench || !h.m.Bench().Editing() {
		t.Error("the pointer wandering off must not stop what is being typed")
	}
	h.key("esc")

	// A held button is a drag: it does not change the focus.
	h.hoverBench()
	h.deliver(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
	if h.m.Focus() != FocusBench {
		t.Error("a drag never moves the focus")
	}
	// The sidebar's own filter box is protected the same way.
	h.hover(x, y)
	h.key("/")
	if !h.m.Tree().Editing() {
		t.Fatal("the sidebar filter has the keyboard")
	}
	h.hoverBench()
	if h.m.Focus() != FocusSidebar {
		t.Error("typing in the sidebar's filter is not interrupted either")
	}
}

func TestAPopUpAndTheHelpBoxKeepTheKeyboard(t *testing.T) {
	h := multi(t, 140, 40, files(t)...)
	h.hoverBench()
	h.key("?")
	if !h.m.HelpOpen() {
		t.Fatal("help is open")
	}
	x, y := sidebarPoint(h)
	h.hover(x, y)
	if h.m.Focus() != FocusBench {
		t.Error("the pointer does not change the focus under the help box")
	}
}
