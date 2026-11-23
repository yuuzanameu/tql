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
