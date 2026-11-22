package connform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/connection"
)

func csvFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "people.csv")
	if err := os.WriteFile(p, []byte("id,name\n1,ann\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func msgOf(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func placed(m Model) Model { m.SetOrigin(10, 4); return m }

// center of a button, found from the drawn hit areas rather than guessed.
func clickAt(m Model, a action) (int, int) {
	for _, h := range m.hits() {
		if h.act == a {
			return h.rect.Min.X + 1, h.rect.Min.Y
		}
	}
	panic("no such button")
}

func TestViewMatchesItsSize(t *testing.T) {
	for _, m := range []Model{NewAdd(), NewEdit(0, connection.File("/tmp/a.csv", "json")), NewEdit(1, connection.Generated(5, 2, 0))} {
		w, h := m.Size()
		ls := strings.Split(m.View(), "\n")
		if len(ls) != h {
			t.Errorf("%d lines, Size says %d", len(ls), h)
		}
		for y, l := range ls {
			if ansi.StringWidth(l) != w {
				t.Errorf("line %d is %d wide, Size says %d", y, ansi.StringWidth(l), w)
			}
		}
	}
}

func TestAddingAFile(t *testing.T) {
	m := placed(NewAdd())
	if !m.Adding() || !strings.Contains(ansi.Strip(m.View()), "Add connection") {
		t.Error("an empty add form")
	}
	if strings.Contains(ansi.Strip(m.View()), "Remove") {
		t.Error("there is nothing to remove yet")
	}
	// An empty path is a problem, shown in the box.
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || m.Err() == "" || !strings.Contains(ansi.Strip(m.View()), m.Err()) {
		t.Errorf("empty path: %q", m.Err())
	}
	// A missing file is a problem too, in plain words (no path in front).
	m = typeText(m, "/definitely/not/here.csv")
	if m.Err() != "" {
		t.Error("typing clears the old problem")
	}
	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || m.Err() == "" || strings.Contains(m.Err(), "/definitely") {
		t.Errorf("missing file: %q", m.Err())
	}
	// A real file saves, and the connection works.
	ok := placed(NewAdd())
	ok = typeText(ok, csvFile(t))
	_, cmd = ok.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	save, isSave := msgOf(cmd).(SaveMsg)
	if !isSave || save.Index != -1 {
		t.Fatalf("enter saves: %v", msgOf(cmd))
	}
	objs, err := save.Conn.Objects(context.Background())
	if err != nil || len(objs) != 1 || objs[0].Name != "people.csv" {
		t.Errorf("the connection lists its file: %v %v", objs, err)
	}
}

func TestAnExplicitFormatIsChecked(t *testing.T) {
	m := placed(NewAdd())
	m = typeText(m, csvFile(t))
	x, y := clickAt(m, fmtAuto+2) // json
	m, _ = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.Format() != "json" {
		t.Fatalf("format %q", m.Format())
	}
	if !strings.Contains(ansi.Strip(m.View()), "◉ json") {
		t.Error("the choice is drawn")
	}
	// The path is a csv file: forcing json still saves (problems inside a file only
	// show up when it loads), but a nonsense format cannot be chosen at all.
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := msgOf(cmd).(SaveMsg); !ok {
		t.Errorf("save with json chosen: %v %q", msgOf(cmd), m.Err())
	}
	// Tab cycles the format from the keyboard.
	k := placed(NewAdd())
	k, _ = k.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if k.Format() != "csv" {
		t.Errorf("tab: %q", k.Format())
	}
	k, _ = k.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if k.Format() != "" {
		t.Errorf("shift+tab goes back: %q", k.Format())
	}
}

func TestEditingIsPrefilledAndCanBeRemoved(t *testing.T) {
	p := csvFile(t)
	m := placed(NewEdit(3, connection.File(p, "csv")))
	if m.Adding() || m.Path() != p || m.Format() != "csv" {
		t.Errorf("prefilled: %q %q", m.Path(), m.Format())
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Edit connection") || !strings.Contains(v, "Remove") || !strings.Contains(v, "◉ csv") {
		t.Errorf("edit form:\n%s", v)
	}
	x, y := clickAt(m, remove)
	_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if got, ok := msgOf(cmd).(RemoveMsg); !ok || got.Index != 3 {
		t.Errorf("Remove asks to remove connection 3: %v", msgOf(cmd))
	}
	x, y = clickAt(m, save)
	_, cmd = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if got, ok := msgOf(cmd).(SaveMsg); !ok || got.Index != 3 {
		t.Errorf("Save replaces connection 3: %v", msgOf(cmd))
	}
}

func TestCancelAndEscape(t *testing.T) {
	m := placed(NewAdd())
	x, y := clickAt(m, cancel)
	if _, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); msgOf(cmd) != (CancelMsg{}) {
		t.Error("Cancel cancels")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); msgOf(cmd) != (HideMsg{}) {
		t.Error("esc hides the form, keeping what was typed")
	}
	// Clicks that hit nothing do nothing (the shell decides about the outside).
	for _, ev := range []tea.MouseClickMsg{
		{X: 0, Y: 0, Button: tea.MouseLeft}, {X: x, Y: y, Button: tea.MouseRight}, {X: x, Y: y + 1, Button: tea.MouseLeft},
	} {
		if _, cmd := m.Update(ev); cmd != nil {
			t.Errorf("%+v", ev)
		}
	}
}

func TestGeneratedRowsAreReadOnly(t *testing.T) {
	m := placed(NewEdit(0, connection.Generated(10, 3, 0)))
	v := ansi.Strip(m.View())
	if strings.Contains(v, "Save") || !strings.Contains(v, "Remove") || !strings.Contains(v, "Cancel") {
		t.Errorf("read-only form:\n%s", v)
	}
	if !strings.Contains(v, "no settings to edit") {
		t.Errorf("says why:\n%s", v)
	}
	m = typeText(m, "abc")
	if m.Path() != "" {
		t.Error("nothing can be typed")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Error("enter cannot save a read-only form")
	}
}

func TestHoverRecoloursAButton(t *testing.T) {
	m := placed(NewEdit(0, connection.File(csvFile(t), "")))
	idle := m.View()
	x, y := clickAt(m, remove)
	h, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y})
	if h.View() == idle || ansi.Strip(h.View()) != ansi.Strip(idle) {
		t.Error("hover changes colour only")
	}
}
