package viewer

import (
	"encoding/json"
	"fmt"
	"image"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/jsontree"
)

const row = `{"id":1,"name":"ann","tags":["a","b"],"meta":{"k":null,"n":[true,{"q":2.5}]},"empty":{}}`

func build(t *testing.T, doc string, w, h int) Model {
	t.Helper()
	tr, err := jsontree.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	m := New()
	m.SetRect(image.Rect(10, 2, 10+w, 2+h))
	m.SetFocused(true)
	m.SetTitle("Row 1")
	m.SetDoc(tr, nil)
	return m
}

func screen(m Model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

func press(m Model, s string) Model {
	var k tea.KeyPressMsg
	switch s {
	case "down":
		k = tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		k = tea.KeyPressMsg{Code: tea.KeyUp}
	case "left":
		k = tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		k = tea.KeyPressMsg{Code: tea.KeyRight}
	case "shift+left":
		k = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}
	case "shift+right":
		k = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		k = tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
	m, _ = m.Update(k)
	return m
}

// at names the line the cursor is on: its key, or index, or text.
func at(m Model) string {
	n := m.Tree().Node(m.Cursor())
	switch {
	case n.HasKey:
		return n.Key
	case n.Idx >= 0:
		return fmt.Sprintf("[%d]", n.Idx)
	}
	if n.Kind == jsontree.Close {
		return "end"
	}
	if n.IsContainer() {
		return "root"
	}
	return n.Text
}

func TestViewIsExactlyItsRectangle(t *testing.T) {
	for _, doc := range []string{row, `[]`, `"x"`, strings.Repeat(`{"a":[1,2,3]},`, 1)[:13]} {
		for _, w := range []int{1, 3, 7, 8, 12, 30, 80} {
			for _, h := range []int{1, 2, 3, 6, 40} {
				tr, err := jsontree.Parse([]byte(doc))
				if err != nil {
					continue
				}
				m := New()
				m.SetRect(image.Rect(0, 0, w, h))
				m.SetDoc(tr, nil)
				m.SetTitle("a rather long title that will not fit")
				ls := strings.Split(m.View(), "\n")
				if len(ls) != h {
					t.Fatalf("%q %dx%d: %d lines", doc, w, h, len(ls))
				}
				for y, l := range ls {
					if ansi.StringWidth(l) != w {
						t.Fatalf("%q %dx%d: line %d is %d wide", doc, w, h, y, ansi.StringWidth(l))
					}
				}
			}
		}
	}
	for _, msg := range []string{"loading…", "no row"} {
		m := New()
		m.SetRect(image.Rect(0, 0, 30, 6))
		m.SetMessage(msg)
		if !strings.Contains(strings.Join(screen(m), "\n"), msg) {
			t.Errorf("message %q", msg)
		}
	}
	if New().View() != "" {
		t.Error("no rectangle, nothing drawn")
	}
}

func TestDrawsTheDocument(t *testing.T) {
	m := build(t, row, 50, 20)
	ls := screen(m)
	if !strings.Contains(ls[0], "{ } Row 1") || !strings.Contains(ls[0], "×") {
		t.Errorf("header: %q", ls[0])
	}
	want := []string{
		`▾ {`,
		`  "id": 1`,
		`  "name": "ann"`,
		`▾ "tags": [`,
		`    "a"`,
		`    "b"`,
		`    ]`,
		`▾ "meta": {`,
	}
	for i, w := range want {
		if !strings.Contains(ls[1+i], strings.TrimLeft(w, " ")) {
			t.Errorf("line %d: %q, want it to contain %q", i, ls[1+i], strings.TrimLeft(w, " "))
		}
	}
	if !strings.Contains(strings.Join(ls, "\n"), `"empty": {}`) {
		t.Error("an empty object is {}")
	}
}

func TestUpAndDownWalkKeysAndElementsInOrder(t *testing.T) {
	m := build(t, row, 50, 20)
	var seen []string
	for i := 0; i < 30; i++ {
		seen = append(seen, at(m))
		prev := m.Cursor()
		m = press(m, "down")
		if m.Cursor() == prev {
			break
		}
	}
	if got := strings.Join(seen, " "); got != "root id name tags [0] [1] end meta k n [0] [1] q end end end empty end" {
		t.Errorf("order: %s", got)
	}
	for i := 0; i < 30; i++ {
		m = press(m, "up")
	}
	if m.Cursor() != 0 {
		t.Error("up climbs back to the root")
	}
	m = press(m, "G")
	if n := m.Tree().Node(m.Cursor()); n.Kind != jsontree.Close || n.Parent != 0 {
		t.Errorf("G goes to the root's closing bracket: %+v", n)
	}
	m = press(m, "g")
	if m.Cursor() != 0 {
		t.Error("g goes to the top")
	}
}

func TestFoldingKeysFollowFx(t *testing.T) {
	m := build(t, row, 50, 20)
	for at(m) != "tags" {
		m = press(m, "down")
	}
	tagsAll := m.Tree().Visible()
	m = press(m, "left") // an open container folds
	if m.Tree().Visible() != tagsAll-3 {
		t.Errorf("left folds tags: %d -> %d", tagsAll, m.Tree().Visible())
	}
	if !strings.Contains(strings.Join(screen(m), "\n"), `▸ "tags": [`) {
		t.Errorf("a folded line is one line with a ▸:\n%s", strings.Join(screen(m), "\n"))
	}
	m = press(m, "left") // already folded: climbs to the parent
	if m.Cursor() != 0 {
		t.Errorf("left on a folded container goes to the parent: %s", at(m))
	}
	m = press(m, "down")
	m = press(m, "down")
	m = press(m, "down") // tags
	m = press(m, "right")
	if m.Tree().Visible() != tagsAll {
		t.Error("right unfolds it")
	}
	m = press(m, "down") // [0]
	m = press(m, "left") // a scalar: to its parent
	if at(m) != "tags" {
		t.Errorf("left on a scalar goes up: %s", at(m))
	}
	// enter is right.
	m = press(m, "left")
	m = press(m, "enter")
	if m.Tree().Visible() != tagsAll {
		t.Error("enter unfolds too")
	}
}

func TestShiftArrowsFoldAndUnfoldRecursively(t *testing.T) {
	m := build(t, row, 50, 20)
	for at(m) != "meta" {
		m = press(m, "down")
	}
	m = press(m, "shift+left")
	v := strings.Join(screen(m), "\n")
	if !strings.Contains(v, `▾ "meta": {`) || !strings.Contains(v, `▸ "n": [`) || !strings.Contains(v, `"k": null`) {
		t.Errorf("meta stays open, what is inside it folds:\n%s", v)
	}
	m = press(m, "shift+right")
	if v := strings.Join(screen(m), "\n"); !strings.Contains(v, `"q": 2.5`) || strings.Contains(v, "▸") {
		t.Errorf("shift+right opens everything beneath:\n%s", v)
	}
	// On the root it folds all the nested values of the whole row.
	m = press(m, "g")
	m = press(m, "shift+left")
	if v := strings.Join(screen(m), "\n"); strings.Contains(v, `"a"`) || !strings.Contains(v, `▸ "tags"`) || !strings.Contains(v, `▸ "meta"`) {
		t.Errorf("root collapse-inside:\n%s", v)
	}
}

func TestCursorFollowsAFoldThatHidesIt(t *testing.T) {
	m := build(t, row, 50, 20)
	for at(m) != "q" {
		m = press(m, "down")
	}
	// Fold everything inside the root: q is hidden, the cursor moves to a showing line.
	m = press(m, "g")
	m = press(m, "shift+left")
	if n := m.Tree().Node(m.Cursor()); n.Kind != jsontree.Object || n.Depth != 0 {
		t.Errorf("the cursor stays on a showing line: %+v", n)
	}
	m = press(m, "shift+right")
	for at(m) != "q" {
		m = press(m, "down")
	}
	m.Tree().Collapse(int(m.Tree().Node(m.Cursor()).Parent)) // the {q} object folds over the cursor
	m.snap()
	if n := m.Tree().Node(m.Cursor()); n.Kind != jsontree.Object || m.Tree().At(m.Tree().PosOf(m.Cursor())) != m.Cursor() {
		t.Errorf("snapped to the folded container: %+v", n)
	}
}

func joined(m Model) string { return strings.Join(screen(m), "\n") }

func TestMouseChevronsAndSelection(t *testing.T) {
	m := build(t, row, 50, 20)
	full := m.Tree().Visible()
	// Screen line 3 below the header is "tags"; its chevron is at x = 10 + 1 + depth*2.
	y := 2 + 1 + 3
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 1 + 2, Y: y, Button: tea.MouseLeft})
	if at(m) != "tags" || m.Tree().Visible() != full-3 {
		t.Errorf("a click on the chevron selects and folds: %s %d", at(m), m.Tree().Visible())
	}
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 1 + 2, Y: y, Button: tea.MouseLeft})
	if m.Tree().Visible() != full {
		t.Error("and again unfolds")
	}
	// A click elsewhere on the line only selects.
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 20, Y: 2 + 1 + 1, Button: tea.MouseLeft})
	if at(m) != "id" || m.Tree().Visible() != full {
		t.Errorf("selects id: %s", at(m))
	}
	// A closing bracket can be selected too.
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 20, Y: 2 + 1 + 6, Button: tea.MouseLeft})
	if at(m) != "end" || m.Tree().Node(m.Cursor()).Parent != int32(m.Tree().Find([]jsontree.Part{{Key: "tags", Obj: true}})) {
		t.Errorf("the click lands on tags' closing bracket: %s", at(m))
	}
	for _, ev := range []tea.MouseClickMsg{
		{X: 10 + 20, Y: 2 + 1 + 1, Button: tea.MouseRight},
		{X: 5, Y: y, Button: tea.MouseLeft},
		{X: 10 + 20, Y: 2 + 19, Button: tea.MouseLeft}, // below the document
	} {
		before := m.Cursor()
		var cmd tea.Cmd
		m, cmd = m.Update(ev)
		if cmd != nil || m.Cursor() != before {
			t.Errorf("%+v should do nothing", ev)
		}
	}
}

func TestCloseButtonAndEsc(t *testing.T) {
	m := build(t, row, 50, 20)
	x := 10 + 50 - 3
	_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: 2, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("× closes")
	}
	if _, ok := cmd().(CloseMsg); !ok {
		t.Error("CloseMsg")
	}
	if _, cmd := m.Update(tea.MouseClickMsg{X: x - 5, Y: 2, Button: tea.MouseLeft}); cmd != nil {
		t.Error("only the × closes")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, ok := cmd().(BlurMsg); !ok {
		t.Error("esc hands the keyboard back")
	}
	e := New()
	e.SetRect(image.Rect(0, 0, 30, 5))
	if _, cmd := e.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); cmd == nil {
		t.Error("esc works with no document too")
	}
	idle := m.View()
	h, _ := m.Update(tea.MouseMotionMsg{X: x, Y: 2})
	if h.View() == idle || ansi.Strip(h.View()) != ansi.Strip(idle) {
		t.Error("hovering × recolours it only")
	}
}

func TestScrollingAndTheScrollbar(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 100; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "%d", i)
	}
	b.WriteString("]")
	m := build(t, b.String(), 30, 11) // 10 body lines, 102 visible lines
	if !m.hasBar() {
		t.Fatal("a scrollbar when the document is taller than the pane")
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 15, Y: 5, Button: tea.MouseWheelDown})
	if m.top != 3 {
		t.Errorf("a wheel tick is 3 lines: %d", m.top)
	}
	for range 100 {
		m, _ = m.Update(tea.MouseWheelMsg{X: 15, Y: 5, Button: tea.MouseWheelDown})
	}
	if m.top != 102-10 {
		t.Errorf("stops at the end: %d", m.top)
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 500, Y: 5, Button: tea.MouseWheelUp})
	if m.top != 92 {
		t.Error("the wheel elsewhere does nothing")
	}
	// Dragging the thumb to the top, then the bottom.
	x := 10 + 30 - 1
	start, _ := m.barThumb()
	m, _ = m.Update(tea.MouseClickMsg{X: x, Y: 2 + 1 + start, Button: tea.MouseLeft})
	m, _ = m.Update(tea.MouseMotionMsg{X: x, Y: 2 + 1 - 5, Button: tea.MouseLeft})
	if m.top != 0 {
		t.Errorf("dragged to the top: %d", m.top)
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: x, Y: 2 + 60, Button: tea.MouseLeft})
	if m.top != 92 {
		t.Errorf("dragged to the bottom: %d", m.top)
	}
	m, _ = m.Update(tea.MouseReleaseMsg{X: x, Y: 5})
	if m.dragging {
		t.Error("released")
	}
	// The cursor stays visible when moving by keys.
	m = press(m, "g")
	for range 25 {
		m = press(m, "down")
	}
	if p := m.pos(); p < m.top || p >= m.top+10 {
		t.Errorf("cursor position %d outside the shown lines %d..%d", p, m.top, m.top+10)
	}
	m = press(m, "G")
	if p := m.pos(); p < m.top || p >= m.top+10 {
		t.Errorf("after G: %d, top %d", p, m.top)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
}

func TestCtrlArrowsAreArrows(t *testing.T) {
	m := build(t, row, 50, 20)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	if at(m) != "id" {
		t.Errorf("ctrl+down moves like down: %s", at(m))
	}
}

func mustParse(t *testing.T, s string) *jsontree.Tree {
	t.Helper()
	tr, err := jsontree.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestSetDocRestoresTheCursorPlace(t *testing.T) {
	m := build(t, row, 50, 20)
	for at(m) != "q" {
		m = press(m, "down")
	}
	path := m.Path()
	m.SetDoc(mustParse(t, `{"id":2,"name":"bob","tags":[],"meta":{"k":1,"n":[false,{"q":9}]}}`), path)
	if at(m) != "q" || m.Tree().Node(m.Cursor()).Text != "9" {
		t.Errorf("the same place in the next row: %s", at(m))
	}
	// Where it does not exist, the nearest line that does.
	m.SetDoc(mustParse(t, `{"id":3}`), path)
	if m.Cursor() != 0 {
		t.Errorf("falls back to the deepest line that exists: %d", m.Cursor())
	}
	// A place hidden inside a folded container is revealed.
	big := `{"meta":{"n":[true,{"q":1}]},` + strings.Repeat(`"x":{"y":[1,2,3,4,5,6,7,8,9,10]},`, 60) + `"z":0}`
	m.SetDoc(mustParse(t, big), path)
	if m.Tree().At(m.Tree().PosOf(m.Cursor())) != m.Cursor() || at(m) != "q" {
		t.Errorf("the cursor is on a showing line, at %s", at(m))
	}
}

func TestBigDocumentsOpenFoldedBelowTheFirstLevels(t *testing.T) {
	big := `{"a":{"b":{"c":[` + strings.Repeat(`{"x":1},`, 300) + `{"x":1}]}},"d":1}`
	m := build(t, big, 60, 20)
	v := joined(m)
	if !strings.Contains(v, `▸ "b"`) || strings.Contains(v, `"c"`) {
		t.Errorf("deep values are folded:\n%s", v)
	}
	if strings.Contains(joined(build(t, row, 60, 20)), "▸") {
		t.Error("a small row opens fully")
	}
}

// ---- wrapping --------------------------------------------------------------

// textOf joins the drawn lines of the node with this key back into the text it shows.
func textOf(t *testing.T, m Model, key string) string {
	t.Helper()
	for i := 0; i < m.Tree().Len(); i++ {
		if n := m.Tree().Node(i); n.HasKey && n.Key == key {
			var sb strings.Builder
			for _, l := range m.nodeLines(i, m.bodyW()) {
				sb.WriteString(strings.TrimRight(ansi.Strip(l), " "))
				sb.WriteString("\n")
			}
			return sb.String()
		}
	}
	t.Fatalf("no key %s", key)
	return ""
}

func TestLongStringsWrapOntoFurtherLinesAlignedUnderTheKey(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12) // 120 characters
	m := build(t, `{"s":"`+long+`","k":1}`, 40, 30)
	lines := strings.Split(strings.TrimRight(textOf(t, m, "s"), "\n"), "\n")
	if len(lines) < 4 {
		t.Fatalf("120 characters in a 40-wide pane take several lines: %d", len(lines))
	}
	if !strings.HasPrefix(lines[0], `     "s": "abcdefghij`) {
		t.Errorf("the first line carries the key: %q", lines[0])
	}
	// Continuation lines start under the key's opening quote, as in fx.
	keyCol := strings.Index(lines[0], `"s"`)
	for _, l := range lines[1:] {
		if got := len(l) - len(strings.TrimLeft(l, " ")); got != keyCol {
			t.Errorf("continuation indent %d, want %d (under the start of the key): %q", got, keyCol, l)
		}
	}
	// Nothing is lost: the pieces put back together are the string, quotes and all.
	var got strings.Builder
	for i, l := range lines {
		if i == 0 {
			l = l[strings.Index(l, `"abc`):]
		}
		got.WriteString(strings.TrimLeft(l, " "))
		if i > 0 {
			_ = i
		}
	}
	if got.String() != `"`+long+`"` {
		t.Errorf("the wrapped text is the whole string:\n got %q\nwant %q", got.String(), `"`+long+`"`)
	}
	// Every drawn line is exactly the pane's width.
	for _, l := range m.nodeLines(1, m.bodyW()) {
		if ansi.StringWidth(l) != m.bodyW() {
			t.Fatalf("line is %d wide, want %d", ansi.StringWidth(l), m.bodyW())
		}
	}
	// And the next key is still there, below the wrapped value.
	if !strings.Contains(joined(m), `"k": 1`) {
		t.Errorf("the line after the wrapped one is drawn:\n%s", joined(m))
	}
}

func TestWrappingFollowsTheWidth(t *testing.T) {
	long := strings.Repeat("word ", 60)
	m := build(t, `{"s":"`+long+`"}`, 60, 40)
	wide := m.total()
	m.SetRect(image.Rect(10, 2, 10+30, 2+40))
	if narrow := m.total(); narrow <= wide {
		t.Errorf("a narrower pane wraps onto more lines: %d vs %d", narrow, wide)
	}
	m.SetRect(image.Rect(10, 2, 10+60, 2+40))
	if m.total() != wide {
		t.Error("and back")
	}
	// A string that fits is one line.
	short := build(t, `{"s":"hi"}`, 60, 10)
	if short.total() != 3 { // the root, s, and the closing bracket
		t.Errorf("short strings do not wrap: %d lines", short.total())
	}
}

func TestWrappedLinesAreSelectedAndScrolledAsOne(t *testing.T) {
	long := strings.Repeat("0123456789", 20)
	m := build(t, `{"a":1,"s":"`+long+`","z":2}`, 30, 8) // 7 body lines
	m = press(m, "down")
	m = press(m, "down") // on s, which takes several lines
	if at(m) != "s" {
		t.Fatalf("cursor on %s", at(m))
	}
	hl := 0
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "48;2;15;74;90") {
			hl++
		}
	}
	if hl < 3 {
		t.Errorf("every line of the wrapped value is highlighted: %d", hl)
	}
	// down moves by line of the document, not by display line.
	m = press(m, "down")
	if at(m) != "z" {
		t.Errorf("down goes to the next key, not the next display line: %s", at(m))
	}
	// The cursor's line stays in view whichever way it moves.
	for range 10 {
		m = press(m, "up")
		p := m.pos()
		start, _, _ := m.lines()
		if int(start[p]) < m.top || int(start[p]) >= m.top+m.bodyH() {
			t.Fatalf("the start of the cursor's line is off screen: line %d, top %d", start[p], m.top)
		}
	}
}

func TestClickingAWrappedValueSelectsItOnEveryLineAndFoldsOnlyFromTheFirst(t *testing.T) {
	long := strings.Repeat("abc ", 40)
	m := build(t, `{"s":"`+long+`","o":{"k":1}}`, 30, 30)
	// Display line 3 (below the header) is the second line of s's value.
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 12, Y: 2 + 1 + 2, Button: tea.MouseLeft})
	if at(m) != "s" {
		t.Errorf("a click on a continuation line selects the value: %s", at(m))
	}
	// o is below s's lines: find its first line and click its chevron.
	var oLine int
	start, _, _ := m.lines()
	for p := 0; p < m.Tree().Visible(); p++ {
		if n := m.Tree().Node(m.Tree().At(p)); n.HasKey && n.Key == "o" {
			oLine = int(start[p])
		}
	}
	before := m.Tree().Visible()
	m, _ = m.Update(tea.MouseClickMsg{X: 10 + 1 + 2, Y: 2 + 1 + oLine - m.top, Button: tea.MouseLeft})
	if m.Tree().Visible() >= before {
		t.Errorf("the chevron on o's first line folds it (line %d, top %d)", oLine, m.top)
	}
}

func TestNewlinesTabsAndWideCharactersWrapWithoutBreakingTheWidth(t *testing.T) {
	m := build(t, `{"s":"line one\nline two\ttabbed","w":"`+strings.Repeat("日本語", 15)+`","e":"`+strings.Repeat("😀x", 12)+`"}`, 30, 30)
	if !strings.Contains(joined(m), "↵") {
		t.Error("a newline inside a string is shown as ↵, on the same logical line")
	}
	for _, key := range []string{"s", "w", "e"} {
		for i := 0; i < m.Tree().Len(); i++ {
			if n := m.Tree().Node(i); n.HasKey && n.Key == key {
				for _, l := range m.nodeLines(i, m.bodyW()) {
					if ansi.StringWidth(l) != m.bodyW() {
						t.Fatalf("%s: a line is %d wide, want %d: %q", key, ansi.StringWidth(l), m.bodyW(), ansi.Strip(l))
					}
				}
			}
		}
	}
	// Wide characters are never cut in half: the text comes back whole.
	w := textOf(t, m, "w")
	if strings.Count(w, "日") != 15 || strings.Count(w, "語") != 15 {
		t.Errorf("wide characters survive wrapping: %q", w)
	}
}

func TestHeightMatchesWhatIsDrawn(t *testing.T) {
	for _, s := range []string{"", "a", strings.Repeat("x", 25), strings.Repeat("x", 26), strings.Repeat("y", 200), strings.Repeat("日", 40), "a\nb", strings.Repeat("😀", 30)} {
		for _, w := range []int{12, 20, 33, 60} {
			m := build(t, `{"k":`+jsonString(s)+`}`, w, 40)
			for i := 0; i < m.Tree().Len(); i++ {
				n := m.Tree().Node(i)
				if n.Kind == jsontree.String {
					if got, drawn := m.height(n, m.bodyW()), len(m.nodeLines(i, m.bodyW())); got != drawn {
						t.Errorf("width %d, %q: height says %d, %d lines drawn", w, s, got, drawn)
					}
				}
			}
		}
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestTheLayoutIsWorkedOutAgainWhenFoldsChange(t *testing.T) {
	m := build(t, `{"a":{"s":"`+strings.Repeat("x", 300)+`"},"b":1}`, 30, 40)
	open := m.total()
	m = press(m, "down")
	m = press(m, "left") // fold a
	if m.total() >= open {
		t.Errorf("folding a removes its wrapped lines: %d -> %d", open, m.total())
	}
	m = press(m, "right")
	if m.total() != open {
		t.Errorf("and unfolding restores them: %d", m.total())
	}
}

// ---- search ----------------------------------------------------------------

const searchDoc = `{"name":"Ann Lee","tags":["lee","zed"],"deep":{"inner":{"lee":"hidden"}},"n":10,"note":"nothing"}`

func typeText(m Model, s string) Model {
	for _, r := range s {
		m = press(m, string(r))
	}
	return m
}

func TestSlashSearchesKeysAndValuesAsYouTypeAndJumpsToTheFirstMatch(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(m, "/")
	if !m.Editing() {
		t.Fatal("/ opens the search box")
	}
	m = typeText(m, "lee")
	if m.Matches() != 3 {
		t.Errorf("Ann Lee, the array element, and the key lee: %d matches", m.Matches())
	}
	if at(m) != "name" {
		t.Errorf("the cursor jumps to the first match: %s", at(m))
	}
	if !strings.Contains(joined(m), "/ lee ") || !strings.Contains(joined(m), "1/3") {
		t.Errorf("the box and the counter are drawn:\n%s", joined(m))
	}
	m = press(m, "enter")
	if m.Editing() || m.Query() != "lee" {
		t.Error("enter keeps the search and leaves the box")
	}
	if !strings.Contains(joined(m), "/lee") || !strings.Contains(joined(m), "n next") {
		t.Errorf("the search stays visible:\n%s", joined(m))
	}
}

func TestNAndShiftNCycleThroughMatchesAndWrap(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = typeText(press(m, "/"), "lee")
	m = press(m, "enter")
	var seen []string
	for i := 0; i < 4; i++ {
		seen = append(seen, at(m))
		m = press(m, "n")
	}
	if got := strings.Join(seen, " "); got != "name [0] lee name" {
		t.Errorf("n goes forward through the document and wraps: %s", got)
	}
	// The cursor is on [0] now. N goes back, and past the first match wraps to the last.
	m = press(m, "N")
	if at(m) != "name" {
		t.Errorf("N goes back: %s", at(m))
	}
	m = press(m, "N")
	if n := m.Tree().Node(m.Cursor()); n.Key != "lee" {
		t.Errorf("N past the first match wraps to the last: %s", at(m))
	}
	// n and N without a search do nothing.
	e := build(t, searchDoc, 60, 20)
	cur := e.Cursor()
	e = press(press(e, "n"), "N")
	if e.Cursor() != cur {
		t.Error("no search, no movement")
	}
}

func TestSearchUnfoldsWhatHidesAMatchAndMarksMatches(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(m, "g")
	m.Tree().CollapseFrom(1) // everything below the root is folded
	m.snap()
	if strings.Contains(joined(m), "hidden") || strings.Contains(joined(m), `"inner"`) {
		t.Fatal("folded to begin with")
	}
	m = typeText(press(m, "/"), "hidden")
	m = press(m, "enter")
	if !strings.Contains(joined(m), `"hidden"`) {
		t.Errorf("the folds around the match opened:\n%s", joined(m))
	}
	if at(m) != "lee" {
		t.Errorf("the cursor is on the match: %s", at(m))
	}
	// Matching lines are drawn in the match colour (#FFC857).
	m = typeText(press(m, "/"), "ann")
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(ansi.Strip(l), "Ann Lee") && !strings.Contains(l, "255;200;87") {
			t.Error("the matching value is marked")
		}
	}
}

func TestSearchIsCaseInsensitiveAndSaysWhenNothingMatches(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = typeText(press(m, "/"), "ANN")
	if m.Matches() != 1 {
		t.Errorf("case does not matter: %d", m.Matches())
	}
	m = typeText(m, "zzz")
	if m.Matches() != 0 || !strings.Contains(joined(m), "no match") {
		t.Errorf("a miss is said:\n%s", joined(m))
	}
	if m.Cursor() != 0 {
		t.Errorf("with no match the cursor stays where it was: %d", m.Cursor())
	}
	// Numbers and booleans match by their text, containers by their key only.
	m = build(t, searchDoc, 60, 20)
	m = typeText(press(m, "/"), "10")
	if at(m) != "n" {
		t.Errorf("a number: %s", at(m))
	}
	m = build(t, searchDoc, 60, 20)
	m = typeText(press(m, "/"), "deep")
	if at(m) != "deep" || m.Matches() != 1 {
		t.Errorf("a container matches by its key: %s %d", at(m), m.Matches())
	}
}

func TestEscInTheSearchBoxRestoresTheCursorAndClears(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(m, "down")
	m = press(m, "down")
	origin := m.Cursor()
	m = typeText(press(m, "/"), "hidden")
	if m.Cursor() == origin {
		t.Fatal("the search moved the cursor")
	}
	m = press(m, "esc")
	if m.Editing() || m.Query() != "" || m.Matches() != 0 || m.Cursor() != origin {
		t.Errorf("esc cancels: cursor back at %d (was %d), query %q", m.Cursor(), origin, m.Query())
	}
}

func TestEscAfterAcceptingTakesTheSearchAwayThenLeavesTheViewer(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(typeText(press(m, "/"), "lee"), "enter")
	cur := m.Cursor()
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || m.Query() != "" || m.Cursor() != cur {
		t.Error("the first esc clears the search and leaves the cursor")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd == nil {
		t.Fatal("the next esc leaves")
	}
	if _, ok := cmd().(BlurMsg); !ok {
		t.Error("BlurMsg")
	}
}

func TestTheSearchBoxCapturesEveryLetter(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(m, "/")
	m = typeText(m, "yjknNgGq/")
	if m.Query() != "yjknNgGq/" {
		t.Errorf("keys are text in the box: %q", m.Query())
	}
	if m.Cursor() != 0 {
		t.Error("and nothing else happened")
	}
	// Editing keys work: backspace, word delete.
	m = press(m, "esc")
	m = typeText(press(m, "/"), "ann lee")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Query() != "ann le" {
		t.Errorf("backspace: %q", m.Query())
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl})
	if m.Query() != "ann " {
		t.Errorf("ctrl+w: %q", m.Query())
	}
}

func TestASearchCarriesOverToTheNextDocument(t *testing.T) {
	m := build(t, searchDoc, 60, 20)
	m = press(typeText(press(m, "/"), "lee"), "enter")
	m.SetDoc(mustParse(t, `{"name":"Bob Lee","other":"x"}`), nil)
	if m.Query() != "lee" || m.Matches() != 1 {
		t.Errorf("the same search over the next row: %q, %d matches", m.Query(), m.Matches())
	}
	m.SetDoc(mustParse(t, `{"name":"Bob"}`), nil)
	if m.Matches() != 0 || !strings.Contains(joined(m), "no match") {
		t.Error("and it finds nothing there")
	}
	m.SetMessage("loading…")
	if m.Matches() != 0 || m.Editing() {
		t.Error("a message clears the matches")
	}
}

func TestTheSearchBarTakesALineFromTheBody(t *testing.T) {
	m := build(t, row, 50, 12)
	body := m.bodyH()
	m = press(m, "/")
	if m.bodyH() != body-1 {
		t.Errorf("the bar costs one line: %d -> %d", body, m.bodyH())
	}
	for y, l := range strings.Split(m.View(), "\n") {
		if ansi.StringWidth(l) != 50 {
			t.Fatalf("line %d is %d wide", y, ansi.StringWidth(l))
		}
	}
	m = press(m, "esc")
	if m.bodyH() != body {
		t.Error("and gives it back")
	}
}

// ---- yank --------------------------------------------------------------------

func yank(t *testing.T, m Model, keys ...string) (YankMsg, bool) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		switch k {
		case "esc":
			m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		default:
			m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
		}
	}
	if cmd == nil {
		return YankMsg{}, false
	}
	msg, ok := cmd().(YankMsg)
	return msg, ok
}

func toKey(t *testing.T, m Model, key string) Model {
	t.Helper()
	m = press(m, "g")
	for i := 0; i < 100; i++ {
		n := m.Tree().Node(m.Cursor())
		if n.HasKey && n.Key == key {
			return m
		}
		m = press(m, "down")
	}
	t.Fatalf("no key %s", key)
	return m
}

func TestYYCopiesTheValueUnquotedForStringsAndAsJSONForContainers(t *testing.T) {
	m := build(t, `{"s":"Ann \"A\" Lee","n":12.50,"b":true,"z":null,"o":{"k":[1,"two"]},"e":[]}`, 60, 30)
	cases := map[string]string{
		"s": `Ann "A" Lee`,
		"n": "12.50",
		"b": "true",
		"z": "null",
		"o": "{\n  \"k\": [\n    1,\n    \"two\"\n  ]\n}",
		"e": "[]",
	}
	for key, want := range cases {
		got, ok := yank(t, toKey(t, m, key), "y", "y")
		if !ok || got.Text != want || got.What != "value" {
			t.Errorf("yy on %s: %+v, want %q", key, got, want)
		}
	}
	// yv is the same as yy, and the root is the whole row.
	if got, _ := yank(t, press(m, "g"), "y", "v"); !strings.HasPrefix(got.Text, "{\n  \"s\": ") {
		t.Errorf("the root copies the whole row: %q", got.Text)
	}
}

func TestYankingPathsKeysAndBoth(t *testing.T) {
	m := build(t, `{"user":{"first name":"Ann","tags":["a","b"]},"id":7}`, 60, 30)
	m = toKey(t, m, "first name")
	if got, _ := yank(t, m, "y", "p"); got.Text != `.user["first name"]` || got.What != "path" {
		t.Errorf("path: %+v", got)
	}
	if got, _ := yank(t, m, "y", "k"); got.Text != "first name" || got.What != "key" {
		t.Errorf("key: %+v", got)
	}
	if got, _ := yank(t, m, "y", "b"); got.Text != "first name: Ann" || got.What != "key and value" {
		t.Errorf("both: %+v", got)
	}
	// An array element: its path has the index, its key is the index.
	m = press(toKey(t, m, "tags"), "down")
	m = press(m, "down")
	if got, _ := yank(t, m, "y", "p"); got.Text != ".user.tags[1]" {
		t.Errorf("element path: %q", got.Text)
	}
	if got, _ := yank(t, m, "y", "k"); got.Text != "1" {
		t.Errorf("element key: %q", got.Text)
	}
	if got, _ := yank(t, press(m, "g"), "y", "p"); got.Text != "." {
		t.Errorf("the root's path: %q", got.Text)
	}
}

func TestYankingFromAClosingBracketCopiesTheContainer(t *testing.T) {
	m := build(t, `{"o":{"k":1}}`, 60, 30)
	m = press(m, "G") // the root's closing bracket
	if got, _ := yank(t, m, "y", "y"); !strings.HasPrefix(got.Text, "{\n  \"o\": {") {
		t.Errorf("the whole row: %q", got.Text)
	}
	m = toKey(t, m, "k")
	m = press(m, "down") // the closing bracket of o
	if got, _ := yank(t, m, "y", "p"); got.Text != ".o" {
		t.Errorf("the container's path: %q", got.Text)
	}
}

func TestYWaitsForItsSecondKeyAndShowsThePrompt(t *testing.T) {
	m := build(t, row, 60, 20)
	m = press(m, "y")
	if !strings.Contains(joined(m), "copy:  y value   p path   k key") {
		t.Errorf("the prompt:\n%s", joined(m))
	}
	// Another key cancels without doing anything else.
	m2, cmd := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if cmd != nil || m2.Cursor() != m.Cursor() {
		t.Error("an unknown second key cancels, and is not obeyed")
	}
	if strings.Contains(joined(m2), "copy:") {
		t.Error("the prompt is gone")
	}
	// esc cancels too, and does not leave the viewer.
	m3, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || strings.Contains(joined(m3), "copy:") {
		t.Error("esc only cancels the yank")
	}
	// Losing the keyboard cancels it.
	m.SetFocused(false)
	if strings.Contains(joined(m), "copy:") {
		t.Error("blur cancels")
	}
}

func TestZTogglesWrapping(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12)
	m := build(t, `{"s":"`+long+`","k":1}`, 40, 30)
	wrapped := m.total()
	m = press(m, "z")
	if m.Wrapped() || m.total() >= wrapped {
		t.Errorf("z cuts long strings to one line: wrapped=%v total %d (was %d)", m.Wrapped(), m.total(), wrapped)
	}
	if got := textOf(t, m, "s"); !strings.Contains(got, "…") || strings.Count(got, "\n") != 1 {
		t.Errorf("an unwrapped string is one line ending in …: %q", got)
	}
	m = press(m, "z")
	if !m.Wrapped() || m.total() != wrapped {
		t.Errorf("z again wraps: %d, want %d", m.total(), wrapped)
	}
}

// Two rows' documents are different trees that can be at the same version; the
// layout worked out for the first must never be used for the second. (Stepping
// through rows whose nested values differ in size panicked with an index out of
// range in reveal.)
func TestANewDocumentNeverReusesTheLayoutOfTheLast(t *testing.T) {
	small := `{"a":1,"b":[1,2]}`
	var big strings.Builder
	big.WriteString(`{"a":1,"b":[`)
	for i := 0; i < 60; i++ {
		if i > 0 {
			big.WriteString(",")
		}
		big.WriteString(strconv.Itoa(i))
	}
	big.WriteString(`]}`)

	m := build(t, small, 40, 10)
	_ = m.total() // the layout of the small document is now cached
	tr, err := jsontree.Parse([]byte(big.String()))
	if err != nil {
		t.Fatal(err)
	}
	// Reach into the same cache a Tab's copy of the model would share.
	m.SetDoc(tr, []jsontree.Part{{Key: "b", Obj: true}, {Idx: 50}})
	if got, want := m.total(), tr.Visible(); got != want {
		t.Errorf("the layout covers the new document: %d lines, want %d", got, want)
	}
	m = press(m, "down")
	m = press(m, "up")
}
