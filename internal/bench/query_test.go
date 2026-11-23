package bench

import (
	"context"
	"image"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/keymap"
	"tql/internal/source"
)

func queryTab(run RunFunc) *Tab {
	t := NewQueryTab(3, "prod", run, 100, keymap.Default())
	t.setArea(image.Rect(0, 1, 100, 30), image.Rect(0, 30, 100, 31))
	return t
}

func TestEscCancelsARunningQueryAndSaysSo(t *testing.T) {
	started := make(chan struct{})
	tab := queryTab(func(ctx context.Context, text string) (source.QueryResult, error) {
		close(started)
		<-ctx.Done() // a query that never finishes by itself
		return source.QueryResult{}, ctx.Err()
	})
	tab.SetText("select pg_sleep(100)")
	cmd := tab.runQuery()
	if cmd == nil || !tab.Running() {
		t.Fatal("running")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	<-started
	if text, _, _ := tab.queryLabel(); !strings.Contains(text, "esc cancels") {
		t.Errorf("the footer says how to stop it: %q", text)
	}
	if tab.runQuery() != nil {
		t.Error("a second run while one is going is ignored")
	}
	tab.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, true)
	select {
	case msg := <-done:
		tab.Update(msg, true)
	case <-time.After(3 * time.Second):
		t.Fatal("esc must stop the query")
	}
	if tab.Running() {
		t.Error("no longer running")
	}
	if text, _, _ := tab.queryLabel(); text != "error: cancelled" {
		t.Errorf("%q", text)
	}
}

func TestAnotherQueryTabsAnswerIsIgnored(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	other := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	tab.Update(queryDone{id: other.query.id, res: source.QueryResult{Tag: "UPDATE 9"}}, true)
	if tab.query.ran {
		t.Error("an answer for another tab changes nothing")
	}
}

func TestQueryTabsBelongToTheirConnectionAndAreNotMounted(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	if c, ok := tab.ConnIndex(); !ok || c != 3 {
		t.Errorf("%d %v", c, ok)
	}
	m := New(tab)
	if len(m.Mounted()) != 0 {
		t.Error("a query tab marks no table in the sidebar")
	}
	if m.Find(Key{Conn: 3, Object: ""}) >= 0 {
		t.Error("and is never found as a table's tab")
	}
	m.DropConn(1)
	if c, _ := tab.ConnIndex(); c != 2 {
		t.Errorf("connections after a removed one move up: %d", c)
	}
}

func TestTheEditorAndResultsDivideTheContentArea(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	q := tab.query
	if q.editorR.Dy() < 3 || q.resultR.Dy() < 3 || q.editorR.Dy()+1+q.resultR.Dy() != tab.area.Dy() {
		t.Errorf("editor %v rule %d results %v in %v", q.editorR, q.ruleY, q.resultR, tab.area)
	}
	lines := tab.contentLines(100, tab.area.Dy())
	if len(lines) != tab.area.Dy() {
		t.Errorf("%d lines", len(lines))
	}
	for _, size := range [][2]int{{100, 1}, {100, 2}, {100, 5}, {10, 30}, {3, 3}} {
		tab.setArea(image.Rect(0, 1, size[0], 1+size[1]), image.Rect(0, 1+size[1], size[0], 2+size[1]))
		_ = tab.contentLines(size[0], size[1]) // a tiny pane must not panic
	}
}

func TestEveryEditorLineIsPaintedRightToTheEdge(t *testing.T) {
	// The editor widget draws its rows past the text a few cells short and the rest is
	// plain spaces (between two style resets). Plain cells are painted with the app's
	// darker default, a stripe down the editor's right edge; they must be the editor's colour.
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	tab.SetText("select 1\n\n\nx")
	plainTail := regexp.MustCompile("\x1b\\[m +(\x1b\\[m)*$")
	lines := tab.contentLines(100, tab.area.Dy())
	for i := 0; i < tab.query.editorR.Dy(); i++ {
		if plainTail.MatchString(lines[i]) {
			t.Errorf("editor line %d ends in unpainted spaces: %q", i, lines[i][max(len(lines[i])-30, 0):])
		}
		if w := lipglossWidth(lines[i]); w != 100 {
			t.Errorf("editor line %d is %d wide", i, w)
		}
	}
}

func lipglossWidth(s string) int { return ansi.StringWidth(s) }

// ---- the split between the editor and the results -----------------------------------------

func total(tab *Tab) int { return tab.area.Dy() - 1 } // the rule takes one row

func TestTheSplitKeepsBothPanesAtLeastThreeRows(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	for _, rows := range []int{-5, 0, 1, 2, 5, 20, 26, 27, 28, 100} {
		tab.setEditorRows(rows)
		ed, res := tab.query.editorR.Dy(), tab.query.resultR.Dy()
		if ed < minPaneRows || res < minPaneRows || ed+1+res != tab.area.Dy() {
			t.Errorf("asked %d: editor %d results %d in %d", rows, ed, res, tab.area.Dy())
		}
	}
	// A tab too short for two panes of three rows still shows both.
	for _, h := range []int{2, 3, 4, 5, 6, 7} {
		tab.setArea(image.Rect(0, 1, 100, 1+h), image.Rect(0, 1+h, 100, 2+h))
		tab.setEditorRows(1)
		ed, res := tab.query.editorR.Dy(), tab.query.resultR.Dy()
		if ed < 1 || res < 0 || ed+1+res != h {
			t.Errorf("height %d: editor %d results %d", h, ed, res)
		}
	}
}

func TestMaximizingGivesTheFocusedPaneMostOfTheTabAndFollowsTheKeyboard(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	def := tab.query.editorR.Dy()
	tab.ToggleMaximize() // the editor has the keyboard
	ed, res := tab.query.editorR.Dy(), tab.query.resultR.Dy()
	share := ed * 100 / total(tab)
	if share < 80 || share > 90 || res < minPaneRows {
		t.Errorf("the editor takes %d%% (%d rows) and the results keep %d rows", share, ed, res)
	}
	tab.query.shown = true
	tab.query.setFocus(false) // the keyboard goes to the results: they are the big one now
	if r := tab.query.resultR.Dy() * 100 / total(tab); r < 80 || r > 90 || tab.query.editorR.Dy() < minPaneRows {
		t.Errorf("the results take %d%% after the hop", r)
	}
	tab.ToggleMaximize() // and back
	if tab.query.editorR.Dy() != def || tab.query.maxed != 0 {
		t.Errorf("the default split is back: %d, was %d", tab.query.editorR.Dy(), def)
	}
	// Choosing a size leaves the maximized state.
	tab.query.setFocus(true)
	tab.ToggleMaximize()
	tab.setEditorRows(10)
	if tab.query.maxed != 0 || tab.query.editorR.Dy() != 10 {
		t.Errorf("%d %d", tab.query.maxed, tab.query.editorR.Dy())
	}
}

func TestResizeKeysGrowTheFocusedPaneAndResetPutsTheSplitBack(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	def := tab.query.editorR.Dy()
	tab.ResizeQuery(2, false) // editor focused: it grows
	if tab.query.editorR.Dy() != def+2 {
		t.Errorf("editor %d, was %d", tab.query.editorR.Dy(), def)
	}
	tab.ResizeQuery(-2, false)
	tab.ResizeQuery(-2, false)
	if tab.query.editorR.Dy() != def-2 {
		t.Errorf("shrunk: %d", tab.query.editorR.Dy())
	}
	tab.query.shown = true
	tab.query.setFocus(false) // results focused: growing them takes rows from the editor
	tab.ResizeQuery(2, false)
	if tab.query.editorR.Dy() != def-4 {
		t.Errorf("the results grew: editor %d", tab.query.editorR.Dy())
	}
	tab.ResizeQuery(0, true)
	if tab.query.editorR.Dy() != def || tab.query.edRows != 0 {
		t.Errorf("reset: %d", tab.query.editorR.Dy())
	}
	// A data tab has no panes to resize.
	data := NewTab("t", queryTab(nil).src, 100)
	if data.ResizeQuery(2, false) {
		t.Error("only query tabs")
	}
}

func click(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

func TestDraggingTheDividerMovesTheSplit(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	q := tab.query
	y0 := q.ruleY
	tab.Update(tea.MouseMotionMsg{X: 10, Y: y0}, true)
	if !q.divHot {
		t.Error("the pointer over the divider lights it")
	}
	tab.Update(click(10, y0), true)
	if !q.dragDiv {
		t.Fatal("a click on the divider starts a drag")
	}
	tab.Update(tea.MouseMotionMsg{X: 10, Y: y0 + 4, Button: tea.MouseLeft}, true)
	if q.ruleY != y0+4 {
		t.Errorf("the divider follows the pointer: %d, want %d", q.ruleY, y0+4)
	}
	tab.Update(tea.MouseMotionMsg{X: 90, Y: 500, Button: tea.MouseLeft}, true) // far below the window
	if q.resultR.Dy() < minPaneRows {
		t.Errorf("the results keep their rows: %d", q.resultR.Dy())
	}
	tab.Update(tea.MouseMotionMsg{X: 10, Y: -50, Button: tea.MouseLeft}, true)
	if q.editorR.Dy() < minPaneRows {
		t.Errorf("and so does the editor: %d", q.editorR.Dy())
	}
	tab.Update(tea.MouseMotionMsg{X: 10, Y: y0 + 2, Button: tea.MouseLeft}, true)
	tab.Update(tea.MouseReleaseMsg{X: 10, Y: y0 + 2, Button: tea.MouseLeft}, true)
	if q.dragDiv || q.ruleY != y0+2 {
		t.Errorf("released: drag=%v at %d", q.dragDiv, q.ruleY)
	}
	// Motion with no button held after a lost release ends the drag too.
	tab.Update(click(10, q.ruleY), true)
	tab.Update(tea.MouseMotionMsg{X: 10, Y: q.ruleY + 3}, true)
	if q.dragDiv {
		t.Error("a drag whose release was lost stops")
	}
	// A click elsewhere is not the divider's.
	tab.Update(click(10, q.ruleY+5), true)
	if q.dragDiv {
		t.Error("only the divider starts a drag")
	}
}

func TestDoubleClickingTheDividerPutsTheSplitBack(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	def := tab.query.editorR.Dy()
	now := time.Unix(1000, 0)
	tab.now = func() time.Time { return now }
	tab.setEditorRows(def + 6)
	y := tab.query.ruleY
	tab.Update(click(10, y), true)
	tab.Update(tea.MouseReleaseMsg{X: 10, Y: y, Button: tea.MouseLeft}, true)
	now = now.Add(100 * time.Millisecond)
	tab.Update(click(10, y), true)
	if tab.query.editorR.Dy() != def || tab.query.dragDiv {
		t.Errorf("a double click resets: %d (default %d)", tab.query.editorR.Dy(), def)
	}
}

func TestTheResultsTableFollowsTheSplit(t *testing.T) {
	tab := queryTab(func(context.Context, string) (source.QueryResult, error) { return source.QueryResult{}, nil })
	tab.setEditorRows(15)
	if tab.tableR.Min.Y != tab.query.resultR.Min.Y || tab.tableR.Dy() != tab.query.resultR.Dy() {
		t.Errorf("table %v results %v", tab.tableR, tab.query.resultR)
	}
	lines := tab.contentLines(100, tab.area.Dy())
	if len(lines) != tab.area.Dy() {
		t.Errorf("%d lines", len(lines))
	}
}
