package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tql/internal/connection"
)

func (h *harness) press(code rune, mod tea.KeyMod) {
	h.deliver(tea.KeyPressMsg{Code: code, Mod: mod})
}

func threeTabs(t *testing.T) *harness {
	t.Helper()
	srv := server(t, "srv", "books", "authors", "reviews")
	h := multi(t, 140, 40, srv)
	h.clickTreeRow(1)
	h.clickTreeRow(2)
	h.clickTreeRow(3)
	if len(h.m.Bench().Tabs()) != 3 {
		t.Fatalf("%d tabs", len(h.m.Bench().Tabs()))
	}
	return h
}

func TestAltArrowsHopBetweenSidebarAndBench(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	if h.m.Focus() != FocusBench {
		t.Fatal("starts on the bench")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Focus() != FocusSidebar {
		t.Error("alt+left goes to the sidebar")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Focus() != FocusSidebar {
		t.Error("nothing is further left: it stays")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if h.m.Focus() != FocusBench {
		t.Error("alt+right goes back to the bench")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if h.m.Focus() != FocusBench {
		t.Error("nothing is further right: it stays")
	}
	// A collapsed sidebar is revealed when you ask to go there.
	h.press('b', tea.ModCtrl)
	if h.m.Shell().Visible() {
		t.Fatal("ctrl+b collapses it")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
	if !h.m.Shell().Visible() || h.m.Focus() != FocusSidebar {
		t.Error("alt+left reveals the sidebar and focuses it")
	}
}

func TestCtrlBTogglesTheSidebarAndRescuesTheFocus(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press(tea.KeyLeft, tea.ModAlt)
	h.press('b', tea.ModCtrl)
	if h.m.Shell().Visible() || h.m.Focus() != FocusBench {
		t.Error("collapsing from the sidebar hands the focus to the bench")
	}
	w := h.m.Bench().Geometry().TableX
	h.press('b', tea.ModCtrl)
	if !h.m.Shell().Visible() || h.m.Bench().Geometry().TableX <= w {
		t.Error("ctrl+b reveals it again, and the bench makes room")
	}
}

func TestBracketBCyclesTabsLikeNeovim(t *testing.T) {
	h := threeTabs(t) // active: the last
	h.key("]")
	h.key("b")
	if h.m.Bench().ActiveIndex() != 0 {
		t.Errorf("]b wraps from the last to the first, got %d", h.m.Bench().ActiveIndex())
	}
	h.key("]")
	h.key("b")
	if h.m.Bench().ActiveIndex() != 1 {
		t.Errorf("]b is next: %d", h.m.Bench().ActiveIndex())
	}
	h.key("[")
	h.key("b")
	h.key("[")
	h.key("b")
	if h.m.Bench().ActiveIndex() != 2 {
		t.Errorf("[b is previous and wraps: %d", h.m.Bench().ActiveIndex())
	}
	// The sidebar marks follow.
	if !strings.Contains(h.openTitle(), "reviews") {
		t.Errorf("active tab %q", h.openTitle())
	}
}

func TestAPrefixThatIsNotFollowedByBIsSpent(t *testing.T) {
	h := threeTabs(t)
	h.key("]")
	h.key("j") // not b: the prefix is dropped, j is an ordinary key
	h.key("b") // so this b alone does nothing
	if h.m.Bench().ActiveIndex() != 2 {
		t.Errorf("a stale ] must not make a later b change tabs: %d", h.m.Bench().ActiveIndex())
	}
	h.key("]")
	h.key("]")
	h.key("b")
	if h.m.Bench().ActiveIndex() != 0 {
		t.Errorf("]]b: the second ] restarts the prefix: %d", h.m.Bench().ActiveIndex())
	}
}

func TestCycleWorksFromTheSidebarToo(t *testing.T) {
	h := threeTabs(t)
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("]")
	h.key("b")
	if h.m.Bench().ActiveIndex() != 0 || h.m.Focus() != FocusSidebar {
		t.Errorf("cycles without moving the focus: %d", h.m.Bench().ActiveIndex())
	}
}

func TestCtrlWClosesTheActiveTab(t *testing.T) {
	h := threeTabs(t)
	h.press('w', tea.ModCtrl)
	if len(h.m.Bench().Tabs()) != 2 || h.m.Bench().ActiveIndex() != 1 {
		t.Errorf("the last tab closed, its left neighbour is active: %d tabs, active %d",
			len(h.m.Bench().Tabs()), h.m.Bench().ActiveIndex())
	}
	h.press('w', tea.ModCtrl)
	h.press('w', tea.ModCtrl)
	h.wantText("Nothing open")
	h.press('w', tea.ModCtrl) // nothing left: harmless
}

func TestShellKeysStayOutOfTheWayOfTyping(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("/") // the filter box captures the keyboard
	for _, k := range []string{"]", "b", "["} {
		h.key(k)
	}
	h.press('b', tea.ModCtrl)
	if !h.m.Shell().Visible() {
		t.Error("ctrl+b must not collapse the sidebar while a filter is being typed")
	}
	if got := h.m.Tree().Filter(); got != "]b[" {
		t.Errorf("brackets are text in the filter: %q", got)
	}
	h.key("esc")
	// And inside the add-connection form.
	h.toConnections()
	h.clickPlus()
	h.typeText("[]b")
	if h.m.Form().Path() != "[]b" {
		t.Errorf("form text %q", h.m.Form().Path())
	}
	h.press('w', tea.ModCtrl)
	if !h.m.FormOpen() || len(h.m.Bench().Tabs()) == 0 {
		t.Error("ctrl+w must not close a tab behind the form")
	}
}

func TestTheHelpBoxListsTheShellKeys(t *testing.T) {
	h := multi(t, 160, 50, files(t)...)
	h.key("?")
	for _, s := range []string{"alt+←", "]b", "ctrl+w", "ctrl+b"} {
		h.wantText(s)
	}
}

func TestEnterEditsASavedConnectionFromTheKeyboard(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n")
	b := newFile(t, "b.csv", "id\n2\n")
	h := multi(t, 120, 40, newSaved(a), newSaved(b))
	h.toConnections()
	h.press(tea.KeyLeft, tea.ModAlt) // focus the sidebar
	h.key("j")
	h.press(tea.KeyEnter, 0)
	if !h.m.FormOpen() || h.m.Form().Path() != b {
		t.Fatalf("enter opens the second connection's settings: open=%v path=%q", h.m.FormOpen(), h.m.Form().Path())
	}
	h.key("esc")
}

func TestPageKeysReachOnlyTheFocusedTable(t *testing.T) {
	conns := []connection.Connection{connection.Generated(1000, 0, 0)}
	h := multi(t, 140, 40, conns...)
	h.wantText("rows 1–100 of 1,000")
	h.key("n")
	h.wantText("rows 101–200 of 1,000")
	h.key("p")
	h.wantText("rows 1–100 of 1,000")
	// With the sidebar focused n and p are the sidebar's keys, not the table's.
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("n")
	h.wantText("rows 1–100 of 1,000")
	// And while the filter box is capturing keys they are letters.
	h.key("/")
	h.key("n")
	h.key("p")
	if h.m.Tree().Filter() != "np" {
		t.Errorf("typed %q", h.m.Tree().Filter())
	}
	h.wantText("rows 1–100 of 1,000")
}

func TestSelectAndYankFromTheKeyboard(t *testing.T) {
	h := multi(t, 140, 40, files(t)...) // people.csv: id,name / 1 ann / 2 bob / 3 cy
	h.key("V")
	h.key("j")
	var clip string
	cmd := h.deliverCmd(tea.KeyPressMsg{Code: 'y', Text: "y"})
	// Run what y asked for, keeping the clipboard text for inspection.
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, b...)
			continue
		}
		if s, ok := clipboardText(msg); ok {
			clip = s
			continue
		}
		queue = append(queue, h.deliverCmd(msg))
	}
	// A CSV column is text, so its ids are strings: no guessing.
	for _, want := range []string{`"id": "1"`, `"name": "ann"`, `"id": "2"`, `"name": "bob"`} {
		if !strings.Contains(clip, want) {
			t.Errorf("the clipboard lacks %s:\n%s", want, clip)
		}
	}
	if strings.Contains(clip, "cy") {
		t.Errorf("only the selected rows:\n%s", clip)
	}
	h.wantText("copied 2 rows × 2 columns")
}
