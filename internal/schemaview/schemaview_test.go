package schemaview

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
)

func structure() source.Structure {
	return source.Structure{Sections: []source.Section{{
		Name:    "Columns",
		Columns: []string{"Name", "Type", "Nullable", "Default", "Primary"},
		Rows: [][]source.Value{
			{{Text: "id"}, {Text: "uuid"}, source.Mark(false), {Text: "uuidv7()"}, source.Mark(true)},
			{{Text: "deleted_at"}, {Text: "timestamptz(6)"}, source.Mark(true), {Null: true}, source.Mark(false)},
		},
	}, {
		Name: "Indexes", Columns: []string{"Name"}, Rows: [][]source.Value{{{Text: "users_pkey"}}},
	}}}
}

func ready() Model {
	m := New(keymap.Default())
	m.SetRect(image.Rect(5, 2, 85, 14))
	m.SetStructure(structure())
	return m
}

func screen(m Model) string { return ansi.Strip(m.View()) }

func TestItDrawsTheStripTheHeadingsAndTheRows(t *testing.T) {
	m := ready()
	s := screen(m)
	for _, want := range []string{"Columns", "Indexes", "Name", "Type", "Nullable", "Default", "Primary", "id", "uuidv7()", "timestamptz(6)", "✓", "(NULL)"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q missing:\n%s", want, s)
		}
	}
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 12 {
		t.Fatalf("exactly its height: %d", len(lines))
	}
	for i, l := range lines {
		if ansi.StringWidth(l) != 80 {
			t.Errorf("line %d is %d wide, want 80", i, ansi.StringWidth(l))
		}
	}
	if m.Summary() != "2 columns" {
		t.Errorf("the footer's summary: %q", m.Summary())
	}
}

func TestLoadingAndErrorsAreSaidInThePanel(t *testing.T) {
	m := New(keymap.Default())
	m.SetRect(image.Rect(0, 0, 60, 10))
	m.SetLoading()
	if !strings.Contains(screen(m), "loading the structure") || m.State() != Loading {
		t.Errorf("loading:\n%s", screen(m))
	}
	m.SetError(errString("permission denied for table x"))
	if s := screen(m); !strings.Contains(s, "permission denied for table x") || !strings.Contains(s, "r: retry") || m.State() != Failed {
		t.Errorf("failed:\n%s", s)
	}
	if !strings.Contains(m.Summary(), "permission denied") {
		t.Error("the footer says it too")
	}
	m.SetStructure(structure())
	if m.State() != Ready || m.Err() != nil {
		t.Error("a good answer clears the error")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestTabAndAClickMoveBetweenSections(t *testing.T) {
	m := ready()
	m, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if s := screen(m); !strings.Contains(s, "users_pkey") || m.Summary() != "1 index" {
		t.Errorf("tab shows the next section:\n%s (%s)", s, m.Summary())
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if !strings.Contains(screen(m), "uuidv7()") {
		t.Error("p goes back")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if !strings.Contains(screen(m), "users_pkey") {
		t.Error("p from the first section wraps to the last")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if !strings.Contains(screen(m), "uuidv7()") {
		t.Error("n from the last wraps to the first")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if !strings.Contains(screen(m), "uuidv7()") {
		t.Error("tab and shift+tab do the same")
	}
	// Clicking the label of the second sub-tab.
	spans := m.stripSpans()
	m, _ = m.Update(tea.MouseClickMsg{X: spans[1].Min.X + 1, Y: spans[1].Min.Y, Button: tea.MouseLeft})
	if !strings.Contains(screen(m), "users_pkey") {
		t.Error("a click on a sub-tab selects it")
	}
	// Coming back with a new structure keeps the sub-tab the user was on.
	m.SetStructure(structure())
	if !strings.Contains(screen(m), "users_pkey") {
		t.Error("a refresh stays on the same sub-tab")
	}
}

func TestTheGridIsNavigableAndCopiesTheWayTheDataDoes(t *testing.T) {
	m := ready()
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'Y', Text: "Y"})
	if cmd == nil {
		t.Fatal("Y asks to copy the row")
	}
	y, ok := cmd().(table.YankMsg)
	if !ok {
		t.Fatalf("%T", cmd())
	}
	text, what, ok := m.Yank(y)
	if !ok || what != "row" || !strings.Contains(text, `"Name": "deleted_at"`) || !strings.Contains(text, `"Default": null`) || !strings.Contains(text, `"Nullable": "✓"`) {
		t.Errorf("row %q %q", what, text)
	}
	text, what, _ = m.Yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{0, 0}, Cols: [2]int{3, 3}})
	if what != "cell" || text != "uuidv7()" {
		t.Errorf("cell %q", text)
	}
	if text, _, _ = m.Yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{1, 1}, Cols: [2]int{3, 3}}); text != "" {
		t.Errorf("a NULL copies as nothing: %q", text)
	}
	text, what, _ = m.Yank(table.YankMsg{Kind: table.YankRange, Rows: [2]int{0, 1}, Cols: [2]int{0, 1}})
	if what != "2 rows" || !strings.HasPrefix(text, "[\n") || strings.Count(text, "{") != 2 {
		t.Errorf("range %q %q", what, text)
	}
}

func TestSelectingIsReportedSoEscEndsItFirst(t *testing.T) {
	m := ready()
	if m.Selecting() {
		t.Fatal("nothing selected yet")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if !m.Selecting() {
		t.Error("v starts a selection")
	}
}

func TestATinyPaneNeverPanics(t *testing.T) {
	for _, r := range []image.Rectangle{image.Rect(0, 0, 0, 0), image.Rect(0, 0, 3, 1), image.Rect(0, 0, 10, 2), image.Rect(0, 0, 200, 3)} {
		m := New(keymap.Default())
		m.SetRect(r)
		_ = m.View()
		m.SetStructure(structure())
		m.SetRect(r)
		lines := strings.Split(m.View(), "\n")
		if r.Dx() > 0 && r.Dy() > 0 && len(lines) != r.Dy() {
			t.Errorf("%v: %d lines", r, len(lines))
		}
	}
}
