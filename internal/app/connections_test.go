package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/sidebar"
)

// toConnections goes home, where the saved connections are.
func (h *harness) toConnections() {
	h.t.Helper()
	h.toBench(rail.Home)
}

// toBench shows a workbench (or home) by its rail entry.
func (h *harness) toBench(i int) {
	h.t.Helper()
	if h.m.Current() == i && h.m.Shell().Visible() {
		return // clicking the current one would collapse the sidebar
	}
	h.click(1, h.m.Rail().GlyphY(i))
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

// editListRow opens the settings of row i, by the pencil at its right end.
func (h *harness) editListRow(i int) {
	h.t.Helper()
	l := h.m.List()
	h.click(l.PencilX(), l.RowY(i))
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
	h.wantText("kept.csv")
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
	h.editListRow(0)
	if !h.m.FormOpen() || h.m.Form().Adding() {
		t.Fatal("the saved connection opens its settings")
	}
	if !strings.Contains(h.m.Form().Path(), "kept.csv") {
		t.Errorf("the form belongs to the saved connection, not to row 0 of the whole list: %q", h.m.Form().Path())
	}
	// And every file still has its workbench.
	h.key("esc")
	if got := strings.Join(h.m.Workbenches(), " "); got != "people.csv books.json generated rows kept.csv" {
		t.Errorf("%q", got)
	}
}

func (h *harness) sidebarLines() []string { return strings.Split(h.sidebarText(), "\n") }

func TestAnEmptyConnectionsViewSaysSo(t *testing.T) {
	h := multi(t, 120, 40, files(t)...)
	h.toConnections()
	h.wantText("no saved connections yet")
	h.wantText("click + to add one")
}

func TestAddingAFileFromTheFormOpensAWorkbench(t *testing.T) {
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
	// A file is a one-off: it gets a workbench of its own, which opens it.
	if h.m.Current() != 2 || h.openTitle() != "cities.csv" {
		t.Fatalf("workbench %d, open %q", h.m.Current(), h.openTitle())
	}
	h.wantSidebar("cities.csv")
	h.wantNoSidebarText("people.csv")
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
	h.wantText(noSuchFile("/no/such/file.csv"))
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
	h.click(1, h.m.Rail().GlyphY(0))
	if h.m.FormOpen() {
		t.Error("a click outside closes the form")
	}
	if h.m.Current() != rail.Home {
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
	h.editListRow(0)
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
	// The form builds a file, which is a one-off: it replaces the saved connection,
	// in a fresh workbench that shows the new file and none of the old one's tabs.
	if len(h.m.Connections()) != 1 || h.m.Connections()[0].Name() != "b.csv" {
		t.Fatalf("replaced, not added: %v", h.m.Connections())
	}
	if got := strings.Join(h.m.Workbenches(), " "); got != "b.csv" {
		t.Fatalf("workbenches %q", got)
	}
	if len(h.m.Bench().Tabs()) != 1 || h.openTitle() != "b.csv" {
		t.Errorf("a.csv's tab is gone and b.csv shows: %q", h.openTitle())
	}
}

func TestRemovingASavedConnectionClosesItsWorkbenchOnly(t *testing.T) {
	a := newFile(t, "a.csv", "id\n1\n2\n")
	b := newFile(t, "b.csv", "id\n7\n8\n")
	h := multi(t, 140, 40, newSaved(a), newSaved(b)) // neither opens a table by itself
	h.clickTreeRow(1)                                // a.csv
	h.toBench(1)
	h.clickTreeRow(1) // b.csv
	h.toConnections()
	h.editListRow(0) // remove a
	h.formButton("Remove")
	if h.m.FormOpen() || len(h.m.Connections()) != 1 {
		t.Fatalf("removed: %d connections", len(h.m.Connections()))
	}
	if got := strings.Join(h.m.Workbenches(), " "); got != "b.csv" || h.m.Current() != rail.Home {
		t.Fatalf("workbenches %q, current %d", got, h.m.Current())
	}
	h.toBench(0)
	if len(h.m.Bench().Tabs()) != 1 || h.openTitle() != "b.csv" {
		t.Fatalf("b keeps its tab: %q", h.openTitle())
	}
	h.toConnections()
	h.editListRow(0)
	h.formButton("Remove")
	h.wantText("no saved connections yet")
	h.wantText("All keys and mouse gestures")
	if len(h.m.Workbenches()) != 0 {
		t.Errorf("%v", h.m.Workbenches())
	}
}

func TestAnAnswerForAClosedWorkbenchIsIgnored(t *testing.T) {
	// A listing that is still on its way when its workbench is closed must not land
	// on another one.
	h := multi(t, 120, 40, newSaved(newFile(t, "a.csv", "id\n1\n")), newSaved(newFile(t, "b.csv", "id\n2\n")))
	stale := h.m.Tree().UID(0)
	h.toConnections()
	h.editListRow(0)
	h.formButton("Remove")
	h.toBench(0)
	if h.m.Tree().UID(0) == stale {
		t.Fatal("identities are not reused")
	}
	rows := h.m.Tree().RowCount()
	h.deliver(sidebarObjects(stale, 0, "ghost.csv"))
	h.wantNoSidebarText("ghost.csv")
	if h.m.Tree().RowCount() != rows {
		t.Error("the stale answer changed the list")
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
	h.wantText("All keys and mouse gestures")
	h.toConnections() // already home
	h.wantText("no saved connections yet")
	h.key("q")
	h.key("q") // the first only asks; the second quits
	if !h.quit {
		t.Error("q still quits")
	}
}

// noSuchFile is what this system says about opening a path that is not there.
func noSuchFile(path string) string {
	_, err := os.Open(path)
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return "(the path exists)"
	}
	return pe.Err.Error()
}
