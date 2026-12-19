package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/workspace"
)

// spaces is a folder of workspaces, each with the given file.
func spaces(t *testing.T, files map[string]string) workspace.Dir {
	t.Helper()
	d := workspace.Dir{Path: t.TempDir()}
	for name, content := range files {
		if err := d.Create(name); err != nil {
			t.Fatal(err)
		}
		if content != "" {
			if err := os.WriteFile(d.Store(name).Path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return d
}

const oneServer = "colour = 'red'\n[[connection]]\nname = 'search'\nkind = 'typesense'\nhost = '127.0.0.1'\nport = 1\napi_key = 'k'\n"

func inSpaces(t *testing.T, o Options) *harness {
	t.Helper()
	o.OpenFirst = true
	h := &harness{t: t, m: New(o)}
	h.deliver(tea.WindowSizeMsg{Width: 130, Height: 36})
	h.run(h.m.Init())
	return h
}

// goTo switches workspace by the keyboard.
func (h *harness) goTo(name string) {
	h.t.Helper()
	h.press('k', tea.ModCtrl)
	for range 10 {
		h.press(tea.KeyUp, 0)
	}
	for i, n := range h.m.WorkspaceNames() {
		if n == name {
			for range i {
				h.press(tea.KeyDown, 0)
			}
			h.press(tea.KeyEnter, 0)
			return
		}
	}
	h.t.Fatalf("no workspace %q in %v", name, h.m.WorkspaceNames())
}

// bottom is the sidebar's last line.
func (h *harness) bottom() (text string, x, y int) {
	r := h.m.Shell().Rects().Sidebar
	return h.sidebarLine(r.Max.Y - 1), r.Min.X + 4, r.Max.Y - 1
}

func TestTheWorkspaceIsNamedAtTheBottomOfTheSidebar(t *testing.T) {
	h := inSpaces(t, Options{Workspaces: workspace.Dir{Path: t.TempDir()}, Connections: files(t)[:1]})
	_, x, y := h.bottom() // the connection, under its workspace
	if line := h.sidebarLine(y - 1); !strings.Contains(line, "default") {
		t.Fatalf("%q", line)
	}
	h.click(x, y)
	h.wantText("Workspaces")
}

// cross clicks the × of the switcher's row for a workspace.
func (h *harness) cross(name string) {
	h.t.Helper()
	for y, l := range h.screen() {
		if i := strings.LastIndex(l, "×"); i >= 0 && (strings.Contains(l, "○ "+name) || strings.Contains(l, "● "+name)) {
			h.click(len([]rune(l[:i])), y)
			return
		}
	}
	h.t.Fatalf("no × for %q:\n%s", name, h.text())
}

func TestDeletingAWorkspaceAsksAndThenRemovesTheFolder(t *testing.T) {
	d := spaces(t, map[string]string{"prod": oneServer})
	h := inSpaces(t, Options{Workspaces: d, Workspace: "prod"})
	h.click(10, h.m.List().RowY(0))
	folder := filepath.Join(d.Path, "prod")
	h.press('k', tea.ModCtrl)
	h.cross("prod")
	h.wantText("Delete “prod”?")
	// No key deletes, and saying no leaves it.
	h.press(tea.KeyEnter, 0)
	h.key("y")
	h.press(tea.KeyEscape, 0)
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("still there", err)
	}
	h.cross("prod")
	x, y := h.find("  Cancel  ")
	h.click(x+3, y)
	if _, err := os.Stat(folder); err != nil {
		t.Fatal("cancelled", err)
	}
	h.cross("prod")
	x, y = h.find("  Delete  ")
	h.click(x+3, y)
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("gone for good", err, h.text())
	}
	if h.m.Workspace() != "default" || strings.Join(h.m.WorkspaceNames(), ",") != "default" {
		t.Errorf("%q %v", h.m.Workspace(), h.m.WorkspaceNames())
	}
	// default has no ×.
	for _, l := range h.screen() {
		if i := strings.Index(l, "│ ● default"); i >= 0 && strings.Contains(l[i:], "×") {
			t.Errorf("%q", l)
		}
	}
}

func TestMakingAWorkspaceFromTheSwitcher(t *testing.T) {
	d := workspace.Dir{Path: t.TempDir()}
	h := inSpaces(t, Options{Workspaces: d})
	h.press('k', tea.ModCtrl)
	h.press(tea.KeyDown, 0)
	h.press(tea.KeyEnter, 0) // + new workspace
	h.typeText("Default")
	h.press(tea.KeyEnter, 0)
	h.wantText("taken by the default")
	h.press('u', tea.ModCtrl)
	h.press(tea.KeyBackspace, 0)
	for range 12 {
		h.press(tea.KeyBackspace, 0)
	}
	h.typeText("acme q") // q is a letter here
	h.press(tea.KeyEnter, 0)
	if _, err := os.Stat(filepath.Join(d.Path, "acme q", "workspace.toml")); err != nil {
		t.Fatal(err, h.text())
	}
	if line, _, _ := h.bottom(); h.m.Workspace() != "acme q" || !strings.Contains(line, "acme q") { // home: one line
		t.Errorf("in %q", h.m.Workspace())
	}
	h.wantText("no saved connections yet")
}

func TestSwitchingKeepsEverythingAndHidesTheRest(t *testing.T) {
	d := spaces(t, map[string]string{"prod": oneServer})
	h := inSpaces(t, Options{Workspaces: d, Connections: files(t)[:1]})
	if h.m.Workspace() != "default" || h.openTitle() != "people.csv" {
		t.Fatal(h.m.Workspace(), h.openTitle())
	}
	h.goTo("prod")
	if len(h.m.Workbenches()) != 0 || h.m.Current() != rail.Home {
		t.Fatal(h.m.Workbenches())
	}
	h.wantSidebar("search")
	h.wantNoText("people.csv")
	h.press(tea.KeyPgDown, tea.ModCtrl) // nothing of the other workspace is in reach
	h.press('1', tea.ModAlt)
	h.wantNoText("people.csv")
	h.goTo("default")
	if h.openTitle() != "people.csv" {
		t.Errorf("as it was left: %q", h.openTitle())
	}
	// The line at the bottom of the sidebar opens the switcher too.
	_, x, y := h.bottom()
	h.click(x, y)
	h.wantText("Workspaces")
	h.click(100, 30) // outside closes it
	h.wantNoText("enter switches")
}

func TestARenamedFolderIsPickedUpWithWhatWasOpenInIt(t *testing.T) {
	d := spaces(t, map[string]string{"prod": oneServer})
	h := inSpaces(t, Options{Workspaces: d, Workspace: "prod"})
	h.click(10, h.m.List().RowY(0))
	if len(h.m.Workbenches()) != 1 {
		t.Fatal(h.m.Workbenches())
	}
	if err := os.Rename(filepath.Join(d.Path, "prod"), filepath.Join(d.Path, "live")); err != nil {
		t.Fatal(err)
	}
	h.press('k', tea.ModCtrl)
	if h.m.Workspace() != "live" || strings.Join(h.m.WorkspaceNames(), ",") != "default,live" || len(h.m.Workbenches()) != 1 {
		t.Errorf("%q %v %v", h.m.Workspace(), h.m.WorkspaceNames(), h.m.Workbenches())
	}
}

func TestHandEditsAreReadWhenNothingIsOpenAndABrokenFileSaysWhy(t *testing.T) {
	d := spaces(t, map[string]string{"prod": oneServer, "bad": "colr = 'x'\n"})
	h := inSpaces(t, Options{Workspaces: d})
	h.goTo("bad")
	h.wantText("bad/workspace.toml: unknown setting")
	if h.m.Workspace() != "default" {
		t.Error("stays where it was")
	}
	h.press(tea.KeyEscape, 0)
	h.goTo("prod")
	h.wantSidebar("search")
	h.goTo("default")
	edited := strings.Replace(oneServer, "'search'", "'renamed'", 1)
	_ = os.WriteFile(d.Store("prod").Path, []byte(edited), 0o600)
	h.goTo("prod")
	h.wantSidebar("renamed")
}

func TestConnectionsAddedInAWorkspaceAreSavedInIt(t *testing.T) {
	d := spaces(t, map[string]string{"prod": ""})
	h := inSpaces(t, Options{Workspaces: d, Workspace: "prod"})
	h.press('n', tea.ModCtrl)
	x, y := h.find("○ typesense")
	h.click(x+1, y)
	h.typeText("mine")
	h.press(tea.KeyDown, 0)
	h.typeText("127.0.0.1")
	h.press(tea.KeyDown, 0)
	h.typeText("1")
	h.press(tea.KeyDown, 0)
	h.press(tea.KeyDown, 0)
	h.typeText("k")
	h.press(tea.KeyEnter, 0)
	text, _ := os.ReadFile(d.Store("prod").Path)
	if !strings.Contains(string(text), `"mine"`) {
		t.Fatalf("not saved: %s\n%s", text, h.text())
	}
	h.goTo("default")
	h.wantNoText("mine")
}

func TestAProtectedWorkspaceAsksBeforeDestroying(t *testing.T) {
	q := newQueryConn("prod")
	h := inSpaces(t, Options{Connections: nil, Protected: true})
	h.m.conns = append(h.m.conns, q)
	h.run(h.m.openWorkbench(0, -1))
	openQuery(t, h)
	typeInto(h, "delete from t")
	ctrlEnter(h)
	if len(q.runs) != 0 {
		t.Fatal("it asks first")
	}
	h.wantText("protected workspace: this has DELETE")
	typeInto(h, " ")
	ctrlEnter(h) // the text changed: it asks again
	if len(q.runs) != 0 {
		t.Fatal("asks again")
	}
	ctrlEnter(h)
	if len(q.runs) != 1 {
		t.Fatalf("the second press runs it: %v", q.runs)
	}
}

func TestTheConnectionIsNamedUnderItsWorkspace(t *testing.T) {
	d := spaces(t, map[string]string{"prod": oneServer})
	h := inSpaces(t, Options{Workspaces: d, Workspace: "prod"})
	if line, _, _ := h.bottom(); !strings.Contains(line, "prod") {
		t.Fatalf("home has only the workspace: %q", line)
	}
	h.click(10, h.m.List().RowY(0))
	name := h.m.Workbenches()[0]
	line, x, y := h.bottom()
	if !strings.HasPrefix(line, "     "+name) || !strings.Contains(h.sidebarLine(y-1), "prod") {
		t.Fatalf("%q under %q", line, h.sidebarLine(y-1))
	}
	h.click(x, y) // the whole block opens the switcher
	h.wantText("Workspaces")
}

func TestTheWorkspaceOnScreenIsRemembered(t *testing.T) {
	d := spaces(t, map[string]string{"prod": ""})
	var last string
	h := inSpaces(t, Options{Workspaces: d, Workspace: "prod", Remember: func(n string) { last = n }})
	if last != "prod" {
		t.Fatalf("where it started: %q", last)
	}
	h.press('k', tea.ModCtrl)
	h.key("up")
	h.press(tea.KeyEnter, 0)
	if h.m.Workspace() != "default" || last != "default" {
		t.Errorf("on %q, remembered %q", h.m.Workspace(), last)
	}
	// One that has gone means default.
	last = ""
	h = inSpaces(t, Options{Workspaces: d, Workspace: "gone", Remember: func(n string) { last = n }})
	if h.m.Workspace() != "default" || last != "default" {
		t.Errorf("on %q, remembered %q", h.m.Workspace(), last)
	}
}
