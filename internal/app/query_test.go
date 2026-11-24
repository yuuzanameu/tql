package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"tql/internal/connection"
	"tql/internal/source"
	"tql/internal/source/fake"
)

// queryConn is a saved connection that can run text, with the answers a test sets.
type queryConn struct {
	connection.Connection
	runs []string
	do   func(text string) (source.QueryResult, error)
}

func (q *queryConn) RunQuery(_ context.Context, text string) (source.QueryResult, error) {
	q.runs = append(q.runs, text)
	return q.do(text)
}

func newQueryConn(name string) *queryConn {
	return &queryConn{
		Connection: connection.FromSource(name, "stub", -1, fake.New(5)),
		do: func(string) (source.QueryResult, error) {
			return source.QueryResult{
				Columns: []source.Column{{Name: "id", Label: "int4", Kind: source.KindNumber}, {Name: "who", Kind: source.KindText}},
				Rows: [][]source.Value{
					{{Text: "1"}, {Text: "ann"}}, {{Text: "2"}, {Text: "bob"}}, {{Text: "3"}, {Null: true}},
				},
				Tag: "SELECT 3", Elapsed: 12 * time.Millisecond,
			}, nil
		},
	}
}

func typeInto(h *harness, s string) {
	for _, r := range s {
		h.deliver(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func ctrlEnter(h *harness) { h.deliver(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}) }

// openQuery focuses the sidebar and presses ctrl+t.
func openQuery(t *testing.T, h *harness) {
	t.Helper()
	h.hover(sidebarPoint(h))
	h.press('t', tea.ModCtrl)
	if !h.tab().IsQuery() {
		t.Fatal("ctrl+t opens a query tab")
	}
}

func TestCtrlTOpensAQueryEditorWithTheCommandListBelow(t *testing.T) {
	q := newQueryConn("prod")
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	if h.m.Focus() != FocusBench || !h.m.Bench().EditorFocused() {
		t.Error("the editor has the keyboard")
	}
	if title := h.openTitle(); title != "query · prod" {
		t.Errorf("the tab says which connection it queries: %q", title)
	}
	for _, want := range []string{"Run query", "ctrl+enter", "New query tab", "ctrl+t", "Close tab", "alt+w"} {
		h.wantText(want)
	}
	h.wantNoText("Save") // only the three commands that exist
	h.wantNoText("alt+enter")
	if len(h.m.Bench().Tabs()) != 1 {
		t.Errorf("tabs: %d", len(h.m.Bench().Tabs()))
	}
}

func TestEverythingTypedGoesToTheEditorEvenQAndQuestionMarks(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select q? from t; ]b [b")
	if h.quit || h.m.HelpOpen() {
		t.Fatal("letters are text in the editor: q does not ask to quit and ? does not open help")
	}
	if got := h.tab().Text(); got != "select q? from t; ]b [b" {
		t.Errorf("the editor holds %q", got)
	}
	if len(h.m.Bench().Tabs()) != 1 {
		t.Error("the ]b chord was typed, not run")
	}
	typeInto(h, " ") // (enter would confirm the completion popup that "b" opens)
	h.key("enter")
	typeInto(h, "second line")
	if got := h.tab().Text(); !strings.Contains(got, "\nsecond line") {
		t.Errorf("enter is a newline, not a run: %q", got)
	}
	// Pasted text lands in the editor too.
	h.deliver(tea.PasteMsg{Content: "PASTED"})
	if !strings.Contains(h.tab().Text(), "PASTED") {
		t.Errorf("paste: %q", h.tab().Text())
	}
}

func TestCtrlEnterRunsTheQueryAndShowsATableBelow(t *testing.T) {
	q := newQueryConn("prod")
	for name, run := range map[string]func(*harness){"ctrl+enter": ctrlEnter} {
		q.runs = nil
		h := multi(t, 140, 36, q)
		openQuery(t, h)
		typeInto(h, "select id, who from t")
		run(h)
		if len(q.runs) != 1 || q.runs[0] != "select id, who from t" {
			t.Fatalf("%s: ran %v", name, q.runs)
		}
		for _, want := range []string{"id", "who", "ann", "bob", "(NULL)", "3 rows", "12 ms"} {
			h.wantText(want)
		}
		h.wantNoText("Run query") // the command list gives way to the results
		h.wantText("select id, who from t")
		if !h.m.Bench().EditorFocused() {
			t.Errorf("%s: the keyboard stays in the editor", name)
		}
	}
}

func TestResultsAreAnOrdinaryTableHopWithAltArrowsAndFollowThePointer(t *testing.T) {
	q := newQueryConn("prod")
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	h.press(tea.KeyDown, tea.ModAlt)
	if h.m.Bench().EditorFocused() {
		t.Fatal("alt+down goes to the results")
	}
	h.key("j")
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("the results take table keys")
	}
	h.key("q") // not in the editor now: the shell's quit question
	h.wantText("press q again to quit")
	h.key("esc")
	h.press(tea.KeyUp, tea.ModAlt)
	if !h.m.Bench().EditorFocused() {
		t.Fatal("alt+up goes back to the editor")
	}
	// The pointer moves the keyboard between them.
	r := h.tab().TableRect()
	h.hover(r.Min.X+4, r.Min.Y+2)
	if h.m.Bench().EditorFocused() {
		t.Error("pointer over the results: the results")
	}
	h.hover(r.Min.X+4, r.Min.Y-5)
	if !h.m.Bench().EditorFocused() {
		t.Error("pointer over the editor: the editor")
	}
	// A click does too.
	h.click(r.Min.X+4, r.Min.Y+3)
	if h.m.Bench().EditorFocused() {
		t.Error("a click in the results")
	}
}

func TestAnErrorIsShownWhereTheResultsWouldBeAndInTheFooter(t *testing.T) {
	q := newQueryConn("prod")
	q.do = func(string) (source.QueryResult, error) {
		return source.QueryResult{}, errors.New(`ERROR: syntax error at or near "selec" (at character 1)`)
	}
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	typeInto(h, "selec 1")
	ctrlEnter(h)
	if strings.Count(h.text(), `syntax error at or near "selec"`) < 2 {
		t.Errorf("in the results area and the footer:\n%s", h.text())
	}
}

func TestAStatementWithNoRowsShowsItsTag(t *testing.T) {
	q := newQueryConn("prod")
	q.do = func(string) (source.QueryResult, error) {
		return source.QueryResult{Tag: "DROP TABLE", Elapsed: 3 * time.Millisecond}, nil
	}
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	typeInto(h, "drop table t")
	ctrlEnter(h)
	if strings.Count(h.text(), "DROP TABLE") < 2 {
		t.Errorf("the tag in the results area and the footer:\n%s", h.text())
	}
}

func TestACutResultSaysSoAndOffersNoSort(t *testing.T) {
	q := newQueryConn("prod")
	inner := q.do
	q.do = func(s string) (source.QueryResult, error) {
		r, _ := inner(s)
		r.Truncated = true
		return r, nil
	}
	h := multi(t, 160, 36, q)
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	h.wantText("only the first 3 rows are kept")
	if h.tab().Table().MaxSortKeys() != 0 {
		t.Error("sorting the part that was kept would not be sorting the result")
	}
}

func TestNothingTypedMeansNothingRunsAndAnEmptyRunDoesNotCrash(t *testing.T) {
	q := newQueryConn("prod")
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	ctrlEnter(h)
	if len(q.runs) != 0 {
		t.Errorf("an empty editor runs nothing: %v", q.runs)
	}
	h.wantText("nothing to run")
}

func TestCtrlTChoosesTheConnectionFromContext(t *testing.T) {
	a, b := newQueryConn("alpha"), newQueryConn("beta")
	h := multi(t, 140, 36, a, b)
	// Sidebar focused, cursor on the second connection's row.
	h.hover(sidebarPoint(h))
	h.key("G") // last row: beta's table
	h.press('t', tea.ModCtrl)
	if got := h.openTitle(); got != "query · beta" {
		t.Fatalf("the connection under the cursor: %q", got)
	}
	// From a query tab, ctrl+t makes another on the same connection, even from the editor.
	h.press('t', tea.ModCtrl)
	if tabs := h.m.Bench().Tabs(); len(tabs) != 2 || tabs[1].Title() != "query · beta" {
		t.Errorf("a second query for the same connection: %d tabs", len(tabs))
	}
	// From the sidebar again, on the first connection.
	h.hover(sidebarPoint(h))
	h.key("g")
	h.press('t', tea.ModCtrl)
	if got := h.openTitle(); got != "query · alpha" {
		t.Errorf("%q", got)
	}
	// With the bench focused on a data tab, that tab's connection.
	h.hoverBench()
	h.press('w', tea.ModAlt)
	h.press('w', tea.ModAlt)
	h.press('w', tea.ModAlt)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Fatalf("closed %d", len(h.m.Bench().Tabs()))
	}
}

func TestAConnectionWithNoQueryLanguageSaysSoInsteadOfDoingNothing(t *testing.T) {
	h := multi(t, 140, 36, files(t)...)
	h.hover(sidebarPoint(h))
	h.press('t', tea.ModCtrl)
	h.wantText("has no query editor")
	if len(h.m.Bench().Tabs()) > 1 {
		t.Error("no tab is made")
	}
	h.key("j") // the next key takes the message away
	h.wantNoText("has no query editor")

	// The same on a data tab of a connection that cannot query.
	h2 := start(t, fake.New(100), 140, 36)
	h2.hoverBench()
	h2.press('t', tea.ModCtrl)
	h2.wantText("has no query editor")
	for _, tab := range h2.m.Bench().Tabs() {
		if tab.IsQuery() {
			t.Error("no query tab for a source with no query language")
		}
	}
	// And with nothing to go by.
	h3 := multi(t, 140, 36)
	h3.press('t', tea.ModCtrl)
	h3.wantText("no query editor here")
}

func TestShellKeysWithCtrlAndAltStillWorkInsideTheEditor(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select")
	h.press(tea.KeyLeft, tea.ModAlt)
	if h.m.Focus() != FocusSidebar {
		t.Error("alt+left hops to the sidebar")
	}
	h.hoverBench()
	if !h.m.Bench().EditorFocused() {
		t.Fatal("the pointer is back over the editor tab")
	}
	h.press('w', tea.ModAlt)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("alt+w closes the query tab from the editor")
	}
}

func TestCtrlWInTheEditorDeletesAWordAndDoesNotCloseTheTab(t *testing.T) {
	// Many terminals send ctrl+backspace as ctrl+w; in an editor it deletes a word.
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select foo bar")
	h.press('w', tea.ModCtrl)
	if got := h.tab().Text(); got != "select foo " {
		t.Errorf("the last word is deleted: %q", got)
	}
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatal("the tab stays")
	}
	h.deliver(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl})
	if got := h.tab().Text(); got != "select " {
		t.Errorf("ctrl+backspace as the terminal reports it does the same: %q", got)
	}
	// From the results, ctrl+w is the shell's again.
	ctrlEnter(h)
	h.press(tea.KeyDown, tea.ModAlt)
	h.press('w', tea.ModCtrl)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("ctrl+w closes the tab when the results have the keyboard")
	}
}

func TestRemovingAConnectionClosesItsQueryTabs(t *testing.T) {
	a, b := newQueryConn("alpha"), newQueryConn("beta")
	h := multi(t, 140, 36, a, b)
	h.hover(sidebarPoint(h))
	h.key("G")
	h.press('t', tea.ModCtrl)
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatal("one query tab")
	}
	h.m.bench.DropConn(1)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("a query tab belongs to its connection")
	}
}

func TestComingBackFromTheSidebarLandsOnTheEditorEvenIfYouLeftFromTheResults(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	h.press(tea.KeyDown, tea.ModAlt) // to the results
	if h.m.Bench().EditorFocused() {
		t.Fatal("the results have the keyboard")
	}
	h.press(tea.KeyLeft, tea.ModAlt) // to the sidebar
	h.press(tea.KeyRight, tea.ModAlt)
	if h.m.Focus() != FocusBench || !h.m.Bench().EditorFocused() {
		t.Fatalf("back in the bench, in the editor: focus=%v editor=%v", h.m.Focus(), h.m.Bench().EditorFocused())
	}
	typeInto(h, " -- ok")
	if got := h.tab().Text(); got != "select 1 -- ok" {
		t.Errorf("typing works at once: %q", got)
	}
	// A data tab has no editor: alt+right is just the bench, as before.
	d := start(t, fake.New(50), 140, 36)
	d.press(tea.KeyLeft, tea.ModAlt)
	d.press(tea.KeyRight, tea.ModAlt)
	if d.m.Focus() != FocusBench || d.m.Bench().EditorFocused() {
		t.Error("a data tab")
	}
}

func TestTheEditorShowsItsCursorOnlyWhileItHasTheKeyboard(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	if !h.tab().EditorCursor() {
		t.Fatal("the editor has the keyboard: a cursor")
	}
	h.press(tea.KeyLeft, tea.ModAlt) // the sidebar has it
	if h.tab().EditorCursor() {
		t.Error("with the sidebar focused the editor must not look focused")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if !h.tab().EditorCursor() {
		t.Error("and it is back when the keyboard is")
	}
	h.press(tea.KeyDown, tea.ModAlt) // to the results
	if h.tab().EditorCursor() {
		t.Error("no cursor while the results have it")
	}
	h.press(tea.KeyUp, tea.ModAlt)
	if !h.tab().EditorCursor() {
		t.Error("alt+up brings it back")
	}
	h.key("?") // typed, not help
	if h.m.HelpOpen() || !strings.Contains(h.tab().Text(), "?") {
		t.Error("typing still works after all the hops")
	}
}

// ---- Vim-style editing in the query tab ------------------------------------------------------

func esc(h *harness) { h.deliver(tea.KeyPressMsg{Code: tea.KeyEscape}) }

func TestAQueryEditorStartsInInsertModeAndEscGoesToNormalWithTheModeInTheFooter(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	if h.tab().EditorMode() != "INSERT" {
		t.Fatalf("a new query is typed into at once: %s", h.tab().EditorMode())
	}
	h.wantText("INSERT")
	typeInto(h, "select 1")
	esc(h)
	if h.tab().EditorMode() != "NORMAL" {
		t.Fatal("esc leaves Insert mode")
	}
	h.wantText("NORMAL")
	h.wantNoText("INSERT")
	if _, col := h.tab().EditorPos(); col != 7 {
		t.Errorf("the cursor steps back onto the last character: %d", col)
	}
	h.key("i")
	h.wantText("INSERT")
}

func TestNormalModeKeysAreCommandsNotTextAndNotShellKeys(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	h.key("enter")
	typeInto(h, "from t")
	esc(h)
	h.key("q") // not the quit question: Normal mode has no q command, and the key is dropped
	if h.quit || strings.Contains(h.bottomLine(), "press q again") {
		t.Fatal("q in the editor never asks to quit")
	}
	h.key("g")
	h.key("g")
	if row, _ := h.tab().EditorPos(); row != 0 {
		t.Errorf("gg goes to the first line: %d", row)
	}
	h.key("d")
	h.key("d")
	if got := h.tab().Text(); got != "from t" {
		t.Errorf("dd deletes the line: %q", got)
	}
	h.key("u")
	if got := h.tab().Text(); got != "select 1\nfrom t" {
		t.Errorf("u undoes it: %q", got)
	}
	h.press('r', tea.ModCtrl)
	if got := h.tab().Text(); got != "from t" {
		t.Errorf("ctrl+r redoes it: %q", got)
	}
	h.key("?") // not help: the editor has the keyboard
	if h.m.HelpOpen() {
		t.Error("? is not help while editing")
	}
}

func TestCtrlWClosesTheTabInNormalModeAndDeletesAWordInInsertMode(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select foo")
	h.press('w', tea.ModCtrl)
	if got := h.tab().Text(); got != "select " || len(h.m.Bench().Tabs()) != 1 {
		t.Fatalf("Insert mode: ctrl+w deletes a word and the tab stays: %q", got)
	}
	esc(h)
	h.press('w', tea.ModCtrl)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("Normal mode: ctrl+w is the shell's, as in Neovim it is the window command")
	}
}

func TestParagraphKeysAndTheNeovimStyleCtrlArrowsMoveInTheEditor(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "a")
	h.key("enter")
	h.key("enter")
	typeInto(h, "b")
	esc(h)
	h.key("g")
	h.key("g")
	h.press(tea.KeyDown, tea.ModCtrl)
	if row, _ := h.tab().EditorPos(); row != 1 {
		t.Errorf("ctrl+down is }: row %d", row)
	}
	h.press(tea.KeyUp, tea.ModCtrl)
	if row, _ := h.tab().EditorPos(); row != 0 {
		t.Errorf("ctrl+up is {: row %d", row)
	}
}

func TestModeShownOnlyWhileTheEditorHasTheKeyboard(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	h.wantText("INSERT")
	h.press(tea.KeyDown, tea.ModAlt) // to the results
	h.wantNoText("INSERT")
	h.wantNoText("NORMAL")
	h.press(tea.KeyUp, tea.ModAlt)
	h.wantText("INSERT")
	h.press(tea.KeyLeft, tea.ModAlt) // the sidebar
	h.wantNoText("INSERT")
}

func TestClickingInTheEditorPutsTheCursorThere(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	h.key("enter")
	typeInto(h, "from table_name")
	esc(h)
	r := h.tab().EditorRect()
	h.click(r.Min.X+4+7, r.Min.Y) // the 8th character of the first line (the gutter is 4 wide)
	if row, col := h.tab().EditorPos(); row != 0 || col != 7 {
		t.Errorf("%d,%d", row, col)
	}
	h.click(r.Min.X+4+3, r.Min.Y+1)
	if row, col := h.tab().EditorPos(); row != 1 || col != 3 {
		t.Errorf("%d,%d", row, col)
	}
}

func TestTheTerminalCursorIsABarWhileTypingAndABlockOtherwise(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	cur := func() *tea.Cursor { return h.m.View().Cursor }
	c := cur()
	if c == nil || c.Shape != tea.CursorBar {
		t.Fatalf("Insert mode: a bar: %+v", c)
	}
	r := h.tab().EditorRect()
	if c.Y != r.Min.Y || c.X != r.Min.X+4+len("select 1") {
		t.Errorf("right after the text: %d,%d (editor at %v)", c.X, c.Y, r)
	}
	esc(h)
	if c = cur(); c == nil || c.Shape != tea.CursorBlock || c.X != r.Min.X+4+len("select 1")-1 {
		t.Errorf("Normal mode: a block on the last character: %+v", c)
	}
	h.key("?") // Normal mode: not help
	h.key("i")
	h.press(tea.KeyLeft, tea.ModAlt) // the sidebar has the keyboard
	if cur() != nil {
		t.Error("no text cursor while the sidebar has the keyboard")
	}
	h.press(tea.KeyRight, tea.ModAlt)
	if cur() == nil {
		t.Error("and it is back with the editor")
	}
	h.press(tea.KeyDown, tea.ModAlt)
	ctrlEnter(h)
	h.press(tea.KeyDown, tea.ModAlt)
	if cur() != nil {
		t.Error("none while the results have it")
	}
	h.press(tea.KeyUp, tea.ModAlt)
	h.deliver(tea.KeyPressMsg{Code: '?', Text: "?"})
	h.m.modal = true
	if cur() != nil {
		t.Error("none under the help box")
	}
}

// dialectConn is a query connection that names its dialect.
type dialectConn struct {
	*queryConn
	lang string
}

func (d dialectConn) QueryLanguage() string { return d.lang }

func TestTheEditorColoursWhatIsTypedInTheConnectionsDialect(t *testing.T) {
	h := multi(t, 140, 36, dialectConn{newQueryConn("prod"), "postgresql"})
	openQuery(t, h)
	typeInto(h, "select count(*) from t -- how many")
	raw := h.m.View().Content
	for name, code := range map[string]string{
		"keyword":  "38;2;224;108;159",
		"function": "38;2;95;168;211",
		"comment":  "38;2;101;123;131",
	} {
		if !strings.Contains(raw, code) {
			t.Errorf("the %s colour (%s) is missing from the screen", name, code)
		}
	}
	// A connection that says nothing about its dialect is still coloured, as generic SQL.
	h2 := multi(t, 140, 36, newQueryConn("other"))
	openQuery(t, h2)
	typeInto(h2, "select 1")
	if !strings.Contains(h2.m.View().Content, "38;2;224;108;159") {
		t.Error("generic SQL colours keywords too")
	}
}

// ---- resizing and maximizing the editor and the results ------------------------------------------

func TestAltEqualsAndMinusResizeTheFocusedPaneOfAQueryTab(t *testing.T) {
	h := multi(t, 140, 40, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	ed := func() int { return h.tab().EditorRect().Dy() }
	def := ed()
	h.press('=', tea.ModAlt) // the editor has the keyboard: it grows
	if ed() != def+2 {
		t.Errorf("editor %d, want %d", ed(), def+2)
	}
	h.press('-', tea.ModAlt)
	h.press('-', tea.ModAlt)
	if ed() != def-2 {
		t.Errorf("editor %d, want %d", ed(), def-2)
	}
	for i := 0; i < 40; i++ {
		h.press('-', tea.ModAlt)
	}
	if ed() < 3 {
		t.Errorf("the editor keeps three rows: %d", ed())
	}
	h.press('0', tea.ModAlt)
	if ed() != def {
		t.Errorf("alt+0 puts the split back: %d, want %d", ed(), def)
	}
	// With the results focused, growing them takes rows from the editor.
	h.press(tea.KeyDown, tea.ModAlt)
	h.press('=', tea.ModAlt)
	if ed() != def-2 {
		t.Errorf("results grew: editor %d, want %d", ed(), def-2)
	}
	if h.m.Shell().SidebarWidth() != 28 {
		t.Errorf("and the sidebar is not touched: %d", h.m.Shell().SidebarWidth())
	}
}

func TestWithTheViewerOpenTheResultsKeysAreStillTheViewersWidth(t *testing.T) {
	h := multi(t, 160, 40, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	h.press(tea.KeyDown, tea.ModAlt)
	h.press('o', tea.ModCtrl) // the JSON viewer, with the keyboard
	if !h.m.Bench().ViewerOpen() {
		t.Fatal("the viewer is open")
	}
	ed, vw := h.tab().EditorRect().Dy(), h.tab().ViewerRect().Dx()
	h.press('=', tea.ModAlt)
	if h.tab().EditorRect().Dy() != ed || h.tab().ViewerRect().Dx() != vw+2 {
		t.Errorf("the viewer widened (%d -> %d) and the split stayed (%d)", vw, h.tab().ViewerRect().Dx(), h.tab().EditorRect().Dy())
	}
	// From the editor the same keys move the split.
	h.hoverBench()
	h.press(tea.KeyUp, tea.ModAlt)
	h.press('=', tea.ModAlt)
	if h.tab().EditorRect().Dy() != ed+2 {
		t.Errorf("from the editor: %d", h.tab().EditorRect().Dy())
	}
}

func TestAltMGivesTheFocusedPaneMostOfTheTabAndAltMAgainGivesItBack(t *testing.T) {
	h := multi(t, 140, 40, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	ctrlEnter(h)
	share := func(r int) int { return r * 100 / (h.tab().EditorRect().Dy() + h.tab().ResultRows()) }
	def := h.tab().EditorRect().Dy()
	h.press('m', tea.ModAlt)
	if s := share(h.tab().EditorRect().Dy()); s < 80 || s > 90 || h.tab().ResultRows() < 3 {
		t.Errorf("the editor takes %d%% and the results keep %d rows", s, h.tab().ResultRows())
	}
	h.wantText("select 1")
	h.wantText("(NULL)") // the results are still visible, small
	h.press(tea.KeyDown, tea.ModAlt)
	if s := share(h.tab().ResultRows()); s < 80 || s > 90 || h.tab().EditorRect().Dy() < 3 {
		t.Errorf("the results take %d%% once the keyboard is there", s)
	}
	h.press('m', tea.ModAlt)
	if h.tab().EditorRect().Dy() != def {
		t.Errorf("given back: %d, was %d", h.tab().EditorRect().Dy(), def)
	}
	// alt+m in the editor works while typing (it is not a letter).
	h.press(tea.KeyUp, tea.ModAlt)
	typeInto(h, "m")
	h.press('m', tea.ModAlt)
	if h.tab().Text() != "select 1m" {
		t.Errorf("the plain m was typed: %q", h.tab().Text())
	}
}

func TestDraggingTheDividerWithTheMouseInTheApp(t *testing.T) {
	h := multi(t, 140, 40, newQueryConn("prod"))
	openQuery(t, h)
	r := h.tab().EditorRect()
	y := r.Max.Y // the rule is the row under the editor
	h.deliver(tea.MouseClickMsg{X: r.Min.X + 10, Y: y, Button: tea.MouseLeft})
	h.deliver(tea.MouseMotionMsg{X: r.Min.X + 10, Y: y + 6, Button: tea.MouseLeft})
	h.deliver(tea.MouseReleaseMsg{X: r.Min.X + 10, Y: y + 6, Button: tea.MouseLeft})
	if got := h.tab().EditorRect().Dy(); got != r.Dy()+6 {
		t.Errorf("the editor is %d rows, want %d", got, r.Dy()+6)
	}
}

// ---- visual mode, search, dot repeat and text objects in the query tab ----------------------------

func TestSearchInTheQueryEditorHasItsOwnPromptAndNotTheTablesFilter(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select foo from foo_table where foo = 1")
	esc(h)
	h.key("0")
	h.key("/")
	typeInto(h, "foo")
	h.wantText("/foo") // the prompt, in the editor's last row
	if c := h.m.View().Cursor; c == nil || c.Shape != tea.CursorBar {
		t.Errorf("the cursor is a bar in the prompt: %+v", c)
	}
	h.press('w', tea.ModCtrl) // deletes a word of the prompt; it must not close the tab
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatal("ctrl+w in the prompt is not close-tab")
	}
	h.wantNoText("/foo")
	typeInto(h, "from")
	h.key("enter")
	if _, col := h.tab().EditorPos(); col != 11 {
		t.Errorf("the cursor is on the match: col %d", col)
	}
	h.key("n")
	if _, col := h.tab().EditorPos(); col != 11 {
		t.Errorf("n wraps round to the same single match: %d", col)
	}
	h.key("/")
	typeInto(h, "nothere")
	h.key("enter")
	h.wantText("Pattern not found: nothere")
}

func TestVisualModeInTheQueryEditorShowsInTheFooter(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	esc(h)
	h.key("0")
	h.key("v")
	h.wantText("VISUAL")
	if c := h.m.View().Cursor; c == nil || c.Shape != tea.CursorBlock {
		t.Errorf("a block in Visual mode: %+v", c)
	}
	h.key("e")
	h.key("d")
	if got := h.tab().Text(); got != " 1" {
		t.Errorf("%q", got)
	}
	h.wantText("NORMAL")
	h.key("V")
	h.wantText("V-LINE")
}

func TestDotAndTextObjectsInTheQueryEditor(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 'a' , 'b' from t")
	esc(h)
	h.key("0")
	h.key("f")
	h.key("a")
	h.key("c")
	h.key("i")
	h.key("'")
	typeInto(h, "X")
	esc(h)
	h.key("f")
	h.key("b")
	h.key(".")
	if got := h.tab().Text(); got != "select 'X' , 'X' from t" {
		t.Errorf("ci' then . on the next string: %q", got)
	}
	h.key("u")
	if got := h.tab().Text(); got != "select 'X' , 'b' from t" {
		t.Errorf("one undo takes back the repeated change: %q", got)
	}
}

func TestSpaceSlashTogglesACommentInTheEditor(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "select 1")
	esc(h)
	h.key(" ")
	h.key("/")
	if got := h.tab().Text(); got != "-- select 1" {
		t.Errorf("%q", got)
	}
	h.wantText("-- select 1")
}

func TestTabChordsBeatTheEditorWithSeveralTabs(t *testing.T) {
	q := newQueryConn("prod")
	h := multi(t, 140, 36, q)
	openQuery(t, h)
	h.press('t', tea.ModCtrl) // a second query tab
	if len(h.m.Bench().Tabs()) != 2 {
		t.Fatalf("tabs: %d", len(h.m.Bench().Tabs()))
	}
	typeInto(h, "x") // Insert mode in the second tab
	active := h.m.Bench().ActiveIndex()
	typeInto(h, "]b")
	if h.m.Bench().ActiveIndex() == active || h.tab().Text() != "" && strings.Contains(h.tab().Text(), "]") {
		t.Errorf("]b in Insert mode switches tabs (active %d -> %d)", active, h.m.Bench().ActiveIndex())
	}
	typeInto(h, "[b")
	if h.m.Bench().ActiveIndex() != active {
		t.Error("[b goes back")
	}
	typeInto(h, "a[1] ") // a lone bracket is still a character (a trailing one waits for the next key)
	if got := h.tab().Text(); !strings.HasSuffix(got, "a[1] ") {
		t.Errorf("brackets are typed when no chord follows: %q", got)
	}
	// Normal mode too.
	h.key("esc")
	typeInto(h, "]b")
	if h.m.Bench().ActiveIndex() == active {
		t.Error("]b in Normal mode switches tabs")
	}
}

func TestPastingIntoTheTableFilterBox(t *testing.T) {
	h := start(t, fake.New(200), 120, 30)
	h.key("tab") // harmless; the bench has the keyboard already
	h.key("/")
	h.deliver(tea.PasteMsg{Content: "ab\ncd"})
	h.wantText("ab cd")
}

func TestCompletionPopupOffersTheConnectionsTablesAndKeepsCtrlNForItself(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("prod"))
	openQuery(t, h)
	typeInto(h, "sel")
	h.wantText("select")
	h.wantText("keyword")
	h.press('n', tea.ModCtrl) // moves in the popup; it must not open the new-connection form
	if h.m.FormOpen() {
		t.Fatal("ctrl+n belongs to the popup while it is open")
	}
	h.key("esc")
	h.press('n', tea.ModCtrl) // in Normal mode it is the shell's again
	if !h.m.FormOpen() {
		t.Error("ctrl+n opens the new-connection form outside Insert mode")
	}
	h.press('n', tea.ModCtrl)
	typeInto(h, "A ")
	h.press('n', tea.ModCtrl) // in Insert mode, even with no popup open, it never does
	if h.m.FormOpen() {
		t.Error("ctrl+n in Insert mode must not open the form")
	}
	h.key("esc")

	// The tables the sidebar listed are offered, labelled as tables.
	typeInto(h, "A\npro")
	h.wantText("table")
	h.key("enter")
	if got := h.tab().Text(); !strings.HasSuffix(got, "\nprod") {
		t.Errorf("enter confirmed the table: %q", got)
	}
}
