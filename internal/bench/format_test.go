package bench

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// runFormat runs the formatter command of a tab and hands the answer back to it.
func runFormat(t *testing.T, tab *Tab) {
	t.Helper()
	cmd := tab.formatQuery(false)
	if cmd == nil {
		return
	}
	tab.Update(cmd(), true)
}

func TestFormatReplacesTheTextAsOneUndoableChange(t *testing.T) {
	tab := queryTab(nil)
	tab.SetFormatter([]string{"sh", "-c", "tr a-z A-Z"})
	tab.SetText("select 1\nfrom t")
	runFormat(t, tab)
	if got := tab.Text(); got != "SELECT 1\nFROM T" {
		t.Errorf("formatted: %q", got)
	}
	if tab.status != "formatted" {
		t.Errorf("status %q", tab.status)
	}
	tab.query.editor.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	tab.query.editor.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if got := tab.Text(); got != "select 1\nfrom t" {
		t.Errorf("one u undoes the whole format: %q", got)
	}
}

func TestFormatArgumentsAndDialect(t *testing.T) {
	got := formatArgs(nil, "postgresql")
	if got[0] != "sqlfluff" || !strings.Contains(strings.Join(got, " "), "--dialect postgres -") {
		t.Errorf("the default: %v", got)
	}
	if d := formatArgs([]string{"x", "{dialect}"}, "weird")[1]; d != "ansi" {
		t.Errorf("unknown dialects are ansi: %q", d)
	}
}

func TestFormatFailuresAreShownAndLeaveTheTextAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		cmd  []string
		want string
	}{
		"missing": {[]string{"tql-no-such-formatter"}, "not found"},
		"fails":   {[]string{"sh", "-c", "echo 'bad sql near x' >&2; exit 3"}, "bad sql near x"},
		"nothing": {[]string{"sh", "-c", "cat >/dev/null"}, "returned nothing"},
	} {
		tab := queryTab(nil)
		tab.SetFormatter(tc.cmd)
		tab.SetText("select 1")
		runFormat(t, tab)
		if tab.Text() != "select 1" || !strings.Contains(tab.status, tc.want) {
			t.Errorf("%s: text %q, status %q", name, tab.Text(), tab.status)
		}
	}
}

func TestFormatIsDroppedWhenTheTextChangedMeanwhile(t *testing.T) {
	tab := queryTab(nil)
	tab.SetFormatter([]string{"sh", "-c", "tr a-z A-Z"})
	tab.SetText("select 1")
	cmd := tab.formatQuery(false)
	tab.SetText("select 2") // typed while the formatter ran
	tab.Update(cmd(), true)
	if tab.Text() != "select 2" || !strings.Contains(tab.status, "not applied") {
		t.Errorf("%q / %q", tab.Text(), tab.status)
	}
}

func TestSpaceFAndAltFRunTheFormatter(t *testing.T) {
	tab := queryTab(nil)
	tab.SetFormatter([]string{"sh", "-c", "tr a-z A-Z"})
	tab.SetText("select 1")
	tab.query.editor.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	tab.Update(tea.KeyPressMsg{Code: ' ', Text: " "}, true)
	cmd := tab.Update(tea.KeyPressMsg{Code: 'f', Text: "f"}, true)
	if cmd == nil {
		t.Fatal("space f starts the formatter")
	}
	tab.Update(cmd(), true)
	if tab.Text() != "SELECT 1" {
		t.Errorf("space f: %q", tab.Text())
	}
	tab.SetText("select 2")
	cmd = tab.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}, true)
	if cmd == nil {
		t.Fatal("ctrl+s starts the formatter from the editor in any mode")
	}
	// It asks for the tab to be saved as well as formatting it.
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("%#v", cmd())
	}
	if m, ok := batch[0]().(SaveMsg); !ok || m.Quiet {
		t.Error("a save", m)
	}
	tab.Update(batch[1](), true)
	if tab.Text() != "SELECT 2" {
		t.Errorf("ctrl+s: %q", tab.Text())
	}
}
