package viewer

import (
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/jsontree"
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

func TestLongValuesAreCutNotWrapped(t *testing.T) {
	m := build(t, `{"s":"`+strings.Repeat("abcdefghij", 5000)+`","k":1}`, 40, 10)
	for _, l := range screen(m) {
		if ansi.StringWidth(l) != 40 {
			t.Fatalf("%q", l)
		}
	}
	if !strings.Contains(joined(m), "…") {
		t.Error("a long string ends in …")
	}
	if !strings.Contains(joined(m), `"k": 1`) {
		t.Error("and the next line is still there")
	}
}

// toLine moves the cursor down until pred holds.
func toLine(t *testing.T, m Model, pred func(jsontree.Node) bool) Model {
	t.Helper()
	m = press(m, "g")
	for i := 0; i < 100; i++ {
		if pred(m.Tree().Node(m.Cursor())) {
			return m
		}
		m = press(m, "down")
	}
	t.Fatal("line not found")
	return m
}

// closeOf matches the closing bracket of the container with this key.
func closeOf(tr *jsontree.Tree, key string) func(jsontree.Node) bool {
	return func(n jsontree.Node) bool {
		return n.Kind == jsontree.Close && tr.Node(int(n.Parent)).Key == key
	}
}

func TestTheCursorCanSitOnAClosingBracket(t *testing.T) {
	m := build(t, row, 50, 20)
	m = toLine(t, m, closeOf(m.Tree(), "tags"))
	if n := m.Tree().Node(m.Cursor()); n.Kind != jsontree.Close {
		t.Fatalf("on tags' closing bracket: %+v", n)
	}
	// It is drawn as the highlighted line.
	hl := 0
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "48;2;15;74;90") {
			hl++
			if !strings.Contains(ansi.Strip(l), "]") {
				t.Errorf("the highlighted line is the bracket: %q", ansi.Strip(l))
			}
		}
	}
	if hl != 1 {
		t.Errorf("one highlighted line, got %d", hl)
	}
}

func TestLeftOnAClosingBracketFoldsTheContainerAndMovesToIt(t *testing.T) {
	m := build(t, row, 50, 20)
	full := m.Tree().Visible()
	m = toLine(t, m, closeOf(m.Tree(), "tags"))
	m = press(m, "left")
	if m.Tree().Visible() != full-3 { // two elements and the closing bracket
		t.Errorf("tags folded: %d -> %d", full, m.Tree().Visible())
	}
	if at(m) != "tags" || !m.Tree().Node(m.Cursor()).Collapsed {
		t.Errorf("the cursor is on the folded container: %s", at(m))
	}
	// And the closing bracket of the root folds the whole row.
	m = press(m, "G")
	m = press(m, "left")
	if m.Tree().Visible() != 1 || m.Cursor() != 0 {
		t.Errorf("the root folds from its closing bracket: %d lines, cursor %d", m.Tree().Visible(), m.Cursor())
	}
	m = press(m, "right")
	if m.Tree().Visible() != full-3 && m.Tree().Visible() != full {
		t.Errorf("right unfolds it: %d", m.Tree().Visible())
	}
}

func TestRightOnAClosingBracketDoesNothingAndShiftArrowsActOnTheContainer(t *testing.T) {
	m := build(t, row, 50, 20)
	full := m.Tree().Visible()
	m = toLine(t, m, closeOf(m.Tree(), "meta"))
	cur := m.Cursor()
	m = press(m, "right")
	if m.Cursor() != cur || m.Tree().Visible() != full {
		t.Error("right on a closing bracket changes nothing")
	}
	m = press(m, "shift+left") // fold everything inside meta; the cursor stays on the bracket
	if !strings.Contains(joined(m), `▸ "n"`) || m.Cursor() != cur {
		t.Errorf("shift+left folds inside the container and the cursor stays:\n%s", joined(m))
	}
	m = press(m, "shift+right")
	if strings.Contains(joined(m), "▸") {
		t.Error("shift+right opens everything beneath")
	}
}

func TestACursorOnAClosingBracketSurvivesItsContainerFoldingElsewhere(t *testing.T) {
	m := build(t, row, 50, 20)
	m = toLine(t, m, closeOf(m.Tree(), "meta"))
	m.Tree().Collapse(m.Tree().Find([]jsontree.Part{{Key: "meta", Obj: true}}))
	m.snap()
	if m.Tree().At(m.Tree().PosOf(m.Cursor())) != m.Cursor() {
		t.Error("snapped onto a line that is showing")
	}
}
