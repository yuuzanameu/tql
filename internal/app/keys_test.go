package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tql/internal/connection"
	"tql/internal/keymap"
	"tql/internal/rail"
	"tql/internal/source/fake"
	"tql/internal/table"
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
	if h.m.Focus() != FocusBench || h.m.Bench().ViewerFocused() || h.m.Bench().ViewerOpen() {
		t.Error("alt+right from the table does not open or enter the JSON viewer")
	}
	h.press('o', tea.ModCtrl)
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Focus() != FocusBench || h.m.Bench().ViewerFocused() {
		t.Error("one hop left from the viewer is the table, not the sidebar")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if !h.m.Bench().ViewerFocused() || !h.m.Bench().ViewerOpen() {
		t.Error("with the viewer still open, alt+right from the table hops back into it")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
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
	for _, s := range []string{"alt+←", "] b", "ctrl+w", "ctrl+b"} {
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

func TestClosingTheLastTabMovesTheFocusToTheSidebar(t *testing.T) {
	for name, closeIt := range map[string]func(h *harness){
		"ctrl+w": func(h *harness) { h.press('w', tea.ModCtrl) },
		"×":      func(h *harness) { h.click(h.xOfClose(), h.geo().TabBarY) },
		"middle-click": func(h *harness) {
			h.deliver(tea.MouseClickMsg{X: h.geo().TableX + 3, Y: h.geo().TabBarY, Button: tea.MouseMiddle})
		},
	} {
		h := multi(t, 120, 40, files(t)[:1]...)
		if h.m.Focus() != FocusBench || len(h.m.Bench().Tabs()) != 1 {
			t.Fatalf("%s: starts on the bench with one tab", name)
		}
		closeIt(h)
		if len(h.m.Bench().Tabs()) != 0 {
			t.Fatalf("%s: the tab closed", name)
		}
		if h.m.Focus() != FocusSidebar {
			t.Errorf("%s: closing the last tab focuses the sidebar", name)
		}
	}
	// A collapsed sidebar is revealed.
	h := multi(t, 120, 40, files(t)[:1]...)
	h.press('b', tea.ModCtrl)
	h.press('w', tea.ModCtrl)
	if !h.m.Shell().Visible() || h.m.Focus() != FocusSidebar {
		t.Error("the sidebar comes back with the focus")
	}
	// Other tabs left: the focus stays where it was.
	h2 := threeTabs(t)
	h2.hoverBench() // the keyboard follows the pointer: it is over the bench
	h2.press('w', tea.ModCtrl)
	if h2.m.Focus() != FocusBench {
		t.Error("closing one of several tabs keeps the focus on the bench")
	}
	// An app that starts with nothing open starts on the sidebar, and stays there.
	if e := multi(t, 120, 40); e.m.Focus() != FocusSidebar {
		t.Error("empty at start: the sidebar has the keyboard")
	}
}

func (h *harness) xOfClose() int {
	x, _ := h.find("×")
	return x
}

func TestCtrlBackslashAlsoTogglesTheSidebar(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.deliver(tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl})
	if h.m.Shell().Visible() {
		t.Fatal("ctrl+\\ collapses it")
	}
	h.deliver(tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl})
	if !h.m.Shell().Visible() {
		t.Error("and reveals it")
	}
	h.press('b', tea.ModCtrl)
	if h.m.Shell().Visible() {
		t.Error("ctrl+b still works")
	}
}

func TestCtrlNOpensTheNewConnectionPopup(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press('n', tea.ModCtrl)
	if !h.m.FormOpen() || !h.m.Form().Adding() {
		t.Fatal("ctrl+n opens the add form")
	}
	h.wantText("Add connection")
	// While the form is open ctrl+n is just a key for the form: no second form, no crash.
	h.press('n', tea.ModCtrl)
	h.key("esc")
	if h.m.FormOpen() {
		t.Error("esc closes it")
	}
	// Not while a filter box is capturing the keyboard.
	h.key("/")
	h.press('n', tea.ModCtrl)
	if h.m.FormOpen() {
		t.Error("ctrl+n must not interrupt typing in a filter box")
	}
}

func TestTheShellKeysCanBeReplaced(t *testing.T) {
	km, err := keymap.Default().With(keymap.Overrides{"shell": {"toggle_sidebar": "ctrl+t", "close_tab": "ctrl+q"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, m: New(Options{Keymap: km, PageSize: 100})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.press('b', tea.ModCtrl)
	if !h.m.Shell().Visible() {
		t.Error("the old toggle no longer works")
	}
	h.press('t', tea.ModCtrl)
	if h.m.Shell().Visible() {
		t.Error("the configured one does")
	}
}

func TestTheTableFilterFromTheShell(t *testing.T) {
	h := multi(t, 120, 40, files(t)...) // people.csv: ann, bob, cy
	h.key("/")
	if !h.m.Bench().Editing() {
		t.Fatal("/ opens the table's filter box when the bench has the focus")
	}
	// The shell's keys and q are text now.
	for _, k := range []string{"q", "?", "]", "b", "["} {
		h.key(k)
	}
	h.press('b', tea.ModCtrl)
	if h.quit || h.m.HelpOpen() || !h.m.Shell().Visible() {
		t.Fatal("nothing escapes the box but esc and enter")
	}
	if got := h.m.Bench().Tab().FilterText(); got != "q?]b[" {
		t.Errorf("typed %q", got)
	}
	h.key("esc")
	h.key("/")
	h.typeText("bo")
	h.wantText("bob")
	h.wantNoText("ann")
	h.key("esc")
	h.wantText("ann")
	// From the sidebar, / is the sidebar's filter, not the table's.
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("/")
	if h.m.Bench().Editing() || !h.m.Tree().Editing() {
		t.Error("each pane has its own filter")
	}
	h.press('c', tea.ModCtrl)
	if h.quit {
		t.Error("ctrl+c does not quit")
	}
}

func TestCtrlCIsEscapeAndNeverQuits(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press('c', tea.ModCtrl)
	h.press('z', tea.ModCtrl)
	if h.quit {
		t.Fatal("neither ctrl+c nor ctrl+z quits")
	}
	// In the table's filter box it clears the filter, like esc.
	h.key("/")
	h.typeText("ab")
	h.press('c', tea.ModCtrl)
	if h.m.Bench().Editing() || h.m.Bench().Tab().FilterText() != "" {
		t.Error("ctrl+c in the filter box clears it and leaves, like esc")
	}
	// A standing filter, then a selection: each ctrl+c undoes one thing.
	h.key("/")
	h.typeText("bo")
	h.key("enter")
	h.key("V")
	h.press('c', tea.ModCtrl)
	tab := h.m.Bench().Tab()
	if tab.Table().Selecting() || tab.FilterText() != "bo" {
		t.Error("the first ctrl+c ends the selection and keeps the filter")
	}
	h.press('c', tea.ModCtrl)
	if tab.FilterText() != "" {
		t.Error("the second clears the filter")
	}
	h.key("?")
	h.press('c', tea.ModCtrl)
	if h.m.HelpOpen() || h.quit {
		t.Error("it closes the help box")
	}
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q quits")
	}
}

func TestCtrlBracketIsEscape(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	// In the table: it clears a selection, then a filter.
	h.key("V")
	h.press('[', tea.ModCtrl)
	if h.m.Bench().Tab().Table().Selecting() {
		t.Error("ctrl+[ ends a selection like esc")
	}
	h.key("/")
	h.typeText("bo")
	h.press('[', tea.ModCtrl)
	if h.m.Bench().Editing() || h.m.Bench().Tab().FilterText() != "" {
		t.Error("ctrl+[ in the filter box clears it like esc")
	}
	// In the help box and the form.
	h.key("?")
	h.press('[', tea.ModCtrl)
	if h.m.HelpOpen() {
		t.Error("ctrl+[ closes the help box")
	}
	h.press('n', tea.ModCtrl)
	h.press('[', tea.ModCtrl)
	if h.m.FormOpen() {
		t.Error("ctrl+[ closes the form")
	}
	// ctrl+c is the same key as far as every pane can tell.
	h.key("?")
	h.press('c', tea.ModCtrl)
	if h.m.HelpOpen() {
		t.Error("ctrl+c closes the help box")
	}
	// It is not the `[` of the previous-tab chord.
	h2 := threeTabs(t)
	h2.press('[', tea.ModCtrl)
	h2.key("b")
	if h2.m.Bench().ActiveIndex() != 2 {
		t.Error("ctrl+[ then b is not [b")
	}
}

func TestTheAddFormKeepsItsContentsForTheSession(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press('n', tea.ModCtrl)
	h.typeText("/some/where.csv")
	h.deliver(tea.KeyPressMsg{Code: tea.KeyTab})   // on to the format row
	h.deliver(tea.KeyPressMsg{Code: tea.KeyRight}) // and choose csv
	if h.m.Form().Format() != "csv" {
		t.Fatalf("format %q", h.m.Form().Format())
	}
	// ctrl+n puts it away...
	h.press('n', tea.ModCtrl)
	if h.m.FormOpen() {
		t.Fatal("the same key that opened it closes it")
	}
	// ...and brings it back as it was.
	h.press('n', tea.ModCtrl)
	if !h.m.FormOpen() || h.m.Form().Path() != "/some/where.csv" || h.m.Form().Format() != "csv" {
		t.Fatalf("restored: open=%v path=%q format=%q", h.m.FormOpen(), h.m.Form().Path(), h.m.Form().Format())
	}
	// The same through esc and through a click outside.
	h.key("esc")
	h.press('n', tea.ModCtrl)
	if h.m.Form().Path() != "/some/where.csv" {
		t.Error("esc keeps the draft")
	}
	h.click(1, 38)
	if h.m.FormOpen() {
		t.Fatal("a click outside closes it")
	}
	h.press('n', tea.ModCtrl)
	if h.m.Form().Path() != "/some/where.csv" {
		t.Error("a click outside keeps the draft")
	}
	// And through the + button in the Connections view.
	h.key("esc")
	h.toConnections()
	h.clickPlus()
	if h.m.Form().Path() != "/some/where.csv" {
		t.Error("+ reopens the same draft")
	}
	// The Cancel button throws it away.
	h.formButton("Cancel")
	h.press('n', tea.ModCtrl)
	if h.m.Form().Path() != "" || h.m.Form().Format() != "" {
		t.Errorf("after Cancel the form starts empty: %q", h.m.Form().Path())
	}
	// Saving uses the draft up too.
	h.typeText(newFile(t, "kept.csv", "id\n1\n"))
	h.key("enter")
	if h.m.FormOpen() {
		t.Fatalf("saved: %q", h.m.Form().Err())
	}
	h.press('n', tea.ModCtrl)
	if h.m.Form().Path() != "" {
		t.Error("a saved draft is gone: the next form is empty")
	}
}

func TestAnEditFormIsNotAKeptDraft(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n")
	h := multi(t, 120, 40, newSaved(a))
	h.toConnections()
	h.clickListRow(0)
	if h.m.Form().Adding() {
		t.Fatal("an edit form")
	}
	h.typeText("xyz")
	h.press('n', tea.ModCtrl) // ctrl+n closes whatever form is open
	if h.m.FormOpen() {
		t.Fatal("closed")
	}
	h.press('n', tea.ModCtrl)
	if !h.m.Form().Adding() || h.m.Form().Path() != "" {
		t.Error("ctrl+n opens the add form, never a leftover edit form")
	}
}

// ---- the JSON viewer from the shell ----

func jsonRows(t *testing.T) []connection.Connection {
	t.Helper()
	p := newFile(t, "rows.json", `[{"id":1,"name":"ann","tags":["a","b"],"meta":{"k":1}},{"id":2,"name":"bob","tags":[],"meta":{"k":2}}]`)
	return []connection.Connection{connection.File(p, "")}
}

func TestCtrlOShowsAndHidesTheViewerBesideTheTable(t *testing.T) {
	h := multi(t, 140, 30, jsonRows(t)...)
	h.wantNoText("Row 1")
	h.press('o', tea.ModCtrl)
	h.wantText("Row 1")
	h.wantText(`"name": "ann"`)
	if !h.m.Bench().ViewerOpen() || !h.m.Bench().ViewerFocused() || h.m.Focus() != FocusBench {
		t.Error("opening it puts the keyboard straight into the viewer")
	}
	h.key("esc") // back to the table, which the viewer follows
	h.key("j")
	h.wantText("Row 2")
	h.press('o', tea.ModCtrl)
	h.wantNoText("Row 2")
	// From the sidebar it brings the focus to the bench, since that is where it acts.
	h.press(tea.KeyLeft, tea.ModAlt)
	h.press('o', tea.ModCtrl)
	if h.m.Focus() != FocusBench || !h.m.Bench().ViewerOpen() {
		t.Error("ctrl+o from the sidebar opens it and goes to the bench")
	}
}

func TestAltArrowsHopSidebarTableViewerAndBack(t *testing.T) {
	h := multi(t, 140, 30, jsonRows(t)...)
	h.press(tea.KeyRight, tea.ModAlt)
	if h.m.Bench().ViewerFocused() || h.m.Bench().ViewerOpen() {
		t.Fatal("alt+right from the table never opens the viewer")
	}
	h.press('o', tea.ModCtrl)
	if !h.m.Bench().ViewerFocused() {
		t.Fatal("ctrl+o opens and enters it")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if !h.m.Bench().ViewerFocused() {
		t.Error("nothing is further right: it stays")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Bench().ViewerFocused() || h.m.Focus() != FocusBench {
		t.Error("alt+left from the viewer is the table")
	}
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Focus() != FocusSidebar {
		t.Error("and once more is the sidebar")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if h.m.Focus() != FocusBench || h.m.Bench().ViewerFocused() {
		t.Error("alt+right from the sidebar is the table, not the viewer")
	}
}

func TestViewerKeysFoldAndEscReturnsToTheTable(t *testing.T) {
	h := multi(t, 140, 30, jsonRows(t)...)
	h.press('o', tea.ModCtrl)
	v := h.m.Bench().Tab().Viewer()
	full := v.Tree().Visible()
	for _, k := range []string{"j", "j", "j"} { // root -> id -> name -> tags
		h.key(k)
	}
	h.deliver(tea.KeyPressMsg{Code: tea.KeyLeft}) // fold tags
	if h.m.Bench().Tab().Viewer().Tree().Visible() >= full {
		t.Error("left folds the container under the cursor")
	}
	h.deliver(tea.KeyPressMsg{Code: tea.KeyRight})
	if h.m.Bench().Tab().Viewer().Tree().Visible() != full {
		t.Error("right unfolds it")
	}
	h.key("g") // the root
	h.deliver(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	h.wantText("▸")
	h.deliver(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	h.wantNoText("▸")
	// Table-only letters are the viewer's now.
	row := h.m.Bench().Tab().Table().SelectedRowIndex()
	h.key("j")
	if h.m.Bench().Tab().Table().SelectedRowIndex() != row {
		t.Error("j moved the viewer, not the table")
	}
	h.key("esc")
	if h.m.Bench().ViewerFocused() || !h.m.Bench().ViewerOpen() {
		t.Error("esc returns to the table and leaves the viewer open")
	}
	h.key("j")
	h.wantText("Row 2")
	// ctrl+[ and ctrl+c are escape as everywhere.
	h.press(tea.KeyRight, tea.ModAlt)
	h.press('[', tea.ModCtrl)
	if h.m.Bench().ViewerFocused() {
		t.Error("ctrl+[ leaves the viewer")
	}
	// q belongs to the pane that has the keyboard: in the viewer it closes the viewer,
	// and only then does it quit.
	h.press(tea.KeyRight, tea.ModAlt)
	h.key("q")
	if h.quit || h.m.Bench().ViewerOpen() {
		t.Errorf("q closes the viewer without quitting (quit=%v open=%v)", h.quit, h.m.Bench().ViewerOpen())
	}
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q quits from the table")
	}
}

func TestTheFooterButtonAndTheHelpBoxMentionTheViewer(t *testing.T) {
	h := multi(t, 160, 40, jsonRows(t)...)
	x, y := h.find("{ }")
	h.click(x+1, y)
	h.wantText("Row 1")
	h.key("?")
	for _, s := range []string{"ctrl+o", "JSON viewer", "shift+←"} {
		h.wantText(s)
	}
}

func TestTheViewerSurvivesTabSwitchingAndSidebarToggling(t *testing.T) {
	a := newFile(t, "a.json", `[{"k":"alpha"}]`)
	b := newFile(t, "b.json", `[{"k":"beta"}]`)
	h := multi(t, 150, 30, connection.File(a, ""), connection.File(b, ""))
	h.clickTreeRow(1) // b.json
	h.press('o', tea.ModCtrl)
	h.wantText(`"k": "beta"`)
	h.key("]")
	h.key("b") // to a.json: its viewer is closed
	h.wantNoText(`"k": "alpha"`)
	h.key("]")
	h.key("b")
	h.wantText(`"k": "beta"`) // b's viewer is as it was left
	h.press('b', tea.ModCtrl) // collapse the sidebar: the bench widens, the viewer follows
	h.wantText(`"k": "beta"`)
	for _, l := range h.screen() {
		if len([]rune(l)) > 150 {
			t.Fatalf("line wider than the terminal: %q", l)
		}
	}
}

func TestOpeningTheViewerFromTheFooterButtonAlsoFocusesIt(t *testing.T) {
	h := multi(t, 160, 40, jsonRows(t)...)
	x, y := h.find("{ }")
	h.click(x+1, y)
	if !h.m.Bench().ViewerFocused() {
		t.Error("the { } button opens the viewer and gives it the keyboard, like ctrl+o")
	}
	h.click(x+1, y) // and the same button closes it again
	if h.m.Bench().ViewerOpen() || h.m.Bench().ViewerFocused() {
		t.Error("closed, and the table has the keyboard back")
	}
	h.key("j")
	h.wantNoText("Row 2")
	h.press('o', tea.ModCtrl)
	h.press('o', tea.ModCtrl) // ctrl+o toggles: a second press closes
	if h.m.Bench().ViewerOpen() {
		t.Error("ctrl+o closes it again")
	}
}

func TestFoldingFromTheClosingBracketThroughTheShell(t *testing.T) {
	h := multi(t, 140, 30, jsonRows(t)...)
	h.press('o', tea.ModCtrl) // the viewer has the keyboard at once
	h.key("G")                // the root's closing bracket
	h.wantText("}")
	h.deliver(tea.KeyPressMsg{Code: tea.KeyLeft}) // folds the whole row from its closing bracket
	if got := h.m.Bench().Tab().Viewer().Tree().Visible(); got != 1 {
		t.Errorf("the row is folded to its root line: %d lines showing", got)
	}
	h.deliver(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := h.m.Bench().Tab().Viewer().Tree().Visible(); got <= 1 {
		t.Error("and right on the folded root opens it again")
	}
}

func TestSearchingTheViewerFromTheShell(t *testing.T) {
	h := multi(t, 150, 30, jsonRows(t)...)
	h.press('o', tea.ModCtrl) // the viewer has the keyboard
	h.key("/")
	if !h.m.Bench().Editing() {
		t.Fatal("/ in the viewer opens its search box")
	}
	// q, ?, the chord keys and ctrl+b are text now.
	for _, k := range []string{"q", "?", "]", "b"} {
		h.key(k)
	}
	if h.quit || h.m.HelpOpen() {
		t.Fatal("nothing but esc and enter escape the box")
	}
	if got := h.m.Bench().Tab().Viewer().Query(); got != "q?]b" {
		t.Errorf("typed %q", got)
	}
	h.key("esc") // cancels the search
	h.key("/")
	h.typeText("bob") // there is no "bob" in row 1
	h.wantText("no match")
	h.key("esc")
	h.key("esc") // the viewer's esc: back to the table
	if h.m.Bench().ViewerFocused() {
		t.Error("esc leaves the viewer once there is no search to clear")
	}
	// The search follows the table to the row that has a match.
	h.press('o', tea.ModCtrl)
	h.press('o', tea.ModCtrl) // closes
	h.press('o', tea.ModCtrl) // opens again, focused
	h.key("/")
	h.typeText("bob")
	h.key("enter")
	h.key("esc") // clear the search for the next steps
}

func TestYankingFromTheViewerThroughTheShell(t *testing.T) {
	h := multi(t, 150, 30, jsonRows(t)...)
	h.press('o', tea.ModCtrl)
	h.key("j")
	h.key("j") // id, then name
	h.key("y")
	h.wantText("copy:  y value")
	var clip string
	queue := []tea.Cmd{h.deliverCmd(tea.KeyPressMsg{Code: 'y', Text: "y"})}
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
	if clip != "ann" {
		t.Errorf("yy on name copies its value, unquoted: %q", clip)
	}
	h.wantText("copied value")
	// The message goes with the next key.
	h.key("j")
	h.wantNoText("copied value")
}

// ---- rebound keys ------------------------------------------------------------------

func withKeys(t *testing.T, o keymap.Overrides, conns ...connection.Connection) *harness {
	t.Helper()
	km, err := keymap.Default().With(o)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, m: New(Options{Connections: conns, PageSize: 100, OpenFirst: true, Keymap: km})}
	h.deliver(tea.WindowSizeMsg{Width: 150, Height: 40})
	h.run(h.m.Init())
	h.expandServers()
	return h
}

func TestReboundTableKeysWorkAndTheOldOnesStop(t *testing.T) {
	h := withKeys(t, keymap.Overrides{"table": {"page_next": ".", "page_prev": ",", "down": []any{"down", "s"}, "sort": "x"}},
		connection.Generated(1000, 0, 0))
	h.wantText("rows 1–100 of 1,000")
	h.key("n")
	h.wantText("rows 1–100 of 1,000") // n is no longer next page
	h.key(".")
	h.wantText("rows 101–200 of 1,000")
	h.key(",")
	h.wantText("rows 1–100 of 1,000")
	row := h.m.Bench().Tab().Table().SelectedRowIndex()
	h.key("s")
	if h.m.Bench().Tab().Table().SelectedRowIndex() != row+1 {
		t.Error("s now moves down (and no longer sorts)")
	}
	h.key("j")
	if h.m.Bench().Tab().Table().SelectedRowIndex() != row+1 {
		t.Error("j was replaced by the list: down and s only")
	}
}

func TestReboundViewerAndTabKeys(t *testing.T) {
	h := withKeys(t, keymap.Overrides{
		"viewer": {"fold": "w", "unfold": "x", "search": "f", "yank": "c", "yank_value": "v"},
		"shell":  {"next_tab": "alt+n alt+m", "toggle_viewer": "ctrl+g", "quit": "Q"},
	}, jsonRows(t)...)
	h.press('g', tea.ModCtrl)
	if !h.m.Bench().ViewerFocused() {
		t.Fatal("the new toggle opens the viewer")
	}
	full := h.m.Bench().Tab().Viewer().Tree().Visible()
	h.key("j")
	h.key("j")
	h.key("j") // tags
	h.key("w")
	if h.m.Bench().Tab().Viewer().Tree().Visible() >= full {
		t.Error("w folds")
	}
	h.key("x")
	if h.m.Bench().Tab().Viewer().Tree().Visible() != full {
		t.Error("x unfolds")
	}
	h.key("h") // the old fold key does nothing now (it is not the parent hop either)
	if h.m.Bench().Tab().Viewer().Tree().Visible() != full {
		t.Error("h is no longer bound")
	}
	h.key("f")
	if !h.m.Bench().Editing() {
		t.Error("f opens the search")
	}
	h.key("esc") // cancels the search, and the viewer keeps the keyboard
	h.key("c")
	h.wantText("copy:")
	h.key("esc")
	// The old toggle and quit keys are dead; the new quit works, and q is just a key.
	h.key("q")
	if h.quit {
		t.Error("q no longer quits")
	}
	h.key("Q") // the viewer has the keyboard: it closes
	if h.quit || h.m.Bench().ViewerOpen() {
		t.Error("Q closes the viewer first")
	}
	h.key("Q")
	h.key("Q") // the first only asks; the second quits
	if !h.quit {
		t.Error("Q quits")
	}
}

func TestReboundSidebarAndConnectionsKeys(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n")
	h := withKeys(t, keymap.Overrides{"sidebar": {"down": "n", "open": "o"}, "connections": {"edit": "e"}}, newSaved(a))
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("n") // the saved connection's row, then its object
	h.key("o")
	if h.openTitle() == "" {
		t.Error("o opens the object under the cursor")
	}
	h.toConnections()
	h.press(tea.KeyLeft, tea.ModAlt)
	h.key("enter")
	if h.m.FormOpen() {
		t.Error("enter no longer edits")
	}
	h.key("e")
	if !h.m.FormOpen() {
		t.Error("e edits")
	}
}

func TestTheHelpBoxShowsTheKeysInForce(t *testing.T) {
	h := withKeys(t, keymap.Overrides{
		"table": {"page_next": ".", "page_prev": ","},
		"shell": {"help": "F1", "close_tab": "alt+q", "next_tab": "alt+n alt+m", "prev_tab": "alt+b alt+n"},
	}, connection.Generated(500, 0, 0))
	h.key("?") // the old help key is gone
	if h.m.HelpOpen() {
		t.Fatal("? no longer opens the help")
	}
	h.deliver(tea.KeyPressMsg{Code: tea.KeyF1})
	if !h.m.HelpOpen() {
		t.Fatal("F1 does")
	}
	for _, want := range []string{".  ,", "alt+q", "alt+n alt+m", "alt+b alt+n"} {
		h.wantText(want)
	}
	h.wantNoText("] b")
	h.wantNoText("n  p")
	h.key("esc")
}

func TestAnUnboundActionIsInertAndSaysSoInTheHelp(t *testing.T) {
	h := withKeys(t, keymap.Overrides{"table": {"retry": []any{}, "filter": []any{}}}, files(t)...)
	h.key("r")
	h.key("/")
	if h.m.Bench().Editing() {
		t.Error("an unbound filter key opens nothing")
	}
	h.key("?")
	h.wantText("(unbound)")
}

func TestKeysThatStayTheSameForEveryRebinding(t *testing.T) {
	// esc, ctrl+[ and ctrl+c are never rebindable, so they work whatever the settings say.
	h := withKeys(t, keymap.Overrides{"table": {"up": "w"}}, files(t)...)
	h.key("V")
	h.press('c', tea.ModCtrl)
	if h.m.Bench().Tab().Table().Selecting() {
		t.Error("ctrl+c is esc")
	}
	h.key("?")
	h.press('[', tea.ModCtrl)
	if h.m.HelpOpen() {
		t.Error("ctrl+[ closes the help")
	}
}

func TestStartupFocusIsTheSidebarUnlessAFileOpensItself(t *testing.T) {
	if h := multi(t, 120, 40, server(t, "prod", "books")); h.m.Focus() != FocusSidebar {
		t.Error("with only a server, the sidebar has the keyboard from the start")
	}
	if h := multi(t, 120, 40, files(t)...); h.m.Focus() != FocusBench {
		t.Error("`tql file` shows the file and the keyboard is on it")
	}
}

func TestCtrlPageUpAndDownCycleTheSidebarViews(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	if h.m.rail.Current != rail.Tables {
		t.Fatal("starts on Tables")
	}
	h.press(tea.KeyPgUp, tea.ModCtrl)
	if h.m.rail.Current != rail.Connections || h.m.Focus() != FocusSidebar {
		t.Errorf("ctrl+pgup: %v focus %v", h.m.rail.Current, h.m.Focus())
	}
	h.press(tea.KeyPgUp, tea.ModCtrl)
	if h.m.rail.Current != rail.Tables {
		t.Error("it wraps")
	}
	h.press(tea.KeyPgDown, tea.ModCtrl)
	if h.m.rail.Current != rail.Connections {
		t.Error("ctrl+pgdown moves the other way")
	}
	// A collapsed sidebar is revealed, and the sidebar toggle is not one of the stops.
	h.press('b', tea.ModCtrl)
	h.press(tea.KeyPgDown, tea.ModCtrl)
	if !h.m.Shell().Visible() || h.m.rail.Current != rail.Tables {
		t.Error("revealed, on the next view")
	}
	// From the bench too.
	h.m.setFocus(FocusBench)
	h.press(tea.KeyPgDown, tea.ModCtrl)
	if h.m.Focus() != FocusSidebar {
		t.Error("it works from any pane")
	}
}

func TestAltEqualsAndMinusResizeTheFocusedPane(t *testing.T) {
	h := multi(t, 160, 40, jsonRows(t)...)
	w0 := h.m.Shell().SidebarWidth()
	h.press(tea.KeyLeft, tea.ModAlt) // the sidebar has the keyboard
	h.press('=', tea.ModAlt)
	if got := h.m.Shell().SidebarWidth(); got != w0+2 {
		t.Errorf("alt+= widens the focused sidebar: %d -> %d", w0, got)
	}
	h.press('-', tea.ModAlt)
	h.press('-', tea.ModAlt)
	if got := h.m.Shell().SidebarWidth(); got != w0-2 {
		t.Errorf("alt+- narrows it: %d", got)
	}
	h.press('0', tea.ModAlt)
	if got := h.m.Shell().SidebarWidth(); got != w0 {
		t.Errorf("alt+0 resets: %d, want %d", got, w0)
	}
	// From the table, growing means the sidebar gives way.
	h.press(tea.KeyRight, tea.ModAlt)
	h.press('=', tea.ModAlt)
	if got := h.m.Shell().SidebarWidth(); got != w0-2 {
		t.Errorf("the table growing narrows the sidebar: %d", got)
	}
	h.press('0', tea.ModAlt)

	// With the viewer open the divider next to the table is the one that moves.
	h.press('o', tea.ModCtrl)
	if !h.m.Bench().ViewerFocused() {
		t.Fatal("the viewer is open and focused")
	}
	vw := h.tab().ViewerRect().Dx()
	h.press('=', tea.ModAlt)
	if got := h.tab().ViewerRect().Dx(); got != vw+2 {
		t.Errorf("alt+= in the viewer widens it: %d -> %d", vw, got)
	}
	h.press(tea.KeyLeft, tea.ModAlt) // back to the table
	h.press('=', tea.ModAlt)
	if got := h.tab().ViewerRect().Dx(); got != vw {
		t.Errorf("growing the table narrows the viewer: %d, want %d", got, vw)
	}
	if got := h.m.Shell().SidebarWidth(); got != w0 {
		t.Errorf("the sidebar is left alone: %d", got)
	}
	h.press('-', tea.ModAlt)
	h.press('0', tea.ModAlt)
	if got := h.tab().ViewerRect().Dx(); got == vw+2 || got == vw-2 {
		t.Errorf("alt+0 resets the viewer: %d", got)
	}
}

func TestDollarAndPipeJumpToTheLastAndFirstColumn(t *testing.T) {
	h := start(t, fake.New(1000), 120, 40)
	h.key("j")
	pos := func() table.Pos { p, _ := h.tab().Table().Active(); return p }
	row := pos().Row
	h.key("$")
	last := pos()
	if last.Row != row || last.Col < 4 {
		t.Errorf("$ goes to the last column of the same row: %+v", last)
	}
	h.key("|")
	if a := pos(); a.Row != row || a.Col != 0 {
		t.Errorf("| goes to the first column of the same row: %+v", a)
	}
	// In a selection they extend it, like any other motion.
	h.key("v")
	h.key("$")
	_, cols, ok := h.tab().Table().Selection()
	if !ok || cols[0] != 0 || cols[1] != last.Col {
		t.Errorf("v then $ selects to the end of the row: %v", cols)
	}
}

func TestAlsoMotionsWorkHoweverTheTerminalReportsShiftedKeys(t *testing.T) {
	// Some terminals send "shift+4" with no text rather than "$".
	reports := map[string]tea.KeyPressMsg{
		"$ typed":           {Code: '$', Text: "$"},
		"$ as shift+4":      {Code: '4', ShiftedCode: '$', Mod: tea.ModShift},
		"A typed":           {Code: 'A', Text: "A"},
		"A as shift+a":      {Code: 'a', ShiftedCode: 'A', Mod: tea.ModShift},
		"| as shift+bslash": {Code: '\\', ShiftedCode: '|', Mod: tea.ModShift},
	}
	pos := func(h *harness) table.Pos { p, _ := h.tab().Table().Active(); return p }
	for name, ev := range reports {
		h := start(t, fake.New(1000), 120, 40)
		h.key("j")
		row := pos(h).Row
		h.deliver(ev)
		got := pos(h)
		toEnd := ev.ShiftedCode == '$' || ev.ShiftedCode == 'A' || ev.Code == '$' || ev.Code == 'A' || ev.Code == '4' || ev.Code == 'a'
		switch {
		case toEnd && (got.Row != row || got.Col < 4):
			t.Errorf("%s: should jump to the last column of the same row: %+v", name, got)
		case !toEnd:
			h.key("$")
			h.deliver(ev)
			if got = pos(h); got.Row != row || got.Col != 0 {
				t.Errorf("%s: should jump to the first column of the same row: %+v", name, got)
			}
		}
	}
	// In a selection A extends it to the end of the row, as $ does.
	h := start(t, fake.New(1000), 120, 40)
	h.key("v")
	h.key("A")
	if _, cols, ok := h.tab().Table().Selection(); !ok || cols[0] != 0 || cols[1] < 4 {
		t.Errorf("v then A: %v %v", cols, ok)
	}
	// And the structure grid has them too.
	g := start(t, fake.New(1000), 120, 40)
	g.press('e', tea.ModCtrl)
	g.key("$")
	g.key("|")
}
