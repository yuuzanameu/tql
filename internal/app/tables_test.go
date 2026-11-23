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

	"tql/internal/source/fake"

	"tql/internal/connection"
	"tql/internal/rail"
	"tql/internal/sidebar"
	"tql/internal/source"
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

// expandServers opens every saved connection, which is what connects it: servers
// stay idle until then.
func (h *harness) expandServers() {
	for i, c := range h.m.conns {
		if !connection.OneOff(c) {
			h.run(h.m.tree.Expand(i))
		}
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
	return r.Min.X + 4, r.Min.Y + 3 + i - h.m.Tree().Offset()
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

func TestSeveralFilesAreSingleEntriesWithTheirRowCounts(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	for _, want := range []string{" Tables", "/ filter", "people.csv", "books.json"} {
		h.wantSidebar(want)
	}
	// A file is one line (its name and its row count), not a tree: no chevron, and
	// no second line repeating the name.
	h.wantNoSidebarText("▾")
	h.wantNoSidebarText("▸")
	if n := strings.Count(h.sidebarText(), "people.csv"); n != 1 {
		t.Errorf("people.csv appears %d times in the sidebar, want once", n)
	}
	if h.m.Tree().RowCount() != 2 {
		t.Errorf("two files are two rows, got %d", h.m.Tree().RowCount())
	}
	people, books := h.sidebarLine(3), h.sidebarLine(4)
	if !strings.Contains(people, "people.csv") || !strings.HasSuffix(people, " 3") {
		t.Errorf("people.csv row: %q", people)
	}
	if !strings.Contains(books, "books.json") || !strings.HasSuffix(books, " 2") {
		t.Errorf("books.json row: %q", books)
	}
	// `tql a b` shows the first file at once, and marks it.
	if h.openTitle() != "people.csv" {
		t.Fatalf("the first file opens by itself, got %q", h.openTitle())
	}
	h.wantText("ann")
	if !strings.HasPrefix(people, "▎") || strings.HasPrefix(books, "▎") {
		t.Errorf("only the open file is marked:\n%q\n%q", people, books)
	}
}

func TestSavedConnectionsComeFirstThenTheFiles(t *testing.T) {
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	b := connection.File(writeTemp(t, "b.json", twoBooksJSON), "")
	srv := server(t, "typesense prod", "books", "authors")
	// Given in an awkward order: file, server, file.
	h := multi(t, 120, 40, a, srv, b)

	var got []string
	for y := 3; y < 9; y++ {
		got = append(got, h.sidebarLine(y))
	}
	order := []string{"▾ typesense prod", "books", "authors", "a.csv", "b.json"}
	for i, want := range order {
		if !strings.Contains(got[i], want) {
			t.Fatalf("row %d = %q, want it to contain %q (saved connections first, then files in the order given):\n%s",
				i, got[i], want, strings.Join(got, "\n"))
		}
	}
	// Moving them did not scramble which is which: clicking b.json opens b.json.
	h.click(10, 30)
	h.clickTreeRow(4)
	if h.openTitle() != "b.json" {
		t.Fatalf("clicked the 5th row, opened %q", h.openTitle())
	}
	h.wantText("Dune")
	// And a server's object opens with its own tab label.
	h.click(10, 30)
	h.clickTreeRow(1)
	if h.openTitle() != "books" {
		t.Errorf("opened %q", h.openTitle())
	}
}

func TestAutoOpenIgnoresSavedConnections(t *testing.T) {
	srv := server(t, "typesense prod", "books")
	f := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")

	// A saved connection never opens by itself, even when it is listed first...
	h := multi(t, 120, 40, srv, f)
	if h.openTitle() != "a.csv" {
		t.Errorf("the file given on the command line opens, got %q", h.openTitle())
	}
	// ...and with no file there is nothing to open until the user chooses.
	only := multi(t, 120, 40, server(t, "typesense prod", "books"))
	if only.m.Bench().Tab() != nil {
		t.Errorf("a server alone must not open anything, got %q", only.openTitle())
	}
	only.wantText("Nothing open")
	only.wantSidebar("▾ typesense prod")
}

func TestClickingAFileOpensItInTheBench(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.click(10, 30) // focus the sidebar
	if h.m.Focus() != FocusSidebar {
		t.Fatal("the sidebar should be focused")
	}
	h.clickTreeRow(1) // books.json
	if h.openTitle() != "books.json" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("Dune")
	h.wantText("Emma")
	h.wantNoText("ann") // the old table is gone
	h.wantText("2 rows")
	if h.m.Focus() != FocusSidebar {
		t.Error("a click leaves the keyboard where the pointer is: in the sidebar")
	}
	h.hoverBench()
	if h.m.Focus() != FocusBench {
		t.Error("moving the pointer over the opened table gives it the keyboard")
	}
	if !strings.HasPrefix(h.sidebarLine(4), "▎") || strings.HasPrefix(h.sidebarLine(3), "▎") {
		t.Error("the accent bar should move to books.json")
	}
	h.key("down")
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("the opened table takes keys")
	}
	h.wantText("title")
	h.wantText("pages")
}

func TestSortPaginationAndScrollSurviveSwitchingTabs(t *testing.T) {
	conns := append(files(t), connection.Generated(1000, 0, 0))
	h := multi(t, 140, 40, conns...)
	h.clickTreeRow(2) // generated rows

	if h.openTitle() != "generated rows" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("rows 1–100 of 1,000")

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
	// A local file opened next sorts too, from its own header.
	h.clickTreeRow(0)
	if h.openTitle() != "people.csv" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.clickArrow("name", 0)
	if got := h.order("ann", "bob", "cy"); got != "cy bob ann" {
		t.Errorf("name desc: %s", got)
	}
	// Going back to the paginated one switches to its tab, exactly as it was left:
	// still sorted, still scrolled.
	h.clickTreeRow(2)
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
	h.wantText("Nothing open")
	if strings.HasPrefix(h.sidebarLine(3), "▎") {
		t.Error("nothing is open, so nothing is marked")
	}
	h.clickTreeRow(0) // the sidebar is the way back
	if h.openTitle() != "people.csv" {
		t.Fatalf("reopened %q", h.openTitle())
	}
	h.wantText("ann")
	h.wantNoText("Nothing open")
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
	srv := server(t, "typesense prod", "books", "authors")
	f := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	h := multi(t, 120, 40, srv, f)
	h.wantSidebar("▾ typesense prod")
	h.wantSidebar("books")

	h.clickTreeRow(0)
	h.wantSidebar("▸ typesense prod")
	h.wantNoSidebarText("authors")
	if h.openTitle() != "a.csv" {
		t.Error("collapsing a connection must not close what is open")
	}
	if h.m.Focus() != FocusSidebar {
		t.Error("the click focuses the sidebar")
	}
	h.wantSidebar("a.csv") // the files stay listed
	h.clickTreeRow(0)
	h.wantSidebar("▾ typesense prod")
	h.wantSidebar("authors")
}

func TestTheFilterBox(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1) // the filter box
	if !h.m.Tree().Editing() || h.m.Focus() != FocusSidebar {
		t.Fatal("clicking the box focuses it for typing")
	}
	h.key("b")
	h.key("o")
	h.key("o")
	h.wantSidebar("boo")
	h.wantSidebar("books.json")
	h.wantNoSidebarText("people.csv")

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
	h := multi(t, 120, 40, files(t)...)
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
	h.wantSidebar("people.csv") // everything is listed again
	// Plain backspace still removes one letter.
	h.key("b")
	h.key("o")
	h.deliver(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if h.m.Tree().Filter() != "b" {
		t.Errorf("backspace removes a letter: %q", h.m.Tree().Filter())
	}
}

func TestTheFilterBoxHandsKeysBack(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1)
	h.key("b")
	h.key("enter")
	if h.m.Tree().Editing() {
		t.Fatal("enter ends editing")
	}
	h.wantSidebar("books.json")
	h.wantNoSidebarText("people.csv")
	// Not editing any more: esc clears the filter, and q quits.
	h.key("esc")
	h.wantSidebar("people.csv")
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q quits when the filter is not being edited")
	}
}

func TestOpeningFromTheKeyboard(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.click(10, 30) // focus the sidebar without activating anything
	h.key("j")
	if h.m.Tree().Cursor() != 1 {
		t.Fatalf("cursor %d", h.m.Tree().Cursor())
	}
	h.key("enter")
	if h.openTitle() != "books.json" {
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
	// The app started fine; the failure is a row in the list.
	h.wantSidebar("bad.json")
	h.wantSidebar("expected a JSON")
	if !strings.HasSuffix(h.sidebarLine(3), "!") {
		t.Errorf("the file's own row carries the marker: %q", h.sidebarLine(3))
	}
	// The first file that works is the one shown.
	if h.openTitle() != "good.csv" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("ann")

	// Fix the file and click it: it retries, and then shows its count.
	if err := os.WriteFile(bad, []byte(twoBooksJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	h.clickTreeRow(0)
	h.wantNoSidebarText("expected a JSON")
	if !strings.HasSuffix(h.sidebarLine(3), " 2") {
		t.Fatalf("after the retry bad.json lists its 2 rows: %q", h.sidebarLine(3))
	}
	h.clickTreeRow(0) // and now clicking it opens it
	if h.openTitle() != "bad.json" {
		t.Errorf("opened %q", h.openTitle())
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
	good := connection.File(writeTemp(t, "good.csv", threePeopleCSV), "")
	flaky := failing{connection.FromSource("flaky", "typesense", 5, nil)}
	h := multi(t, 120, 40, good, flaky)
	// The saved connection is listed first: row 0 is flaky, row 1 its object.
	h.clickTreeRow(1)
	h.wantSidebar("! server said no")
	if h.openTitle() != "good.csv" {
		t.Errorf("a failed open must leave the bench alone, got %q", h.openTitle())
	}
}

func TestAutoOpenFollowsTheOrderOfTheArguments(t *testing.T) {
	// Which file opens must not depend on which one happened to load first. The
	// listings are delivered by hand, second connection first.
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	b := connection.File(writeTemp(t, "b.json", twoBooksJSON), "")
	h := &harness{t: t, m: New(Options{Connections: []connection.Connection{a, b}, OpenFirst: true})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})

	h.deliver(sidebar.ObjectsMsg{Conn: 1, Objects: []connection.Object{{Name: "b.json", Count: 2}}})
	if h.m.Bench().Tab() != nil {
		t.Fatal("the second file arrived first, but the first is still loading: wait")
	}
	h.deliver(sidebar.ObjectsMsg{Conn: 0, Objects: []connection.Object{{Name: "a.csv", Count: 3}}})
	if h.openTitle() != "a.csv" {
		t.Fatalf("the first argument opens, got %q", h.openTitle())
	}
	h.deliver(sidebar.ObjectsMsg{Conn: 1, Objects: []connection.Object{{Name: "b.json", Count: 2}}})
	if h.openTitle() != "a.csv" {
		t.Errorf("auto-open happens once: %q", h.openTitle())
	}
}

func TestAutoOpenSkipsAFailedFirstFile(t *testing.T) {
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	b := connection.File(writeTemp(t, "b.json", twoBooksJSON), "")
	h := &harness{t: t, m: New(Options{Connections: []connection.Connection{a, b}, OpenFirst: true})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.deliver(sidebar.ObjectsMsg{Conn: 1, Objects: []connection.Object{{Name: "b.json", Count: 2}}})
	h.deliver(sidebar.ObjectsMsg{Conn: 0, Err: errors.New("broken")})
	if h.openTitle() != "b.json" {
		t.Fatalf("the first file that works opens, got %q", h.openTitle())
	}
}

func TestTheUserChoosingBeatsAutoOpen(t *testing.T) {
	a := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	b := connection.File(writeTemp(t, "b.json", twoBooksJSON), "")
	h := &harness{t: t, m: New(Options{Connections: []connection.Connection{a, b}, OpenFirst: true})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.deliver(sidebar.ObjectsMsg{Conn: 1, Objects: []connection.Object{{Name: "b.json", Count: 2}}})
	h.deliver(sidebar.OpenMsg{Conn: 1, Object: connection.Object{Name: "b.json", Count: 2}}) // the user clicked
	h.deliver(sidebar.ObjectsMsg{Conn: 0, Objects: []connection.Object{{Name: "a.csv", Count: 3}}})
	if h.openTitle() == "a.csv" {
		t.Error("auto-open must not override what the user opened")
	}
}

func TestWithoutOpenFirstNothingOpensByItself(t *testing.T) {
	h := &harness{t: t, m: New(Options{Connections: files(t)})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.run(h.m.Init())
	if h.m.Bench().Tab() != nil {
		t.Error("nothing should open without OpenFirst")
	}
	h.wantText("Nothing open")
	h.wantSidebar("people.csv")
}

func TestTheWheelOverTheSidebarScrollsTheListNotTheTable(t *testing.T) {
	names := make([]connection.Object, 60)
	for i := range names {
		names[i] = connection.Object{Name: fmt.Sprintf("collection_%02d", i), Count: i}
	}
	big := &listing{name: "big", objs: names}
	h := multi(t, 120, 30, big, connection.Generated(1000, 0, 0)) // the generated file opens by itself
	before := h.firstID()
	sb := h.m.Shell().Rects().Sidebar
	h.deliver(tea.MouseWheelMsg{X: sb.Min.X + 5, Y: 10, Button: tea.MouseWheelDown})
	if h.m.Tree().Offset() != 3 {
		t.Errorf("the list should scroll: offset %d", h.m.Tree().Offset())
	}
	if h.firstID() != before {
		t.Error("the table must not scroll")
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

func TestTheListKeepsItsStateWhenTheRailSwitchesViews(t *testing.T) {
	srv := server(t, "typesense prod", "books", "authors")
	f := connection.File(writeTemp(t, "a.csv", threePeopleCSV), "")
	h := multi(t, 120, 40, srv, f)
	h.clickTreeRow(0) // collapse the server
	sb := h.m.Shell().Rects().Sidebar
	h.click(sb.Min.X+5, sb.Min.Y+1)
	h.key("a")
	h.key("enter")

	h.click(1, rail.GlyphY(rail.Connections))
	h.wantText("Connections")
	h.wantText("typesense prod") // the Connections list shows the saved connections
	h.wantNoSidebarText("a.csv") // not the files: those live in the Tables view
	h.wantNoText("/ filter")
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantSidebar("a.csv")
	if h.m.Tree().Filter() != "a" {
		t.Errorf("the filter was lost: %q", h.m.Tree().Filter())
	}
	h.key("esc")
	h.wantSidebar("▸ typesense prod") // still collapsed
}

func TestTheConnectionsPlaceholderTakesNoKeys(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.click(1, rail.GlyphY(rail.Connections))
	h.click(10, 30)
	h.key("j")
	h.key("enter")
	if h.openTitle() != "people.csv" {
		t.Error("keys must not reach the hidden list")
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
	if calls != 0 {
		t.Fatalf("launching connected to the server (%d)", calls)
	}
	h.wantSidebar("prod")
	h.wantSidebar("a.csv") // the file still opens by itself
	h.clickTreeRow(0)      // expanding the server is what connects
	if calls != 1 {
		t.Errorf("one connection after opening it, got %d", calls)
	}
	h.wantSidebar("books")
}

func TestSameNamedCollectionsFromTwoServersAreToldApartAndHoverShowsTheOrigin(t *testing.T) {
	h := multi(t, 140, 30, server(t, "prod", "books"), server(t, "staging", "books"))
	h.clickTreeRow(1) // prod: books
	h.clickTreeRow(3) // staging: books
	if n := len(h.m.Bench().Tabs()); n != 2 {
		t.Fatalf("%d tabs", n)
	}
	h.wantText("books · prod")
	h.wantText("books · staging")
	h.deliver(tea.MouseMotionMsg{X: h.m.Bench().Geometry().TableX + 4, Y: h.m.Bench().Geometry().TabBarY})
	h.wantText("prod : books")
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
