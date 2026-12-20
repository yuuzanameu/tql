package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/source/fake"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/sidebar"
	"github.com/yuuzanameu/tql/internal/source"
)

const (
	threePeopleCSV = "id,name\n1,ann\n2,bob\n3,cy\n"
	twoBooksJSON   = `[{"title":"Dune","pages":412},{"title":"Emma","pages":474}]`
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// multi starts the real app with several connections, as `tql a b c` does.
func multi(t *testing.T, w, h int, conns ...connection.Connection) *harness {
	t.Helper()
	hs := &harness{t: t, m: New(Options{Connections: conns, PageSize: 100, OpenFirst: true})}
	hs.deliver(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	hs.expandServers()
	return hs
}

// expandServers opens a workbench for every saved connection, as picking each at
// home would, and leaves the first workbench on screen.
func (h *harness) expandServers() {
	for i, c := range h.m.conns {
		if !connection.OneOff(c) {
			h.run(h.m.openWorkbench(i, -1))
		}
	}
	if len(h.m.benches) > 0 {
		h.run(h.m.switchTo(0))
	}
}

// files is two one-off files: people.csv (3 rows) and books.json (2 rows).
func files(t *testing.T) []connection.Connection {
	return []connection.Connection{
		connection.File(writeTemp(t, "people.csv", threePeopleCSV), ""),
		connection.File(writeTemp(t, "books.json", twoBooksJSON), ""),
	}
}

// server is a saved connection (a tree): it lists the named objects and opens any
// of them as the same small table.
func server(t *testing.T, name string, objects ...string) connection.Connection {
	t.Helper()
	var objs []connection.Object
	for i, o := range objects {
		objs = append(objs, connection.Object{Name: o, Count: (i + 1) * 10})
	}
	return openable{listing: &listing{name: name, objs: objs}, src: fakeSource(t)}
}

// sidebarText is the sidebar's part of the screen, so a name that also appears in
// the tab bar is not mistaken for a row.
func (h *harness) sidebarText() string {
	r := h.m.Shell().Rects().Sidebar
	var out []string
	for _, l := range h.screen() {
		out = append(out, ansi.Cut(l, r.Min.X, r.Max.X))
	}
	return strings.Join(out, "\n")
}

func (h *harness) wantSidebar(s string) {
	h.t.Helper()
	if !strings.Contains(h.sidebarText(), s) {
		h.t.Fatalf("%q not in the sidebar:\n%s", s, h.sidebarText())
	}
}

func (h *harness) wantNoSidebarText(s string) {
	h.t.Helper()
	if strings.Contains(h.sidebarText(), s) {
		h.t.Fatalf("%q unexpectedly in the sidebar:\n%s", s, h.sidebarText())
	}
}

// sidebarLine is line y of the sidebar, trailing space trimmed.
func (h *harness) sidebarLine(y int) string {
	r := h.m.Shell().Rects().Sidebar
	return strings.TrimRight(ansi.Cut(h.screen()[y], r.Min.X, r.Max.X), " ")
}

// treeRowXY is the screen position of sidebar row i (below the title, the filter
// box and a spacer).
func (h *harness) treeRowXY(i int) (int, int) {
	r := h.m.Shell().Rects().Sidebar
	return r.Min.X + 4, h.m.innerSidebar(r).Min.Y + 3 + i - h.m.Tree().Offset()
}

func (h *harness) clickTreeRow(i int) {
	h.t.Helper()
	x, y := h.treeRowXY(i)
	h.click(x, y)
}

func (h *harness) openTitle() string {
	if h.m.Bench().Tab() == nil {
		return ""
	}
	return h.m.Bench().Tab().Title()
}

func TestEachFileHasAWorkbenchOfItsOwn(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	if got := strings.Join(h.m.Workbenches(), " "); got != "people.csv books.json" || h.m.Current() != 0 {
		t.Fatalf("workbenches %q, current %d", got, h.m.Current())
	}
	// A file is one line (its name and its row count), not a tree: no chevron.
	h.wantNoSidebarText("▾")
	h.wantNoSidebarText("▸")
	h.wantNoSidebarText("books.json")
	if h.m.Tree().RowCount() != 1 || !strings.HasSuffix(h.sidebarLine(3), " 3") {
		t.Errorf("people.csv row: %q", h.sidebarLine(3))
	}
	// `tql a b` shows the first file at once, and marks it.
	if h.openTitle() != "people.csv" || !strings.HasPrefix(h.sidebarLine(3), "▎") {
		t.Fatalf("the first file opens by itself, got %q", h.openTitle())
	}
	h.wantText("ann")
	// The second was opened too, in the background, and is there when asked for.
	h.toBench(1)
	if h.openTitle() != "books.json" {
		t.Fatalf("got %q", h.openTitle())
	}
	h.wantText("Dune")
	h.wantNoText("ann")
}

func TestFilesAreWorkbenchesAndSavedConnectionsStayAtHome(t *testing.T) {
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	srv := server(t, "typesense prod", "books")
	h := &harness{t: t, m: New(Options{Connections: []connection.Connection{srv, a}, OpenFirst: true})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.run(h.m.Init())
	if got := strings.Join(h.m.Workbenches(), " "); got != "a.csv" || h.openTitle() != "a.csv" {
		t.Fatalf("workbenches %q, open %q", got, h.openTitle())
	}
	h.toConnections()
	h.wantSidebar("typesense prod")
	h.wantNoSidebarText("a.csv")
}

func TestAServerAloneOpensNothing(t *testing.T) {
	only := multi(t, 120, 40, server(t, "typesense prod", "books"))
	if only.m.Bench().Tab() != nil {
		t.Errorf("a server alone must not open anything, got %q", only.openTitle())
	}
	only.wantText("All keys and mouse gestures")
	only.wantSidebar("▾ typesense prod")
}

func TestClickingAnObjectOpensItInTheBench(t *testing.T) {
	h := multi(t, 120, 40, server(t, "typesense prod", "books", "authors"))
	h.click(10, 30) // focus the sidebar
	h.clickTreeRow(2)
	if h.openTitle() != "authors" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("ann")
	if h.m.Focus() != FocusSidebar {
		t.Error("a click leaves the keyboard where the pointer is: in the sidebar")
	}
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Error("moving the pointer over the opened table gives it the keyboard")
	}
	h.key("down")
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("the opened table takes keys")
	}
}

func TestSortPaginationAndScrollSurviveSwitchingWorkbenches(t *testing.T) {
	conns := []connection.Connection{connection.Generated(1000, 0, 0), files(t)[0]}
	h := multi(t, 140, 40, conns...)
	if h.openTitle() != "generated rows" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.clickBar(" › ")
	h.wantText("rows 101–200 of 1,000")
	h.clickArrow("id", 0)
	h.wantText("rows 1–100 of 1,000")
	if h.firstID() != "1000" {
		t.Errorf("sorted descending: first id %s", h.firstID())
	}
	h.deliver(tea.MouseWheelMsg{X: h.geo().TableX + 30, Y: 12, Button: tea.MouseWheelDown})
	if h.firstID() != "997" {
		t.Errorf("after scrolling: first id %s", h.firstID())
	}
	h.toBench(1)
	h.clickArrow("name", 0)
	if got := h.order("ann", "bob", "cy"); got != "cy bob ann" {
		t.Errorf("name desc: %s", got)
	}
	// Going back finds the first one exactly as it was left: sorted and scrolled.
	h.toBench(0)
	h.wantText("rows 1–100 of 1,000")
	if h.firstID() != "997" {
		t.Errorf("switching back restores sort and scroll: first id %s", h.firstID())
	}
}

func TestReopeningAfterClosingTheTab(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	x, _ := h.find("×")
	h.click(x, h.geo().TabBarY)
	if h.m.Bench().Tab() != nil {
		t.Fatal("the tab should close")
	}
	h.wantText("All keys and mouse gestures")
	if strings.HasPrefix(h.sidebarLine(3), "▎") {
		t.Error("nothing is open, so nothing is marked")
	}
	h.clickTreeRow(0) // the sidebar is the way back
	if h.openTitle() != "people.csv" {
		t.Fatalf("reopened %q", h.openTitle())
	}
	h.wantText("ann")
	h.wantNoText("All keys and mouse gestures")
}

func TestClickingTheOpenFileOnlyFocusesTheBench(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	tab := h.m.Bench().Tab()
	h.click(10, 30)
	h.clickTreeRow(0) // people.csv again
	if h.m.Bench().Tab() != tab {
		t.Error("an already open file must not be loaded again")
	}
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Error("but the bench gets the focus once the pointer is over it")
	}
}

func TestExpandingAndCollapsingAServerConnection(t *testing.T) {
	h := multi(t, 120, 40, server(t, "typesense prod", "books", "authors"))
	h.wantSidebar("▾ typesense prod")
	h.clickTreeRow(1)
	h.click(10, 30)
	h.clickTreeRow(0)
	h.wantSidebar("▸ typesense prod")
	h.wantNoSidebarText("authors")
	if h.openTitle() != "books" {
		t.Error("collapsing a connection must not close what is open")
	}
	h.clickTreeRow(0)
	h.wantSidebar("▾ typesense prod")
	h.wantSidebar("authors")
}

func TestTheFilterBox(t *testing.T) {
	h := multi(t, 120, 40, server(t, "srv", "books", "people"))
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1) // the filter box
	if !h.m.Tree().Editing() || h.m.Focus() != FocusSidebar {
		t.Fatal("clicking the box focuses it for typing")
	}
	h.key("b")
	h.key("o")
	h.key("o")
	h.wantSidebar("boo")
	h.wantSidebar("books")
	h.wantNoSidebarText("people")

	// While typing, q and ? are letters, not commands.
	h.key("q")
	h.key("?")
	if h.quit || h.m.HelpOpen() {
		t.Fatal("q and ? must be typed into the filter, not obeyed")
	}
	if h.m.Tree().Filter() != "booq?" {
		t.Errorf("filter %q", h.m.Tree().Filter())
	}
	h.deliver(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if h.quit {
		t.Error("ctrl+c does not quit from the filter box")
	}
	if h.m.Tree().Filter() != "" || h.m.Tree().Editing() {
		t.Error("ctrl+c is escape: it clears the filter and leaves the box")
	}
}

func TestCtrlBackspaceInTheFilterBox(t *testing.T) {
	h := multi(t, 120, 40, server(t, "srv", "books", "people"))
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1)
	for _, r := range "books" {
		h.key(string(r))
	}
	// The same key arrives under two names depending on the terminal: "ctrl+backspace"
	// where it reports modified keys, "ctrl+h" (the old ^H) where it does not.
	h.deliver(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl})
	if h.m.Tree().Filter() != "" {
		t.Errorf("ctrl+backspace removes the word: %q", h.m.Tree().Filter())
	}
	for _, r := range "books" {
		h.key(string(r))
	}
	h.deliver(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if h.m.Tree().Filter() != "" {
		t.Errorf("ctrl+h (legacy ctrl+backspace) removes the word: %q", h.m.Tree().Filter())
	}
	h.wantSidebar("people") // everything is listed again
	// Plain backspace still removes one letter.
	h.key("b")
	h.key("o")
	h.deliver(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if h.m.Tree().Filter() != "b" {
		t.Errorf("backspace removes a letter: %q", h.m.Tree().Filter())
	}
}

func TestTheFilterBoxHandsKeysBack(t *testing.T) {
	h := multi(t, 120, 40, server(t, "srv", "books", "people"))
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1)
	h.key("b")
	h.key("enter")
	if h.m.Tree().Editing() {
		t.Fatal("enter ends editing")
	}
	h.wantSidebar("books")
	h.wantNoSidebarText("people")
	// Not editing any more: esc clears the filter, and q quits.
	h.key("esc")
	h.wantSidebar("people")
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q quits when the filter is not being edited")
	}
}

func TestOpeningFromTheKeyboard(t *testing.T) {
	h := multi(t, 120, 40, server(t, "srv", "books", "people"))
	h.click(10, 30) // focus the sidebar without activating anything
	h.key("j")
	if h.m.Tree().Cursor() != 1 {
		t.Fatalf("cursor %d", h.m.Tree().Cursor())
	}
	h.key("enter")
	if h.openTitle() != "books" {
		t.Fatalf("opened %q", h.openTitle())
	}
	if h.m.Focus() != FocusBench {
		t.Error("the bench takes the keyboard after opening")
	}
	// The shell's keys work from the sidebar too.
	h.click(10, 30)
	h.key("?")
	h.wantText("Keys & mouse")
	h.key("esc")
}

// failing is a connection that lists fine but cannot be opened.
type failing struct{ connection.Connection }

func (f failing) Open(context.Context, connection.Object) (source.Source, error) {
	return nil, errors.New("server said no")
}

func TestAFileThatCannotBeReadShowsInTheSidebar(t *testing.T) {
	bad := writeTemp(t, "bad.json", `{"not":"an array"}`)
	good := writeTemp(t, "good.csv", threePeopleCSV)
	h := multi(t, 120, 40, connection.File(bad, ""), connection.File(good, ""))
	// The app started fine; the failure is a row in its workbench.
	h.wantSidebar("bad.json")
	h.wantSidebar("expected a JSON")
	if !strings.HasSuffix(h.sidebarLine(3), "!") {
		t.Errorf("the file's own row carries the marker: %q", h.sidebarLine(3))
	}
	h.toBench(1)
	if h.openTitle() != "good.csv" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("ann")
	h.toBench(0)

	// Fix the file and click it: it retries, and then opens.
	if err := os.WriteFile(bad, []byte(twoBooksJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	h.clickTreeRow(0)
	h.wantNoSidebarText("expected a JSON")
	if !strings.HasSuffix(h.sidebarLine(3), " 2") || h.openTitle() != "bad.json" {
		t.Fatalf("after the retry: %q, open %q", h.sidebarLine(3), h.openTitle())
	}
	h.wantText("Dune")
}

func TestClickingTheErrorLineRetriesToo(t *testing.T) {
	bad := writeTemp(t, "bad.json", `{"not":"an array"}`)
	h := multi(t, 120, 40, connection.File(bad, ""))
	h.wantSidebar("expected a JSON")
	if err := os.WriteFile(bad, []byte(twoBooksJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	h.clickTreeRow(1) // the error line under the file
	h.wantNoSidebarText("expected a JSON")
	if !strings.HasSuffix(h.sidebarLine(3), " 2") {
		t.Errorf("%q", h.sidebarLine(3))
	}
}

func TestAnObjectThatCannotBeOpenedMarksItsConnection(t *testing.T) {
	h := multi(t, 120, 40, failing{connection.FromSource("flaky", "typesense", 5, nil)})
	h.clickTreeRow(1) // its object
	h.wantSidebar("! server said no")
	if h.m.Bench().Tab() != nil {
		t.Errorf("a failed open must leave the bench alone, got %q", h.openTitle())
	}
}

func TestAutoOpenHappensOnce(t *testing.T) {
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	h := multi(t, 120, 40, a)
	x, _ := h.find("×")
	h.click(x, h.geo().TabBarY)
	h.deliver(sidebar.ObjectsMsg{UID: h.m.Tree().UID(0), Objects: []connection.Object{{Name: "a.csv", Count: 3}}})
	if h.m.Bench().Tab() != nil {
		t.Error("a second listing must not reopen what was closed")
	}
}

func TestWithoutOpenFirstNothingOpensByItself(t *testing.T) {
	h := &harness{t: t, m: New(Options{Connections: files(t)})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.run(h.m.Init())
	if h.m.Bench().Tab() != nil {
		t.Error("nothing should open without OpenFirst")
	}
	h.wantText("All keys and mouse gestures")
	h.wantSidebar("people.csv")
}

func TestTheWheelOverTheSidebarScrollsTheList(t *testing.T) {
	names := make([]connection.Object, 60)
	for i := range names {
		names[i] = connection.Object{Name: fmt.Sprintf("collection_%02d", i), Count: i}
	}
	h := multi(t, 120, 30, &listing{name: "big", objs: names})
	sb := h.m.Shell().Rects().Sidebar
	h.deliver(tea.MouseWheelMsg{X: sb.Min.X + 5, Y: 10, Button: tea.MouseWheelDown})
	if h.m.Tree().Offset() != 3 {
		t.Errorf("the list should scroll: offset %d", h.m.Tree().Offset())
	}
	h.deliver(tea.MouseWheelMsg{X: h.geo().TableX + 20, Y: 10, Button: tea.MouseWheelDown})
	if h.m.Tree().Offset() != 3 {
		t.Error("the wheel over the bench must not scroll the list")
	}
}

// listing is a saved connection with a fixed list of objects that cannot be opened.
type listing struct {
	name  string
	objs  []connection.Object
	calls *int // listings made, when a test wants to count them
}

func (l *listing) Name() string { return l.name }
func (l *listing) Kind() string { return "typesense" }
func (l *listing) Objects(context.Context) ([]connection.Object, error) {
	if l.calls != nil {
		*l.calls++
	}
	return l.objs, nil
}
func (l *listing) Open(context.Context, connection.Object) (source.Source, error) {
	return nil, errors.New("not openable")
}

func TestAWorkbenchKeepsItsStateWhileAwayFromIt(t *testing.T) {
	h := multi(t, 120, 40, server(t, "typesense prod", "books", "authors"))
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1)
	h.key("a")
	h.key("enter")
	h.toConnections()
	h.wantSidebar("typesense prod")
	h.wantNoText("/ filter")
	h.toBench(0)
	if h.m.Tree().Filter() != "a" {
		t.Errorf("the filter was lost: %q", h.m.Tree().Filter())
	}
}

func TestHomesKeysDoNotReachTheWorkbench(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.click(10, 30)
	h.key("j")
	h.key("enter")
	h.toBench(0)
	if h.openTitle() != "people.csv" || h.m.Tree().Cursor() != 0 {
		t.Error("keys at home must not reach a workbench")
	}
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q still quits")
	}
}

// openable is a listing whose objects can be opened.
type openable struct {
	*listing
	src source.Source
}

func (o openable) Open(context.Context, connection.Object) (source.Source, error) { return o.src, nil }

func fakeSource(t *testing.T) source.Source {
	t.Helper()
	src, err := connection.File(writeTemp(t, "x.csv", threePeopleCSV), "").Open(context.Background(), connection.Object{Name: "x.csv"})
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestHoveringTheListChangesColourOnly(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	before := h.m.View().Content
	x, y := h.treeRowXY(1)
	h.motion(x, y)
	hovered := h.m.View().Content
	if hovered == before || ansi.Strip(hovered) != ansi.Strip(before) {
		t.Error("hover should recolour a row and move nothing")
	}
	h.motion(100, 20)
	if h.m.View().Content != before {
		t.Error("leaving the sidebar removes the hover")
	}
}

func TestNoServerIsContactedUntilTheUserOpensIt(t *testing.T) {
	calls := 0
	srv := openable{listing: &listing{name: "prod", objs: []connection.Object{{Name: "books", Count: 3}}, calls: &calls}, src: fakeSource(t)}
	f := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	h := &harness{t: t, m: New(Options{Connections: []connection.Connection{srv, f}, PageSize: 100, OpenFirst: true})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.run(h.m.Init())
	h.toConnections()
	if calls != 0 {
		t.Fatalf("launching connected to the server (%d)", calls)
	}
	l := h.m.List()
	h.click(10, l.RowY(0)) // opening its workbench is what connects
	if calls != 1 || h.m.Current() != 1 {
		t.Errorf("one connection after opening it, got %d (workbench %d)", calls, h.m.Current())
	}
	h.wantSidebar("books")
	// Picking it again goes to the same workbench without reconnecting.
	h.toConnections()
	h.click(10, h.m.List().RowY(0))
	if calls != 1 || len(h.m.Workbenches()) != 2 {
		t.Errorf("%d listings, %v", calls, h.m.Workbenches())
	}
}

func TestSameNamedCollectionsOfTwoServersStayInTheirOwnWorkbench(t *testing.T) {
	h := multi(t, 140, 30, server(t, "prod", "books"), server(t, "staging", "books"))
	h.clickTreeRow(1)
	h.toBench(1)
	h.clickTreeRow(1)
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatalf("%d tabs", len(h.m.Bench().Tabs()))
	}
	h.wantNoText("books ·")
	h.deliver(tea.MouseMotionMsg{X: h.m.Bench().Geometry().TableX + 4, Y: h.m.Bench().Geometry().TabBarY})
	h.wantText("staging : books")
}

func TestDraggingWithTheMouseSelectsLikeV(t *testing.T) {
	h := start(t, fake.New(1000), 120, 40)
	g := h.geo()
	x0, y0 := g.TableX+12, g.TableTop+2
	h.click(x0, y0)
	if h.tab().Table().Selecting() {
		t.Fatal("a plain click selects nothing")
	}
	h.deliver(tea.MouseMotionMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	if h.tab().Table().Selecting() {
		t.Error("moving within the pressed cell selects nothing")
	}
	h.deliver(tea.MouseMotionMsg{X: x0 + 25, Y: y0 + 3, Button: tea.MouseLeft})
	h.deliver(tea.MouseReleaseMsg{X: x0 + 25, Y: y0 + 3, Button: tea.MouseLeft})
	rows, cols, ok := h.tab().Table().Selection()
	if !ok || rows[1]-rows[0] != 3 || cols[1] <= cols[0] {
		t.Fatalf("dragging down and right selects a rectangle: rows %v cols %v ok %v", rows, cols, ok)
	}
	// The selection stays after the button is up, and further motion no longer extends it.
	h.deliver(tea.MouseMotionMsg{X: x0, Y: y0 + 8})
	if r2, _, _ := h.tab().Table().Selection(); r2 != rows {
		t.Errorf("motion without the button leaves it alone: %v -> %v", rows, r2)
	}
	h.key("esc")
	if h.tab().Table().Selecting() {
		t.Error("esc ends it, as with v")
	}
}
