package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/queries"
	"github.com/yuuzanameu/tql/internal/workspace"
)

type saving struct {
	*harness
	pools queries.Dir
	ws    workspace.Dir
}

// savingQueries is a query editor on a connection, with somewhere to save.
func savingQueries(t *testing.T) saving {
	t.Helper()
	root := t.TempDir()
	ws := workspace.Dir{Path: filepath.Join(root, "workspaces")}
	pools := queries.Dir{Path: filepath.Join(root, "queries")}
	h := inSpaces(t, Options{Workspaces: ws, Queries: pools, Connections: []connection.Connection{newQueryConn("prod")},
		Format: []string{"tr", "a-z", "A-Z"}})
	h.run(h.m.openWorkbench(0, -1))
	openQuery(t, h)
	return saving{h, pools, ws}
}

func (s saving) ctrlS() { s.press('s', tea.ModCtrl) }

func (s saving) file(pool, name string) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.pools.Path, pool, name+".sql"))
	if err != nil {
		s.t.Fatal(err, "\n", s.text())
	}
	return string(b)
}

func (s saving) saveAs(name string) {
	s.ctrlS()
	s.wantText("Save query")
	typeInto(s.harness, name)
	s.press(tea.KeyEnter, 0)
}

func TestTheFirstSaveAsksForANameAndAPool(t *testing.T) {
	s := savingQueries(t)
	typeInto(s.harness, "select 1")
	s.wantText("● query · prod") // unsaved text is marked
	s.saveAs("temp")
	s.wantText("Which pool")
	s.press(tea.KeyEnter, 0) // default
	// Formatted as well as saved, and the tab takes the name.
	if got := s.file("default", "temp"); got != "SELECT 1\n" {
		t.Fatalf("%q", got)
	}
	if s.openTitle() != "temp" || s.tab().Unsaved() {
		t.Error(s.openTitle(), s.tab().Unsaved())
	}
	if cfg, err := s.ws.Load("default"); err != nil || cfg.Queries != "default" {
		t.Fatal(cfg.Queries, err)
	}
	// From then on it saves without asking.
	typeInto(s.harness, " x")
	if !s.tab().Unsaved() {
		t.Error("edited")
	}
	s.ctrlS()
	s.wantNoText("Save query")
	if got := s.file("default", "temp"); got != "SELECT 1 X\n" {
		t.Errorf("%q", got)
	}
	// Another of the same name is not refused.
	openQuery(t, s.harness)
	typeInto(s.harness, "two")
	s.saveAs("temp")
	s.wantNoText("Which pool")
	if got := s.file("default", "temp 2"); got != "TWO\n" || s.openTitle() != "temp 2" {
		t.Errorf("%q %q", got, s.openTitle())
	}
}

func TestANewPool(t *testing.T) {
	s := savingQueries(t)
	typeInto(s.harness, "a")
	s.saveAs("q")
	s.press(tea.KeyDown, 0) // + new pool
	s.press(tea.KeyEnter, 0)
	typeInto(s.harness, "horizon")
	s.press(tea.KeyEnter, 0)
	s.file("horizon", "q")
	if cfg, _ := s.ws.Load("default"); cfg.Queries != "horizon" {
		t.Error(cfg.Queries)
	}
}

func TestAFailingFormatterStillSaves(t *testing.T) {
	s := savingQueries(t)
	s.tab().SetFormatter([]string{"false"})
	typeInto(s.harness, "as typed")
	s.saveAs("q")
	s.press(tea.KeyEnter, 0)
	if got := s.file("default", "q"); got != "as typed\n" {
		t.Errorf("%q", got)
	}
}

func TestTheSavedQueriesList(t *testing.T) {
	s := savingQueries(t)
	_, _ = s.pools.Create("default", "by hand", "select 2\n")
	_, _ = s.pools.Create("default", "other", "select 3\n")
	if err := s.ws.Store("default").SetQueries("default"); err != nil {
		t.Fatal(err)
	}
	s.press('w', tea.ModAlt)
	s.press('l', tea.ModCtrl)
	for _, want := range []string{"Queries", "default ▾", "by hand", "other"} {
		s.wantSidebar(want)
	}
	s.press(tea.KeyEnter, 0) // the first
	if s.openTitle() != "by hand" || s.tab().Text() != "select 2" || s.tab().Unsaved() {
		t.Fatal(s.openTitle(), s.tab().Text(), s.tab().Unsaved())
	}
	if row, col := s.tab().EditorPos(); s.tab().EditorMode() != "NORMAL" || row != 0 || col != 0 {
		t.Error("opened to be read", s.tab().EditorMode(), row, col)
	}
	// Opening it again is the same tab.
	s.click(s.m.Shell().Rects().Sidebar.Min.X+4, s.m.queries.RowY(0))
	if n := len(s.m.Bench().Tabs()); n != 1 {
		t.Error(n)
	}
	// Changed underneath: saving asks first.
	_ = s.pools.Write("default", "by hand", "theirs\n")
	s.hoverBench()
	s.press('s', tea.ModCtrl)
	s.wantText("Overwrite “by hand”?")
	s.press(tea.KeyEscape, 0)
	if got := s.file("default", "by hand"); got != "theirs\n" {
		t.Fatalf("%q", got)
	}
	s.ctrlS()
	s.key("y")
	if got := s.file("default", "by hand"); got == "theirs\n" {
		t.Error("overwritten on yes")
	}
	// Deleting takes a click on × and another on Delete.
	s.press('l', tea.ModCtrl)
	r := s.m.Shell().Rects().Sidebar
	s.hover(r.Max.X-2, s.m.queries.RowY(0))
	s.click(r.Max.X-2, s.m.queries.RowY(0))
	s.wantText("Delete “by hand”?")
	s.press(tea.KeyEnter, 0) // enter is not yes
	s.file("default", "by hand")
	x, y := s.find("  Delete  ")
	s.click(x+3, y)
	if names, _ := s.pools.List("default"); strings.Join(names, ",") != "other" {
		t.Error(names)
	}
	if s.openTitle() != "query · prod" || !s.tab().Unsaved() {
		t.Error("the tab keeps the text, unsaved", s.openTitle())
	}
	// And back to the tables, by key and by click.
	s.press('l', tea.ModCtrl) // in the list: back to the tables
	s.wantSidebar("filter")
	if s.m.showQueries() {
		t.Error("the tables again")
	}
}

func TestClosingDropsUnsavedWorkWithoutAsking(t *testing.T) {
	s := savingQueries(t)
	typeInto(s.harness, "gone")
	s.press('w', tea.ModAlt)
	if len(s.m.Bench().Tabs()) != 0 {
		t.Error("closed at once")
	}
}

func TestRenameAndDeleteFromTheList(t *testing.T) {
	s := savingQueries(t)
	_, _ = s.pools.Create("default", "a", "select 1\n")
	_, _ = s.pools.Create("default", "b", "select 2\n")
	if err := s.ws.Store("default").SetQueries("default"); err != nil {
		t.Fatal(err)
	}
	s.press('w', tea.ModAlt)
	s.press('l', tea.ModCtrl)
	s.press(tea.KeyEnter, 0)  // a, in a tab
	s.press('l', tea.ModCtrl) // from the bench, back to the list
	names := func() string { n, _ := s.pools.List("default"); return strings.Join(n, ",") }
	s.key("r")
	s.wantText("Rename query")
	s.press(tea.KeyBackspace, 0)
	typeInto(s.harness, "b") // taken
	s.press(tea.KeyEnter, 0)
	if names() != "b,b 2" || s.openTitle() != "b 2" || s.file("default", "b 2") != "select 1\n" {
		t.Fatal(names(), s.openTitle())
	}
	// One d is not enough, and another key in between takes it back.
	s.key("g")
	s.key("d")
	s.wantSidebar("d again")
	s.key("j")
	s.key("k")
	s.key("d")
	s.wantNoText("cannot be undone")
	s.key("d")
	s.wantNoText("cannot be undone")
	if names() != "b 2" {
		t.Error(names())
	}
}
