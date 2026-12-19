package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/rail"
)

func (h *harness) wantBench(i int) {
	h.t.Helper()
	if h.m.Current() != i {
		h.t.Fatalf("on %d, want %d (%v)", h.m.Current(), i, h.m.Workbenches())
	}
}

func three(t *testing.T) *harness {
	t.Helper()
	return multi(t, 140, 40, server(t, "prod db", "books"), server(t, "staging db", "authors"), server(t, "local", "reviews"))
}

func TestKeysMoveBetweenWorkbenches(t *testing.T) {
	h := three(t)
	h.wantBench(0)
	h.press(tea.KeyPgDown, tea.ModCtrl)
	h.wantBench(1)
	h.wantSidebar("staging db")
	h.press(tea.KeyPgUp, tea.ModCtrl)
	h.press(tea.KeyPgUp, tea.ModCtrl)
	h.wantBench(2) // it wraps
	h.press('2', tea.ModAlt)
	h.wantBench(1)
	h.press('9', tea.ModAlt)
	h.wantBench(1) // there is no ninth
	h.press('g', tea.ModCtrl)
	h.wantBench(rail.Home)
	if h.m.Focus() != FocusSidebar || h.m.List().Len() != 3 {
		t.Error("home: the saved connections, with the keyboard")
	}
	h.press(tea.KeyPgUp, tea.ModCtrl)
	h.wantBench(2) // from home, backwards is the last
	h.press('g', tea.ModCtrl)
	h.press(tea.KeyPgDown, tea.ModCtrl)
	h.wantBench(0)
}

func TestEachWorkbenchKeepsItsOwnTabsAndQueryText(t *testing.T) {
	h := multi(t, 140, 36, newQueryConn("alpha"), newQueryConn("beta"))
	openQuery(t, h)
	typeInto(h, "select alpha")
	h.press('2', tea.ModAlt) // works from inside the editor
	h.wantBench(1)
	if len(h.m.Bench().Tabs()) != 0 {
		t.Fatal("beta has no tabs of alpha's")
	}
	openQuery(t, h)
	typeInto(h, "select beta")
	h.press('1', tea.ModAlt)
	if h.tab().Text() != "select alpha" {
		t.Errorf("alpha's text: %q", h.tab().Text())
	}
}

func TestAnAnswerReachesAWorkbenchThatIsNotOnScreen(t *testing.T) {
	a, b := newQueryConn("alpha"), newQueryConn("beta")
	h := multi(t, 140, 36, a, b)
	openQuery(t, h)
	typeInto(h, "select 1")
	run := h.deliverCmd(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}) // not run yet
	h.press('2', tea.ModAlt)
	h.run(run) // the server answers while we are elsewhere
	h.wantNoText("ann")
	h.press('1', tea.ModAlt)
	h.wantText("ann")
}

func TestClosingAWorkbench(t *testing.T) {
	h := three(t)
	h.press('2', tea.ModAlt)
	h.press('q', tea.ModCtrl)
	if got := strings.Join(h.m.Workbenches(), ","); got != "prod db,local" {
		t.Fatal(got)
	}
	h.wantBench(1) // its neighbour
	// The middle button on the rail closes the one under it.
	h.deliver(tea.MouseClickMsg{X: 1, Y: h.m.Rail().GlyphY(0), Button: tea.MouseMiddle})
	if got := strings.Join(h.m.Workbenches(), ","); got != "local" || h.m.Current() != 0 {
		t.Fatal(got, h.m.Current())
	}
	h.press('q', tea.ModCtrl)
	h.wantBench(rail.Home)
	h.press('q', tea.ModCtrl) // nothing to close at home
	if h.m.List().Len() != 3 {
		t.Error("closing forgets nothing that is saved")
	}
	// Opening it again from home starts afresh.
	h.click(10, h.m.List().RowY(1))
	h.wantBench(0)
	h.wantSidebar("authors")
}

func TestClosingAFilesWorkbenchForgetsTheFile(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.press('q', tea.ModCtrl)
	if len(h.m.Connections()) != 1 || h.m.Connections()[0].Name() != "books.json" {
		t.Fatalf("%d connections", len(h.m.Connections()))
	}
	h.wantBench(0)
}

func TestTheRailShowsInitialsAndNamesOnHover(t *testing.T) {
	h := three(t)
	h.wantText("pd")
	h.wantText("sd")
	h.wantText("lo")
	h.motion(1, h.m.Rail().GlyphY(1))
	h.wantText(" staging db ")
	h.click(1, h.m.Rail().GlyphY(2))
	h.wantBench(2)
}

func TestInitials(t *testing.T) {
	for name, want := range map[string]string{"prod db": "pd", "staging": "st", "people.csv": "pe", "my-prod-ts": "mp", "x": "x", "--": "?", "新库": "新"} {
		if got := initials(name, strings.HasSuffix(name, ".csv")); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// cluster is a server with several databases.
type cluster struct {
	openable
	db string
}

func (c *cluster) Name() string     { return "pg/" + c.db }
func (c *cluster) Database() string { return c.db }
func (c *cluster) Databases(context.Context) ([]string, error) {
	return []string{"app", "scratch", "postgres"}, nil
}
func (c *cluster) Sibling(db string) connection.Connection {
	return &cluster{openable: c.openable, db: db}
}

func TestSwitchingDatabaseSwapsTheWholeWorkbench(t *testing.T) {
	base := &cluster{openable: openable{listing: &listing{objs: []connection.Object{{Name: "users"}}}, src: fakeSource(t)}, db: "app"}
	h := multi(t, 140, 40, base)
	top := func() string { return h.sidebarLine(h.m.Shell().Rects().Sidebar.Min.Y) }
	if !strings.Contains(top(), "app") {
		t.Fatalf("the database is at the top of the sidebar: %q", top())
	}
	// The tree is headed by the database, not by the connection's name.
	heading := func() string { _, y := h.treeRowXY(0); return h.sidebarLine(y) }
	if got := heading(); !strings.Contains(got, "app") || strings.Contains(got, "pg/") {
		t.Fatalf("%q", got)
	}
	h.clickTreeRow(1)
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatalf("no tab to begin with:\n%s", h.text())
	}
	h.press('d', tea.ModCtrl)
	h.wantText("scratch")
	h.key("down")
	h.press(tea.KeyEnter, 0)
	if got := strings.Join(h.m.Workbenches(), ","); got != "pg/scratch" {
		t.Fatal(got)
	}
	if len(h.m.Bench().Tabs()) != 0 || h.m.List().Len() != 1 || !strings.Contains(top(), "scratch") {
		t.Errorf("another database, nothing of the first: %q", top())
	}
	if got := heading(); !strings.Contains(got, "scratch") || strings.Contains(got, "pg/") {
		t.Errorf("%q", got)
	}
	// The selector is clicked open too, and going back finds things as they were.
	r := h.m.Shell().Rects().Sidebar
	h.click(r.Min.X+3, r.Min.Y)
	h.key("up")
	h.press(tea.KeyEnter, 0)
	if got := strings.Join(h.m.Workbenches(), ","); got != "pg/app" || len(h.m.Bench().Tabs()) != 1 {
		t.Fatal(got, len(h.m.Bench().Tabs()))
	}
	// Home opens the same workbench, whichever database it is on.
	h.press('d', tea.ModCtrl)
	h.key("down")
	h.press(tea.KeyEnter, 0)
	h.toConnections()
	h.click(10, h.m.List().RowY(0))
	if got := strings.Join(h.m.Workbenches(), ","); got != "pg/scratch" || h.m.Current() != 0 {
		t.Fatal(got)
	}
	h.press('q', tea.ModCtrl)
	if len(h.m.Workbenches()) != 0 {
		t.Error("closing closes every database of it")
	}
}

func TestAWorkbenchWithOneDatabaseHasNoSuchButton(t *testing.T) {
	h := three(t)
	h.wantNoSidebarText("ctrl+d")
	h.press('d', tea.ModCtrl)
	h.wantText("no other databases")
}

// ctrl+d opens the database list, except where it scrolls half a page.
func TestCtrlDScrollsInTheViewerAndTheEditor(t *testing.T) {
	base := &cluster{openable: openable{listing: &listing{objs: []connection.Object{{Name: "users"}}}, src: fakeSource(t)}, db: "app"}
	h := multi(t, 140, 40, base)
	opens := func() bool {
		h.press('d', tea.ModCtrl)
		open := strings.Contains(h.text(), "scratch")
		if open {
			h.press(tea.KeyEscape, 0)
		}
		return open
	}
	if !opens() {
		t.Fatal("from the sidebar")
	}
	h.clickTreeRow(1)
	h.press('o', tea.ModCtrl)
	if !h.m.Bench().ViewerFocused() || opens() {
		t.Error("the viewer scrolls with it")
	}
	h.press('o', tea.ModCtrl)
	if !opens() {
		t.Error("from the table")
	}
}

// manyQueryable is a server with several databases and a query editor.
type manyQueryable struct{ *queryConn }

func (manyQueryable) Database() string { return "app" }
func (manyQueryable) Databases(context.Context) ([]string, error) {
	return []string{"app", "scratch"}, nil
}
func (m manyQueryable) Sibling(string) connection.Connection { return m }

func TestCtrlDInTheQueryEditor(t *testing.T) {
	h := multi(t, 140, 36, manyQueryable{newQueryConn("prod")})
	openQuery(t, h)
	open := func() bool {
		h.press('d', tea.ModCtrl)
		return strings.Contains(h.text(), "scratch")
	}
	h.press(tea.KeyEscape, 0) // Normal mode: half a page down
	if open() {
		t.Fatal("it scrolls in Normal mode")
	}
	h.key("i")
	if !open() {
		t.Error("nothing to scroll with it while typing")
	}
}

// lockedOut is a server with a database that refuses everyone, as RDS's rdsadmin does.
type lockedOut struct {
	*cluster
	deaf bool // no database can list
}

func (c lockedOut) Databases(ctx context.Context) ([]string, error) {
	if c.deaf && c.db != "app" || c.db == "rdsadmin" {
		return nil, errors.New("permission denied")
	}
	return []string{"app", "rdsadmin"}, nil
}
func (c lockedOut) Sibling(db string) connection.Connection {
	return &lockedOut{cluster: &cluster{openable: c.openable, db: db}, deaf: c.deaf}
}

func TestThereIsAWayOutOfADatabaseThatRefusesUs(t *testing.T) {
	c := &cluster{openable: openable{listing: &listing{}, src: fakeSource(t)}, db: "app"}
	h := multi(t, 140, 40, &lockedOut{cluster: c})
	pick := func(key string) {
		h.press('d', tea.ModCtrl)
		h.key(key)
		h.press(tea.KeyEnter, 0)
	}
	pick("down")
	if got := h.m.Workbenches()[0]; got != "pg/rdsadmin" {
		t.Fatal(got)
	}
	pick("up") // the list comes from the database that does answer
	if got := h.m.Workbenches()[0]; got != "pg/app" {
		t.Fatalf("stuck on %q:\n%s", got, h.text())
	}
}
