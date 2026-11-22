package bench

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/source/fake"
	"tql/internal/source/memory"
	"tql/internal/table"
)

const yankJSON = `[
 {"id":1,"name":"ann","ok":true,"tags":["a","b"],"score":2.5,"note":"a<b & \"c\""},
 {"id":2,"name":null,"ok":false,"tags":[],"score":10,"note":"x"},
 {"id":3,"name":"cy","ok":true,"tags":["z"],"score":0.1,"note":"y"}
]`

func jsonTab(t *testing.T) (Model, *Tab) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rows.json")
	if err := os.WriteFile(p, []byte(yankJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := memory.Open(p, "")
	if err != nil {
		t.Fatal(err)
	}
	tab := NewTab("rows", src, 100)
	m := New(tab)
	m.SetRect(image.Rect(0, 0, 120, 12))
	m.SetFocused(true)
	return pump(m, m.Init()), tab
}

// clip returns what a command put on the clipboard.
func clip(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("no clipboard command")
	}
	msg := cmd()
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.String {
		t.Fatalf("not a clipboard message: %#v", msg)
	}
	return v.String()
}

func TestYankingARangeGivesTypedJSON(t *testing.T) {
	_, tab := jsonTab(t)
	cmd := tab.yank(table.YankMsg{Kind: table.YankRange, Rows: [2]int{0, 1}, Cols: [2]int{0, 5}})
	out := clip(t, cmd)
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("valid JSON, an array of objects: %v\n%s", err, out)
	}
	if len(got) != 2 {
		t.Fatalf("two rows: %s", out)
	}
	r0 := got[0]
	if r0["id"] != float64(1) || r0["name"] != "ann" || r0["ok"] != true || r0["score"] != 2.5 {
		t.Errorf("numbers, strings and booleans keep their types: %v", r0)
	}
	if tags, _ := r0["tags"].([]any); len(tags) != 2 || tags[0] != "a" {
		t.Errorf("nested values stay nested, not an escaped string: %v", r0["tags"])
	}
	if got[1]["name"] != nil || got[1]["ok"] != false {
		t.Errorf("NULL is null: %v", got[1])
	}
	if r0["note"] != `a<b & "c"` || strings.Contains(out, "\\u003c") {
		t.Errorf("characters are not HTML-escaped: %s", out)
	}
	// Key order is the column order.
	if i, j := strings.Index(out, `"id"`), strings.Index(out, `"name"`); i > j || i < 0 {
		t.Errorf("columns in order:\n%s", out)
	}
	if tab.status != "copied 2 rows × 6 columns" {
		t.Errorf("status %q", tab.status)
	}
}

func TestYankingASubsetOfColumns(t *testing.T) {
	_, tab := jsonTab(t)
	out := clip(t, tab.yank(table.YankMsg{Kind: table.YankRange, Rows: [2]int{2, 2}, Cols: [2]int{1, 2}}))
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 || len(got[0]) != 2 || got[0]["name"] != "cy" || got[0]["ok"] != true {
		t.Errorf("only the selected columns: %v %v\n%s", got, err, out)
	}
	if tab.status != "copied 1 row × 2 columns" {
		t.Errorf("status %q", tab.status)
	}
}

func TestYankingARowAndACell(t *testing.T) {
	_, tab := jsonTab(t)
	row := clip(t, tab.yank(table.YankMsg{Kind: table.YankRow, Rows: [2]int{1, 1}, Cols: [2]int{0, 5}}))
	var obj map[string]any
	if err := json.Unmarshal([]byte(row), &obj); err != nil || obj["id"] != float64(2) {
		t.Errorf("Y is one object, not an array: %v\n%s", err, row)
	}
	if strings.HasPrefix(strings.TrimSpace(row), "[") {
		t.Error("not an array")
	}
	for col, want := range map[int]string{0: "1", 1: "ann", 2: "true", 4: "2.5"} {
		if got := clip(t, tab.yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{0, 0}, Cols: [2]int{col, col}})); got != want {
			t.Errorf("cell %d: %q, want %q", col, got, want)
		}
	}
	if got := clip(t, tab.yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{1, 1}, Cols: [2]int{1, 1}})); got != "null" {
		t.Errorf("a NULL cell: %q", got)
	}
	if got := clip(t, tab.yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{0, 0}, Cols: [2]int{3, 3}})); got != `["a","b"]` {
		t.Errorf("a nested cell is its JSON: %q", got)
	}
	if tab.status != "copied cell" {
		t.Errorf("status %q", tab.status)
	}
}

func TestYankingThroughTheKeyboardEndToEnd(t *testing.T) {
	m, tab := jsonTab(t)
	press := func(s string) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
		return cmd
	}
	press("j")
	press("V")
	press("j")
	cmd := press("y")
	if cmd == nil {
		t.Fatal("y in a selection does something")
	}
	var clipText string
	m = pumpWith(m, cmd, func(msg tea.Msg) bool {
		if v := reflect.ValueOf(msg); v.Kind() == reflect.String {
			clipText = v.String()
			return true
		}
		return false
	})
	var got []map[string]any
	if err := json.Unmarshal([]byte(clipText), &got); err != nil || len(got) != 2 || got[0]["id"] != float64(2) || got[1]["id"] != float64(3) {
		t.Errorf("rows 2 and 3, copied: %v\n%s", err, clipText)
	}
	if !strings.Contains(ansi.Strip(m.View()), "copied 2 rows × 6 columns") {
		t.Errorf("the footer says so:\n%s", ansi.Strip(m.View()))
	}
	// Any key clears the message.
	press("k")
	if strings.Contains(ansi.Strip(m.View()), "copied") || tab.status != "" {
		t.Error("the message goes with the next key")
	}
}

// pumpWith runs cmd; messages for which take returns true are consumed by the
// caller, everything else goes back into the bench.
func pumpWith(m Model, cmd tea.Cmd, take func(tea.Msg) bool) Model {
	cmds := []tea.Cmd{cmd}
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		msg := c()
		if b, ok := msg.(tea.BatchMsg); ok {
			cmds = append(cmds, b...)
			continue
		}
		if take(msg) {
			continue
		}
		var next tea.Cmd
		m, next = m.Update(msg)
		cmds = append(cmds, next)
	}
	return m
}

func TestYankingRowsThatHaveNotLoaded(t *testing.T) {
	tab := NewTab("x", fake.New(1000), 100)
	m := New(tab)
	m.SetRect(image.Rect(0, 0, 100, 12))
	if cmd := tab.yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{0, 0}, Cols: [2]int{0, 0}}); cmd != nil {
		t.Error("nothing is loaded yet: nothing to copy")
	}
	if !strings.Contains(tab.status, "not loaded") {
		t.Errorf("says so: %q", tab.status)
	}
}

func TestNAndPPageThroughPaginatedSources(t *testing.T) {
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(image.Rect(0, 0, 100, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	tab := m.Tab()
	if tab.Pager().Page != 0 {
		t.Fatal("starts on page 1")
	}
	key := func(s string) {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
		m = pump(m, cmd)
	}
	key("n")
	key("n")
	if tab.Pager().Page != 2 {
		t.Errorf("n goes forward: page %d", tab.Pager().Page)
	}
	key("p")
	if tab.Pager().Page != 1 {
		t.Errorf("p goes back: page %d", tab.Pager().Page)
	}
	if tab.Table().SelectedRowIndex() != 0 {
		t.Error("a new page starts at its first row")
	}
	for range 20 {
		key("n")
	}
	if tab.Pager().Page != 9 {
		t.Errorf("stops at the last page: %d", tab.Pager().Page)
	}
	for range 20 {
		key("p")
	}
	if tab.Pager().Page != 0 {
		t.Errorf("and the first: %d", tab.Pager().Page)
	}
	// Without focus the keys are not the table's.
	m.SetFocused(false)
	key("n")
	if tab.Pager().Page != 0 {
		t.Error("an unfocused bench ignores n")
	}
}

func TestNAndPDoNothingOnALocalFile(t *testing.T) {
	m, _ := jsonTab(t)
	for _, k := range []string{"n", "p"} {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
		m = pump(m, cmd)
	}
	if m.Tab().Pager().Page != 0 {
		t.Error("a local file has no pages")
	}
}

func TestYankOnALaterPageCopiesThatPagesRows(t *testing.T) {
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(image.Rect(0, 0, 100, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = pump(m, cmd)
	tab := m.Tab()
	want, ok := tab.Window().Values(100) // the first row of page 2
	if !ok {
		t.Fatal("page 2 is loaded")
	}
	got := clip(t, tab.yank(table.YankMsg{Kind: table.YankCell, Rows: [2]int{0, 0}, Cols: [2]int{0, 0}}))
	if got != want[0].Text {
		t.Errorf("row 0 of page 2 is row 100 of the data: copied %q, want %q", got, want[0].Text)
	}
}
