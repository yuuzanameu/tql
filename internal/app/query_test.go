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
