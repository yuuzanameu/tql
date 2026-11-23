package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"tql/internal/connection"
	"tql/internal/rail"
	"tql/internal/sidebar"
)

// toConnections shows the Connections view.
func (h *harness) toConnections() {
	h.t.Helper()
	h.click(1, rail.GlyphY(rail.Connections))
}

func (h *harness) clickListRow(i int) {
	h.t.Helper()
	l := h.m.List()
	y := l.RowY(i)
	if y < 0 {
		h.t.Fatalf("row %d is not visible", i)
	}
	h.click(h.m.Shell().Rects().Sidebar.Min.X+4, y)
}

func (h *harness) clickPlus() {
	h.t.Helper()
	b := h.m.List().AddButton()
	h.click(b.Min.X+1, b.Min.Y)
}

// formButton clicks the form's button with this label.
func (h *harness) formButton(label string) {
	h.t.Helper()
	x, y := h.find("  " + label + "  ") // the button's own padding, not a word in the path above it
	h.click(x+2, y)
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.deliver(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func newFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// saved is a saved connection, as a server will be: not a one-off, so it is listed
// in the Connections view and can be edited there. Underneath it is a file, which
// is all that can be built without a server.
type saved struct {
	connection.Connection
	path, format string
}

func (s saved) Kind() string               { return "saved" }
func (s saved) Settings() (string, string) { return s.path, s.format }
func newSaved(path string) saved           { return saved{connection.File(path, ""), path, ""} }

func TestTheConnectionsViewListsOnlySavedConnections(t *testing.T) {
	conns := append(files(t), connection.Generated(50, 3, 0), newSaved(newFile(t, "kept.csv", "id\n1\n")))
	h := multi(t, 120, 40, conns...)
	h.toConnections()
	h.wantText("kept.csv")
	h.wantText("saved")
	if h.m.List().Len() != 1 {
		t.Errorf("one saved connection, %d listed", h.m.List().Len())
	}
	for _, name := range []string{"people.csv", "books.json", "generated"} {
		for _, l := range h.sidebarLines() {
			if strings.Contains(l, name) {
				t.Errorf("%s is a one-off: it belongs in Tables, not here:\n%s", name, h.sidebarText())
			}
		}
	}
	// Clicking the saved one edits connection 3, whatever row it is on the list.
	h.clickListRow(0)
	if !h.m.FormOpen() || h.m.Form().Adding() {
		t.Fatal("the saved connection opens its settings")
	}
	if !strings.Contains(h.m.Form().Path(), "kept.csv") {
		t.Errorf("the form belongs to the saved connection, not to row 0 of the whole list: %q", h.m.Form().Path())
	}
	// And the Tables view still has every file.
	h.key("esc")
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantSidebar("people.csv")
	h.wantSidebar("books.json")
}

func (h *harness) sidebarLines() []string { return strings.Split(h.sidebarText(), "\n") }

func TestAnEmptyConnectionsViewSaysSo(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.wantText("no saved connections yet")
	h.wantText("click + to add one")
}

func TestAddingAFileFromTheFormListsItInTables(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.clickPlus()
	if !h.m.FormOpen() {
		t.Fatal("+ opens the form")
	}
	h.wantText("Add connection")
	h.typeText(newFile(t, "cities.csv", "name,pop\nlima,10\noslo,1\n"))
	h.key("enter")
	if h.m.FormOpen() {
		t.Fatalf("saved, the form closes: %q", h.m.Form().Err())
	}
	if len(h.m.Connections()) != 3 {
		t.Fatalf("%d connections", len(h.m.Connections()))
	}
	// A file is a one-off: the sidebar switches to Tables, where it is listed, so
	// the user is not left looking at an empty Connections list.
	if h.m.Rail().Current != rail.Tables {
		t.Fatal("after adding a file the sidebar shows the Tables view")
	}
	h.wantSidebar("cities.csv")
	h.clickTreeRow(2)
	if h.openTitle() != "cities.csv" {
		t.Fatalf("opened %q", h.openTitle())
	}
	h.wantText("lima")
}

func TestAProblemStaysInTheFormUntilFixed(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.clickPlus()
	h.key("enter")
	h.wantText("enter the path of a file")
	h.typeText("/no/such/file.csv")
	h.key("enter")
	h.wantText("no such file")
	if !h.m.FormOpen() || len(h.m.Connections()) != 2 {
		t.Error("nothing was added")
	}
}

func TestTheFormIsModalAndAClickOutsideClosesIt(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.clickPlus()
	h.typeText("q?r") // letters, not commands
	if h.quit || h.m.HelpOpen() {
		t.Fatal("q and ? are text inside the form")
	}
	if h.m.Form().Path() != "q?r" {
		t.Errorf("typed %q", h.m.Form().Path())
	}
	// A click inside the box, on nothing in particular, keeps it open.
	x, y := h.find("Add connection")
	h.click(x+3, y)
	if !h.m.FormOpen() {
		t.Error("clicking the form's own text must not close it")
	}
	// Anywhere outside closes it, and the click goes no further (the rail stays put).
	h.click(1, rail.GlyphY(rail.Tables))
	if h.m.FormOpen() {
		t.Error("a click outside closes the form")
	}
	if h.m.Rail().Current != rail.Connections {
		t.Error("that click only closed the form: it did not also switch the rail")
	}
	for _, spot := range [][2]int{{100, 30}, {60, 1}} {
		h.clickPlus()
		h.click(spot[0], spot[1])
		if h.m.FormOpen() {
			t.Errorf("click at %v should close the form", spot)
		}
	}
	h.clickPlus()
	h.key("esc")
	if h.m.FormOpen() {
		t.Error("esc closes it")
	}
	h.clickPlus()
	h.formButton("Cancel")
	if h.m.FormOpen() {
		t.Error("Cancel closes it")
	}
	h.clickPlus()
	h.press('c', tea.ModCtrl)
	if h.quit || h.m.FormOpen() {
		t.Error("ctrl+c is escape in the form: it closes it")
	}
}

func TestEditingASavedConnectionReplacesItAndClosesItsTabs(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n2\n3\n")
	b := newFile(t, "b.csv", "id\n7\n8\n")
	h := multi(t, 120, 40, newSaved(a))
	h.clickTreeRow(1) // its object: a.csv
	if len(h.m.Bench().Tabs()) != 1 {
		t.Fatalf("a tab for a.csv: %d", len(h.m.Bench().Tabs()))
	}
	h.toConnections()
	h.clickListRow(0)
	h.wantText("Edit connection")
	if h.m.Form().Path() != a {
		t.Fatalf("prefilled with %q", h.m.Form().Path())
	}
	for range len(a) {
		h.deliver(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	h.typeText(b)
	h.key("enter")
	if h.m.FormOpen() {
		t.Fatalf("saved: %q", h.m.Form().Err())
	}
	// The form builds a file, which is a one-off: it replaces the saved connection
	// and moves to the Tables view, where files live.
	if len(h.m.Connections()) != 1 || h.m.Connections()[0].Name() != "b.csv" {
		t.Fatalf("replaced, not added: %v", h.m.Connections())
	}
	if len(h.m.Bench().Tabs()) != 0 {
		t.Error("a.csv's tab is closed: it no longer exists")
	}
}

func TestRemovingASavedConnectionFixesEverythingThatPointedAtIt(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n2\n")
	b := newFile(t, "b.csv", "id\n7\n8\n")
	h := multi(t, 140, 40, newSaved(a), newSaved(b)) // saved 0 and 1, neither opens by itself
	h.clickTreeRow(1)                                // a.csv
	h.clickTreeRow(3)                                // b.csv (its connection is row 2)
	if len(h.m.Bench().Tabs()) != 2 {
		t.Fatalf("%d tabs", len(h.m.Bench().Tabs()))
	}
	h.toConnections()
	h.clickListRow(0) // remove a
	h.formButton("Remove")
	if h.m.FormOpen() || len(h.m.Connections()) != 1 {
		t.Fatalf("removed: %d connections", len(h.m.Connections()))
	}
	tabs := h.m.Bench().Tabs()
	if len(tabs) != 1 || tabs[0].Title() != "saved : b.csv" && tabs[0].Title() != "b.csv" {
		t.Fatalf("only b's tab remains, got %d (%q)", len(tabs), tabs[0].Title())
	}
	// b is now connection 0, and its tab still knows which object it shows:
	// clicking it in the sidebar activates that tab instead of opening a duplicate.
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantNoSidebarText("a.csv")
	h.clickTreeRow(1)
	if len(h.m.Bench().Tabs()) != 1 {
		t.Errorf("no duplicate tab after the indexes shifted: %d", len(h.m.Bench().Tabs()))
	}
	h.toConnections()
	h.clickListRow(0)
	h.formButton("Remove")
	h.wantText("no saved connections yet")
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantText("Nothing open")
}

func TestAnAnswerForARemovedConnectionIsIgnored(t *testing.T) {
	// A listing that is still on its way when its connection is removed must not
	// land on the connection that took its place.
	h := multi(t, 120, 40, newSaved(newFile(t, "a.csv", "id\n1\n")), newSaved(newFile(t, "b.csv", "id\n2\n")))
	staleUID := h.m.Tree().UID(0)
	h.toConnections()
	h.clickListRow(0)
	h.formButton("Remove") // b is now connection 0, with its own identity
	if h.m.Tree().UID(0) == staleUID {
		t.Fatalf("identities are not reused: stale %d, now %d, conns %d, form %v", staleUID, h.m.Tree().UID(0), len(h.m.Connections()), h.m.FormOpen())
	}
	rows := h.m.Tree().RowCount()
	h.deliver(sidebarObjects(staleUID, 0, "ghost.csv"))
	h.click(1, rail.GlyphY(rail.Tables))
	h.wantNoSidebarText("ghost.csv")
	if h.m.Tree().RowCount() != rows {
		t.Error("the stale answer changed the list")
	}
	if l := h.m.listed[0]; l == nil || len(l.Objects) == 0 || l.Objects[0].Name == "ghost.csv" {
		t.Error("the shell's own record of listings must not take the stale answer either")
	}
}

func TestTheFormFitsANarrowTerminal(t *testing.T) {
	h := multi(t, 52, 20, files(t)...)
	h.toConnections()
	h.clickPlus()
	for _, l := range h.screen() {
		if len([]rune(l)) > 52 {
			t.Fatalf("line wider than the terminal: %q", l)
		}
	}
	h.wantText("Add connection")
	h.wantText("Cancel")
}

func sidebarObjects(uid, conn int, name string) tea.Msg {
	return sidebar.ObjectsMsg{UID: uid, Conn: conn, Objects: []connection.Object{{Name: name, Count: 1}}}
}

func TestTheAppOpensEmptyWithNoFiles(t *testing.T) {
	h := multi(t, 120, 40)
	h.wantText("Nothing open")
	h.toConnections()
	h.wantText("no saved connections yet")
	h.click(1, rail.GlyphY(rail.Tables))
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q still quits")
	}
}
