package bench

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
	"github.com/yuuzanameu/tql/internal/table"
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

// ---- the / filter ----

func typeInto(m Model, s string) Model {
	for _, r := range s {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = pump(m, cmd)
	}
	return m
}

func special(m Model, code rune) Model {
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: code})
	return pump(m, cmd)
}

func footerText(m Model) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[len(lines)-1]
}

func TestSlashFiltersALocalFileAsYouType(t *testing.T) {
	m, tab := jsonTab(t)
	m = typeInto(m, "/")
	if !m.Editing() {
		t.Fatal("/ opens the filter box")
	}
	if !strings.Contains(footerText(m), "/  ") {
		t.Errorf("the box is in the footer: %q", footerText(m))
	}
	m = typeInto(m, "cy")
	if n, _ := tab.Table().RowCount(); n != 1 {
		t.Errorf("typing narrows as you go: %d rows", n)
	}
	if !strings.Contains(footerText(m), "/ cy ") {
		t.Errorf("footer %q", footerText(m))
	}
	m = special(m, tea.KeyEnter)
	if m.Editing() || tab.FilterText() != "cy" {
		t.Error("enter leaves the box and keeps the filter")
	}
	if f := footerText(m); !strings.Contains(f, `filter "cy": 1 of 3 rows`) || strings.Contains(f, "on this page") {
		t.Errorf("a local file filters the whole table: %q", f)
	}
	m = special(m, tea.KeyEscape)
	if tab.FilterText() != "" {
		t.Error("esc clears a standing filter")
	}
	if n, _ := tab.Table().RowCount(); n != 3 {
		t.Errorf("all rows are back: %d", n)
	}
}

func TestEscInTheBoxClearsAndBackspaceEdits(t *testing.T) {
	m, tab := jsonTab(t)
	m = typeInto(m, "/ann")
	m = special(m, tea.KeyBackspace)
	m = special(m, tea.KeyBackspace)
	if tab.FilterText() != "a" {
		t.Errorf("backspace: %q", tab.FilterText())
	}
	m = special(m, tea.KeyEscape)
	if m.Editing() || tab.FilterText() != "" {
		t.Error("esc in the box clears the filter and leaves")
	}
	// Word delete.
	m = typeInto(m, "/ann lee")
	m, _ = m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if tab.FilterText() != "ann " {
		t.Errorf("ctrl+w deletes a word: %q", tab.FilterText())
	}
}

func TestTheFilterBoxCapturesLettersTheTableUses(t *testing.T) {
	m, tab := jsonTab(t)
	m = typeInto(m, "/jnpsvyVYG")
	if tab.FilterText() != "jnpsvyVYG" {
		t.Errorf("table keys are letters in the box: %q", tab.FilterText())
	}
	if tab.Table().Selecting() {
		t.Error("v did not start a selection")
	}
}

func TestFilteringOnlyThePageOfAPaginatedSource(t *testing.T) {
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(image.Rect(0, 0, 120, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	tab := m.Tab()
	// Pick text that is in some rows of page 1.
	first, _ := tab.Window().Values(0)
	needle := first[1].Text
	m = typeInto(m, "/"+needle)
	m = special(m, tea.KeyEnter)
	shown, _ := tab.Table().RowCount()
	if shown == 0 || shown > 100 {
		t.Fatalf("the filter works within one page: %d rows", shown)
	}
	if f := footerText(m); !strings.Contains(f, "on this page") {
		t.Errorf("says it is only this page: %q", f)
	}
	// Moving to the next page applies the same filter to that page's rows.
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = pump(m, cmd)
	if tab.Pager().Page != 1 || tab.FilterText() != needle {
		t.Fatalf("page %d, filter %q", tab.Pager().Page, tab.FilterText())
	}
	second, _ := tab.Window().Values(100)
	want := 0
	for i := 100; i < 200; i++ {
		vals, ok := tab.Window().Values(i)
		if !ok {
			t.Fatalf("row %d not loaded", i)
		}
		for _, v := range vals {
			if strings.Contains(strings.ToLower(v.Text), strings.ToLower(needle)) {
				want++
				break
			}
		}
	}
	_ = second
	if got, _ := tab.Table().RowCount(); got != want {
		t.Errorf("page 2 shows the rows of page 2 that match: %d, want %d", got, want)
	}
}

func TestYankingWhileFilteredCopiesTheRowsYouSee(t *testing.T) {
	m, tab := jsonTab(t)
	m = typeInto(m, "/cy")
	m = special(m, tea.KeyEnter)
	out := clip(t, tab.yank(table.YankMsg{Kind: table.YankRow, Rows: [2]int{0, 0}, Cols: [2]int{0, 5}}))
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil || obj["name"] != "cy" {
		t.Errorf("the first visible row is cy's, not the first row of the file: %v\n%s", err, out)
	}
}

func TestAClickEndsTypingInTheBox(t *testing.T) {
	m, _ := jsonTab(t)
	m = typeInto(m, "/a")
	m, _ = m.Update(tea.MouseClickMsg{X: 20, Y: 4, Button: tea.MouseLeft})
	if m.Editing() {
		t.Error("clicking the table leaves the box")
	}
}

func TestOnlyTheActiveTabCanBeTyping(t *testing.T) {
	m, _ := jsonTab(t)
	other := NewTab("other", fake.New(10), 100)
	m = typeInto(m, "/a")
	m.AddTab(other)
	if m.Editing() {
		t.Error("the new active tab is not typing")
	}
	m.Activate(0)
	if m.Editing() {
		t.Error("and the first one stopped when it was left")
	}
}

// ---- the cursor goes to the matching cell ----

func wideTab(t *testing.T, rows string) (Model, *Tab) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "wide.json")
	if err := os.WriteFile(p, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := memory.Open(p, "")
	if err != nil {
		t.Fatal(err)
	}
	tab := NewTab("wide", src, 100)
	m := New(tab)
	m.SetRect(image.Rect(0, 0, 60, 12)) // narrow: the far columns are off screen
	m.SetFocused(true)
	return pump(m, m.Init()), tab
}

func wideRow(vals map[int]string) string {
	var parts []string
	for c := 0; c < 12; c++ {
		v := "filler-text"
		if s, ok := vals[c]; ok {
			v = s
		}
		parts = append(parts, fmt.Sprintf("%q:%q", fmt.Sprintf("col%02d", c), v))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func TestFilterFocusesTheMatchingCellAndScrollsToIt(t *testing.T) {
	m, tab := wideTab(t, "["+wideRow(map[int]string{10: "needle here"})+","+wideRow(map[int]string{4: "other"})+"]")
	if strings.Contains(ansi.Strip(m.View()), "needle here") {
		t.Fatal("the match starts off screen")
	}
	m = typeInto(m, "/needle")
	pos, ok := tab.Table().Active()
	if !ok || pos.Row != 0 || pos.Col != 10 {
		t.Fatalf("the cursor is on the matching cell (row 0, col 10): %+v", pos)
	}
	if !strings.Contains(ansi.Strip(m.View()), "needle here") {
		t.Errorf("and it is scrolled into view:\n%s", ansi.Strip(m.View()))
	}
	// Refining keeps it there; clearing leaves the cursor where it was.
	m = typeInto(m, " he")
	if pos, _ := tab.Table().Active(); pos.Col != 10 {
		t.Errorf("refining: %+v", pos)
	}
	m = special(m, tea.KeyEscape)
	if pos, _ := tab.Table().Active(); pos.Col != 10 {
		t.Errorf("after clearing the cursor stays on that column: %+v", pos)
	}
}

func TestTheLeftmostMatchGetsTheCursorAndTheOthersAreMarked(t *testing.T) {
	m, tab := wideTab(t, "["+wideRow(map[int]string{2: "needle one", 3: "needle two"})+"]")
	plain := m.View()
	m = typeInto(m, "/needle")
	if pos, _ := tab.Table().Active(); pos.Col != 2 {
		t.Fatalf("the first matching cell: %+v", pos)
	}
	if !strings.Contains(m.View(), "255;200;87") { // MatchFG #FFC857 on the second match
		t.Error("the other matching cell is marked")
	}
	_ = plain
	// Something that matches nothing marks nothing.
	m = special(m, tea.KeyEscape)
	m = typeInto(m, "/zzzz")
	if strings.Contains(m.View(), "255;200;87") {
		t.Error("no matches, no marks")
	}
}

func TestFilterFocusWaitsForAPageThatIsStillLoading(t *testing.T) {
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(image.Rect(0, 0, 120, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	tab := m.Tab()
	first, _ := tab.Window().Values(0)
	needle := first[1].Text // a name: the second column
	m = typeInto(m, "/"+needle)
	m = special(m, tea.KeyEnter)
	if pos, _ := tab.Table().Active(); pos.Col != 1 {
		t.Errorf("page 1: cursor on the name column, got %+v", pos)
	}
	// Move the cursor away, change page: the new page's first match gets it, once loaded.
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = pump(m, cmd)
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = pump(m, cmd)
	if n, _ := tab.Table().RowCount(); n > 0 {
		wantCol, ok := tab.filter.MatchCol(0)
		pos, _ := tab.Table().Active()
		if !ok || pos.Row != 0 || pos.Col != wantCol {
			t.Errorf("page 2: first match at col %d, cursor %+v", wantCol, pos)
		}
	}
}

func TestHoldingNFetchesTheFirstPageAndWhereYouStop(t *testing.T) {
	src := fake.New(1000)
	m := New(NewTab("things", src, 100))
	m.SetRect(image.Rect(0, 0, 100, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	time.Sleep(350 * time.Millisecond) // a quiet spell, so the first flip fetches at once
	before := len(src.Calls())
	var cmds []tea.Cmd
	for range 8 { // a held key: eight flips in quick succession
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
		cmds = append(cmds, cmd)
	}
	m = pump(m, cmds...)
	if p := m.Tab().Pager().Page; p != 8 {
		t.Fatalf("page %d", p)
	}
	got := map[int]bool{}
	for _, q := range src.Calls()[before:] {
		got[q.Offset] = true
	}
	for off := range got {
		if off != 100 && off != 800 {
			t.Errorf("fetched page at offset %d, which the held key only passed over (all: %v)", off, got)
		}
	}
	if !got[800] {
		t.Errorf("where you stopped is fetched: %v", got)
	}
	if _, ok := m.Tab().Window().Values(800); !ok {
		t.Error("and it is there")
	}
}

func TestMouseMotionDoesNotDelayAPageThatIsLoading(t *testing.T) {
	src := fake.New(1000)
	m := New(NewTab("things", src, 100))
	m.SetRect(image.Rect(0, 0, 100, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	var cmds []tea.Cmd
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	cmds = append(cmds, cmd)
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	cmds = append(cmds, cmd)
	for i := 0; i < 300; i++ { // a mouse rampage while the page is waiting to load
		m, cmd = m.Update(tea.MouseMotionMsg{X: 10 + i%60, Y: 3 + i%8})
		cmds = append(cmds, cmd)
	}
	start := time.Now()
	m = pump(m, cmds...)
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v: motion kept restarting the wait", time.Since(start))
	}
	if _, ok := m.Tab().Window().Values(200); !ok {
		t.Error("page 3 loaded despite the motion")
	}
}
