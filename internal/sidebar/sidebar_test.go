package sidebar

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/source"
)

// stub is a connection whose listing the test controls.
type stub struct {
	name string
	kind string // "" means a saved connection ("stub"); "file" makes a flat entry
	objs []connection.Object
	err  error
	// calls counts listings, so retries can be seen.
	calls *int
}

func (s stub) Name() string { return s.name }
func (s stub) Kind() string {
	if s.kind != "" {
		return s.kind
	}
	return "stub"
}
func (s stub) Objects(context.Context) ([]connection.Object, error) {
	if s.calls != nil {
		*s.calls++
	}
	return s.objs, s.err
}
func (s stub) Open(context.Context, connection.Object) (source.Source, error) { return nil, nil }

func objs(names ...string) []connection.Object {
	var out []connection.Object
	for i, n := range names {
		out = append(out, connection.Object{Name: n, Count: (i + 1) * 100})
	}
	return out
}

const (
	ox, oy = 3, 0 // the sidebar's origin: not (0,0), so coordinate bugs show
)

// drive runs cmds the way the program would, feeding every result to Update.
func drive(m Model, cmds ...tea.Cmd) (Model, []tea.Msg) {
	var seen []tea.Msg
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			cmds = append(cmds, msg...)
		default:
			seen = append(seen, msg)
			var next tea.Cmd
			m, next = m.Update(msg)
			cmds = append(cmds, next)
		}
	}
	return m, seen
}

func build(w, h int, conns ...connection.Connection) Model {
	m := New(conns)
	m.SetRect(image.Rect(ox, oy, ox+w, oy+h))
	m, _ = drive(m, m.Init())
	// Servers only connect when opened; most tests want them listed.
	for i, c := range conns {
		if !connection.OneOff(c) {
			m, _ = drive(m, m.Expand(i))
		}
	}
	return m
}

func screen(m Model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

// at is the screen position of tree row i (accounting for the scroll offset).
func at(m Model, i int) (x, y int) { return ox + 3, oy + treeTop + i - m.offset }

func click(m Model, x, y int) (Model, tea.Cmd) {
	return m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func key(m Model, s string) (Model, tea.Cmd) {
	switch s {
	case "enter":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "esc":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	case "backspace":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	case "down":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	case "up":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	case "left":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	case "right":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	case "pgdown":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	case "pgup":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	case "home":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	case "end":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	case "ctrl+u":
		return m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	}
	return m.Update(tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = key(m, string(r))
	}
	return m
}

func two() []connection.Connection {
	return []connection.Connection{
		stub{name: "people.csv", objs: []connection.Object{{Name: "people.csv", Count: 1250}}},
		stub{name: "books.json", objs: []connection.Object{{Name: "books.json", Count: 7}}},
	}
}

func TestTreeShowsConnectionsObjectsAndCounts(t *testing.T) {
	m := build(30, 12, two()...)
	lines := screen(m)
	want := []string{
		" Tables",
		" / filter",
		"",
		" ▾ people.csv",
		"    people.csv" + strings.Repeat(" ", 10) + "1,250", // right-aligned, one cell of padding after
		" ▾ books.json",
		"    books.json" + strings.Repeat(" ", 14) + "7",
	}
	for i, w := range want {
		if got := strings.TrimRight(lines[i], " "); got != w {
			t.Errorf("line %d = %q, want %q", i, got, w)
		}
	}
	// Counts are right-aligned with one cell of padding.
	if !strings.HasSuffix(lines[4], "1,250 ") || !strings.HasSuffix(lines[6], "    7 ") {
		t.Errorf("counts: %q %q", lines[4], lines[6])
	}
	if n := len(m.rows()); n != 4 {
		t.Errorf("rows %d", n)
	}
}

func TestUnknownCountsShowNothing(t *testing.T) {
	m := build(30, 8, stub{name: "x", objs: []connection.Object{{Name: "thing", Count: -1}}})
	if l := strings.TrimRight(screen(m)[4], " "); l != "    thing" {
		t.Errorf("%q", l)
	}
}

func TestLongNamesAreCutAndKeepTheirCount(t *testing.T) {
	m := build(24, 8, stub{name: "c", objs: []connection.Object{{Name: "a_really_quite_long_table_name", Count: 99}}})
	l := screen(m)[4]
	if !strings.Contains(l, "…") || !strings.HasSuffix(l, "99 ") || ansi.StringWidth(l) != 24 {
		t.Errorf("%q (%d wide)", l, ansi.StringWidth(l))
	}
}

func TestExpandAndCollapse(t *testing.T) {
	m := build(30, 12, two()...)
	x, y := at(m, 0)
	m, cmd := click(m, x, y) // the connection row
	if cmd != nil {
		t.Error("toggling a connection sends nothing")
	}
	lines := screen(m)
	if strings.Contains(strings.Join(lines, "\n"), "1,250") || !strings.Contains(lines[3], "▸ people.csv") {
		t.Errorf("collapsed:\n%s", strings.Join(lines, "\n"))
	}
	if n := len(m.rows()); n != 3 {
		t.Errorf("rows %d", n)
	}
	m, _ = click(m, x, y)
	if !strings.Contains(screen(m)[3], "▾ people.csv") || len(m.rows()) != 4 {
		t.Error("expanded again")
	}
}

func TestFilter(t *testing.T) {
	conns := []connection.Connection{
		stub{name: "prod", objs: objs("alpha", "beta", "gamma")},
		stub{name: "staging", objs: objs("alpha", "delta")},
		stub{name: "empty", objs: nil},
	}
	m := build(30, 14, conns...)
	m.SetFocused(true)

	text := func() string { return strings.Join(screen(m), "\n") }
	m, _ = key(m, "/")
	if !m.Editing() || !strings.Contains(screen(m)[1], "/  ") {
		t.Fatalf("editing: %v %q", m.Editing(), screen(m)[1])
	}

	// Object names match, case-insensitively; only matches (and their connections) remain.
	m = typeText(m, "BET")
	if m.Filter() != "BET" {
		t.Fatalf("filter %q", m.Filter())
	}
	if got := text(); !strings.Contains(got, "prod") || !strings.Contains(got, "beta") ||
		strings.Contains(got, "alpha") || strings.Contains(got, "staging") || strings.Contains(got, "empty") {
		t.Errorf("filter BET:\n%s", got)
	}
	// A connection whose own name matches shows all its objects.
	m, _ = key(m, "ctrl+u")
	m = typeText(m, "stag")
	if got := text(); !strings.Contains(got, "staging") || !strings.Contains(got, "alpha") || !strings.Contains(got, "delta") || strings.Contains(got, "prod") {
		t.Errorf("filter stag:\n%s", got)
	}
	// Nothing matches: an empty tree.
	m = typeText(m, "zzz")
	if n := len(m.rows()); n != 0 {
		t.Errorf("rows for no match: %d", n)
	}
	// Backspace edits; letters that are commands elsewhere (q r ?) are just letters.
	for i := 0; i < 3; i++ {
		m, _ = key(m, "backspace")
	}
	if m.Filter() != "stag" {
		t.Errorf("after backspace %q", m.Filter())
	}
	m, _ = key(m, "ctrl+u")
	m = typeText(m, "q?r")
	if m.Filter() != "q?r" || !m.Editing() {
		t.Errorf("command letters while editing: %q editing=%v", m.Filter(), m.Editing())
	}
	// Enter keeps the filter and gives the keys back; esc clears it.
	m, _ = key(m, "enter")
	if m.Editing() || m.Filter() != "q?r" {
		t.Errorf("enter: editing=%v filter=%q", m.Editing(), m.Filter())
	}
	m, _ = key(m, "esc")
	if m.Filter() != "" || len(m.rows()) != 4+3+2 { // prod and its 3, staging and its 2, empty and its placeholder row
		t.Errorf("esc: filter %q rows %d", m.Filter(), len(m.rows()))
	}
}

func TestFilteringExpandsCollapsedConnections(t *testing.T) {
	m := build(30, 12, stub{name: "prod", objs: objs("alpha", "beta")})
	x, y := at(m, 0)
	m, _ = click(m, x, y) // collapse
	if len(m.rows()) != 1 {
		t.Fatal("collapsed")
	}
	m.SetFocused(true)
	m, _ = key(m, "/")
	m = typeText(m, "beta")
	if got := strings.Join(screen(m), "\n"); !strings.Contains(got, "beta") {
		t.Errorf("a match inside a collapsed connection is shown:\n%s", got)
	}
}

func TestFilterBoxClickAndFocusLoss(t *testing.T) {
	m := build(30, 12, two()...)
	m, _ = click(m, ox+4, oy+filterY)
	if !m.Editing() {
		t.Fatal("clicking the filter box starts editing")
	}
	x, y := at(m, 0)
	m, _ = click(m, x, y)
	if m.Editing() {
		t.Error("clicking the tree stops editing")
	}
	m, _ = click(m, ox+4, oy+filterY)
	m.SetFocused(false)
	if m.Editing() {
		t.Error("losing focus stops editing")
	}
}

func TestTheFilterBoxKeepsTheEndOfLongText(t *testing.T) {
	m := build(16, 8, two()...)
	m, _ = click(m, ox+4, oy+filterY)
	m = typeText(m, "an extremely long filter text")
	l := screen(m)[filterY]
	if ansi.StringWidth(l) != 16 || !strings.Contains(l, "text ") {
		t.Errorf("%q", l)
	}
}

func TestLoadingErrorAndRetry(t *testing.T) {
	calls := 0
	bad := stub{name: "bad.json", err: errors.New("boom"), calls: &calls}
	m := New([]connection.Connection{bad, stub{name: "ok", objs: objs("t")}})
	m.SetRect(image.Rect(ox, oy, ox+30, oy+12))
	open0, open1 := m.Expand(0), m.Expand(1) // opening them is what connects

	// Before the listings arrive, both show a loading row.
	text := strings.Join(screen(m), "\n")
	if strings.Count(text, "loading…") != 2 || strings.Count(text, "…") != 4 { // a loading row under each, and a … on each connection row
		t.Errorf("loading state:\n%s", text)
	}

	m, _ = drive(m, m.Init(), open0, open1)
	lines := screen(m)
	if !strings.Contains(lines[3], "bad.json") || !strings.HasSuffix(strings.TrimRight(lines[3], " "), "!") || !strings.Contains(lines[4], "! boom") {
		t.Fatalf("error state:\n%s", strings.Join(lines, "\n"))
	}
	if calls != 1 {
		t.Fatalf("listed %d times", calls)
	}

	// Clicking the error row retries; it fails again and is shown again.
	x, y := at(m, 1)
	var cmd tea.Cmd
	m, cmd = click(m, x, y)
	if cmd == nil || !strings.Contains(strings.Join(screen(m), "\n"), "loading…") {
		t.Error("retrying shows the loading row at once")
	}
	m, _ = drive(m, cmd)
	if calls != 2 || !strings.Contains(strings.Join(screen(m), "\n"), "! boom") {
		t.Errorf("after the retry: calls=%d", calls)
	}

	// The r key retries too, once the connection is fixed it loads.
	bad.err, bad.objs = nil, objs("fixed")
	m.entries[0].conn = bad
	m.SetFocused(true)
	m.cursor = 1 // the error row
	m, cmd = key(m, "r")
	m, _ = drive(m, cmd)
	if got := strings.Join(screen(m), "\n"); !strings.Contains(got, "fixed") || strings.Contains(got, "boom") {
		t.Errorf("after fixing:\n%s", got)
	}
}

func TestEmptyConnection(t *testing.T) {
	m := build(30, 8, stub{name: "nothing"})
	if l := strings.TrimRight(screen(m)[4], " "); l != "    (nothing to open)" {
		t.Errorf("%q", l)
	}
	if x, y := at(m, 1); true {
		if _, cmd := click(m, x, y); cmd != nil {
			t.Error("the empty row is not clickable")
		}
	}
}

func TestFailMarksAConnection(t *testing.T) {
	m := build(30, 8, two()...)
	m.Fail(1, errors.New("could not open"))
	if got := strings.Join(screen(m), "\n"); !strings.Contains(got, "! could not open") {
		t.Errorf("%s", got)
	}
	m.Fail(9, errors.New("x")) // out of range: ignored
	m.Fail(-1, errors.New("x"))
}

func TestClickingAnObjectOpensIt(t *testing.T) {
	m := build(30, 12, two()...)
	x, y := at(m, 3) // books.json's object
	m, cmd := click(m, x, y)
	if cmd == nil {
		t.Fatal("no command")
	}
	msg, ok := cmd().(OpenMsg)
	if !ok || msg.Conn != 1 || msg.Object.Name != "books.json" || msg.Object.Count != 7 {
		t.Fatalf("%+v %v", msg, ok)
	}
	if m.Cursor() != 3 {
		t.Errorf("the cursor follows the click: %d", m.Cursor())
	}
	// Other buttons do nothing.
	if _, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}); cmd != nil {
		t.Error("only the left button opens")
	}
}

func TestKeyboardNavigation(t *testing.T) {
	m := build(30, 12, stub{name: "a", objs: objs("a1", "a2")}, stub{name: "b", objs: objs("b1")})
	m.SetFocused(true)
	pos := func() int { return m.Cursor() }
	for _, c := range []struct {
		key  string
		want int
	}{
		{"down", 1}, {"j", 2}, {"k", 1}, {"up", 0}, {"up", 0}, // clamps at the top
		{"G", 4}, {"down", 4}, {"g", 0}, {"end", 4}, {"home", 0},
	} {
		m, _ = key(m, c.key)
		if pos() != c.want {
			t.Fatalf("after %q the cursor is %d, want %d", c.key, pos(), c.want)
		}
	}

	// left on a child goes to its connection; left again collapses; right expands.
	m, _ = key(m, "down")
	m, _ = key(m, "down") // a2
	m, _ = key(m, "left")
	if pos() != 0 {
		t.Errorf("left from a child goes to the connection: %d", pos())
	}
	m, _ = key(m, "left")
	if len(m.rows()) != 3 {
		t.Errorf("left on an expanded connection collapses it: %d rows", len(m.rows()))
	}
	m, _ = key(m, "right")
	if len(m.rows()) != 5 {
		t.Errorf("right on a collapsed connection expands it: %d rows", len(m.rows()))
	}
	m, _ = key(m, "right") // already open: steps into it
	if pos() != 1 {
		t.Errorf("right on an open connection steps in: %d", pos())
	}

	// enter and space open the object under the cursor, and toggle a connection.
	for _, k := range []string{"enter", " "} {
		_, cmd := key(m, k)
		if cmd == nil {
			t.Fatalf("%q on an object sends nothing", k)
		}
		if msg, ok := cmd().(OpenMsg); !ok || msg.Object.Name != "a1" {
			t.Errorf("%q: %+v", k, cmd())
		}
	}
	if _, cmd := key(m, "right"); cmd != nil {
		t.Error("right on an object opens nothing")
	}
}

func TestEscClearsAFilterWithoutEditing(t *testing.T) {
	m := build(30, 12, two()...)
	m.SetFocused(true)
	m, _ = key(m, "/")
	m = typeText(m, "peo")
	m, _ = key(m, "enter")
	m, _ = key(m, "esc")
	if m.Filter() != "" || len(m.rows()) != 4 {
		t.Errorf("filter %q rows %d", m.Filter(), len(m.rows()))
	}
}

// many builds a sidebar tall enough to need scrolling.
func many(n, h int) Model {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("table_%02d", i)
	}
	return build(30, h, stub{name: "db", objs: objs(names...)})
}

func TestScrollingWheelAndKeyboard(t *testing.T) {
	m := many(40, 12) // 9 tree rows, 41 rows in all
	if m.Offset() != 0 || len(m.rows()) != 41 {
		t.Fatalf("offset %d rows %d", m.Offset(), len(m.rows()))
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: ox + 5, Y: oy + 6, Button: tea.MouseWheelDown})
	if m.Offset() != 3 {
		t.Errorf("wheel down: %d", m.Offset())
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: ox + 5, Y: oy + 6, Button: tea.MouseWheelUp})
	m, _ = m.Update(tea.MouseWheelMsg{X: ox + 5, Y: oy + 6, Button: tea.MouseWheelUp})
	if m.Offset() != 0 {
		t.Errorf("wheel up clamps at the top: %d", m.Offset())
	}
	for i := 0; i < 20; i++ {
		m, _ = m.Update(tea.MouseWheelMsg{X: ox + 5, Y: oy + 6, Button: tea.MouseWheelDown})
	}
	if m.Offset() != 41-9 {
		t.Errorf("wheel down clamps at the end: %d", m.Offset())
	}
	// The wheel outside the sidebar does nothing.
	m2, _ := m.Update(tea.MouseWheelMsg{X: 0, Y: 5, Button: tea.MouseWheelUp})
	if m2.Offset() != m.Offset() {
		t.Error("the wheel elsewhere must not scroll the tree")
	}

	// The keyboard cursor stays on screen.
	m = many(40, 12)
	m.SetFocused(true)
	for i := 0; i < 25; i++ {
		m, _ = key(m, "down")
		if m.Cursor() < m.Offset() || m.Cursor() >= m.Offset()+9 {
			t.Fatalf("cursor %d left the window [%d,%d)", m.Cursor(), m.Offset(), m.Offset()+9)
		}
	}
	m, _ = key(m, "g")
	if m.Offset() != 0 {
		t.Errorf("g returns to the top: %d", m.Offset())
	}
	m, _ = key(m, "pgdown")
	if m.Cursor() != 8 {
		t.Errorf("a page down moves one screenful less one: %d", m.Cursor())
	}
	m, _ = key(m, "G")
	if m.Cursor() != 40 || m.Offset() != 41-9 {
		t.Errorf("G: cursor %d offset %d", m.Cursor(), m.Offset())
	}
	m, _ = key(m, "pgup")
	if m.Cursor() != 32 {
		t.Errorf("pgup: %d", m.Cursor())
	}
}

func TestScrollbarAppearsOnlyWhenNeeded(t *testing.T) {
	short := build(30, 12, two()...)
	for _, l := range screen(short)[treeTop:] {
		if ansi.StringWidth(l) != 30 {
			t.Fatal("width")
		}
	}
	if short.hasBar(len(short.rows())) {
		t.Error("no scrollbar when everything fits")
	}
	long := many(40, 12)
	if !long.hasBar(len(long.rows())) {
		t.Fatal("a scrollbar is needed")
	}
	// The bar takes the last column; the tree content gives up one cell for it.
	for i, l := range screen(long)[treeTop:] {
		if ansi.StringWidth(l) != 30 {
			t.Fatalf("row %d is %d wide", i, ansi.StringWidth(l))
		}
	}
	canvas := lipgloss.NewCanvas(30, 12)
	canvas.Compose(lipgloss.NewLayer(long.View()))
	thumbCells := 0
	for y := treeTop; y < 12; y++ {
		if cell := canvas.CellAt(29, y); cell != nil && cell.Style.Bg != nil {
			if r, g, b, _ := cell.Style.Bg.RGBA(); r>>8 == 0x35 && g>>8 == 0x5a && b>>8 == 0x5f { // the thumb colour #355A5F
				thumbCells++
			}
		}
	}
	start, length := long.thumb(41)
	if thumbCells != length || start != 0 {
		t.Errorf("thumb drawn on %d rows, geometry says [%d,+%d)", thumbCells, start, length)
	}
}

func TestScrollbarThumbMath(t *testing.T) {
	m := many(40, 12)
	h := m.treeH()
	for off := 0; off <= 41-h; off++ {
		m.offset = off
		s, l := m.thumb(41)
		if s < 0 || l < 1 || s+l > h {
			t.Fatalf("offset %d: thumb [%d,+%d) outside the track of %d", off, s, l, h)
		}
	}
	m.offset = 0
	if s, _ := m.thumb(41); s != 0 {
		t.Errorf("top: %d", s)
	}
	m.offset = 41 - h
	if s, l := m.thumb(41); s+l != h {
		t.Errorf("bottom: thumb ends at %d of %d", s+l, h)
	}
}

func TestDraggingTheScrollbar(t *testing.T) {
	m := many(40, 12)
	barX := ox + 30 - 1
	top, bottom := oy+treeTop, oy+treeTop+m.treeH()-1

	// Grab the thumb at the top and drag it to the bottom (and past it).
	m, _ = click(m, barX, top)
	m, _ = m.Update(tea.MouseMotionMsg{X: barX, Y: bottom + 20, Button: tea.MouseLeft})
	if m.Offset() != 41-m.treeH() {
		t.Errorf("dragged to the end: offset %d", m.Offset())
	}
	// The pointer may leave the bar sideways; it keeps tracking.
	m, _ = m.Update(tea.MouseMotionMsg{X: ox, Y: top, Button: tea.MouseLeft})
	if m.Offset() != 0 {
		t.Errorf("dragged back to the top: offset %d", m.Offset())
	}
	m, _ = m.Update(tea.MouseReleaseMsg{X: ox, Y: top, Button: tea.MouseLeft})
	m, _ = m.Update(tea.MouseMotionMsg{X: barX, Y: bottom, Button: tea.MouseLeft})
	if m.Offset() != 0 {
		t.Error("a released drag must not resume")
	}

	// Clicking the bare track centres the thumb on the pointer.
	m, _ = click(m, barX, bottom)
	if m.Offset() == 0 {
		t.Error("a click on the track scrolls")
	}
	if !m.dragging {
		t.Error("and starts a drag")
	}
	// A lost release (buttonless motion) ends it.
	m, _ = m.Update(tea.MouseMotionMsg{X: barX, Y: top})
	if m.dragging {
		t.Error("buttonless motion ends the drag")
	}
	// A click on the bar never opens or toggles a row.
	m = many(40, 12)
	if _, cmd := click(m, barX, top+2); cmd != nil {
		t.Error("the scrollbar is not a row")
	}
}

func TestHitTestingUsesTheOffsetAndOrigin(t *testing.T) {
	m := many(40, 12)
	m.offset = 10
	x, y := at(m, 12) // row 12 is the 3rd visible line
	if got := m.rowAt(x, y); got != 12 {
		t.Errorf("rowAt = %d, want 12", got)
	}
	for _, p := range [][2]int{
		{ox - 1, y}, {ox + 30, y}, // left or right of the sidebar
		{x, oy + titleY}, {x, oy + filterY}, {x, oy + 2}, // title, filter box and the spacer are not rows
		{x, oy + 12}, // below the sidebar
	} {
		if got := m.rowAt(p[0], p[1]); got != -1 {
			t.Errorf("rowAt(%v) = %d, want -1", p, got)
		}
	}
	// Clicking blank space below the last row of a short tree does nothing.
	s := build(30, 12, two()...)
	if _, cmd := click(s, ox+3, oy+treeTop+9); cmd != nil {
		t.Error("blank space is not a row")
	}
}

func TestHoverCursorAndOpenHighlights(t *testing.T) {
	m := build(30, 12, two()...)
	plain := m.View()

	m, _ = m.Update(tea.MouseMotionMsg{X: ox + 3, Y: oy + treeTop + 1})
	hovered := m.View()
	if m.Hover() != 1 || hovered == plain || ansi.Strip(hovered) != ansi.Strip(plain) {
		t.Errorf("hover %d: it should change colour only", m.Hover())
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: 0, Y: 0})
	if m.Hover() != -1 || m.View() != plain {
		t.Error("leaving removes the hover")
	}

	// The keyboard cursor shows only while the sidebar has focus.
	m.cursor = 2
	if m.View() != plain {
		t.Error("an unfocused sidebar shows no cursor")
	}
	m.SetFocused(true)
	focused := m.View()
	if focused == plain || ansi.Strip(focused) != ansi.Strip(plain) {
		t.Error("a focused sidebar highlights the cursor row (and the title)")
	}

	// The open object has its own mark: an accent bar and the raised colour.
	m = build(30, 12, two()...)
	m.SetOpen(1, "books.json", true)
	lines := screen(m)
	if !strings.HasPrefix(lines[6], "▎") {
		t.Errorf("the open object carries the accent bar: %q", lines[6])
	}
	if strings.Contains(lines[4], "▎") {
		t.Error("only the open object is marked")
	}
	m.SetOpen(0, "", false)
	if strings.Contains(strings.Join(screen(m), ""), "▎") {
		t.Error("closing removes the mark")
	}
}

func TestViewIsAlwaysExactlyItsRectangle(t *testing.T) {
	states := map[string]func() Model{
		"two":     func() Model { return build(0, 0, two()...) },
		"many":    func() Model { return many(60, 10) },
		"loading": func() Model { m := New(two()); return m },
		"failed": func() Model {
			return build(0, 0, stub{name: "x", err: errors.New("a long error message that will not fit in the sidebar at all")})
		},
		"filter": func() Model { m := many(20, 10); m.filter = "table_1"; m.editing = true; return m },
		"hover": func() Model {
			m := many(20, 10)
			m.hover, m.cursor = 2, 3
			m.focused = true
			m.SetOpen(0, "table_01", true)
			return m
		},
		"none": func() Model { return New(nil) },
	}
	for name, mk := range states {
		for _, w := range []int{1, 5, 6, 7, 12, 16, 28, 60} {
			for _, h := range []int{1, 2, 3, 4, 10, 30} {
				m := mk()
				m.SetRect(image.Rect(ox, oy, ox+w, oy+h))
				lines := strings.Split(m.View(), "\n")
				if len(lines) != h {
					t.Fatalf("%s %dx%d: %d lines", name, w, h, len(lines))
				}
				for y, l := range lines {
					if got := ansi.StringWidth(l); got != w {
						t.Fatalf("%s %dx%d: line %d is %d wide: %q", name, w, h, y, got, ansi.Strip(l))
					}
				}
			}
		}
	}
	empty := New(nil)
	if empty.View() != "" {
		t.Error("no area renders nothing")
	}
}

func TestMessagesForOtherConnectionsAreIgnored(t *testing.T) {
	m := build(30, 8, two()...)
	before := m.View()
	m, _ = m.Update(ObjectsMsg{Conn: 9, Objects: objs("x")})
	m, _ = m.Update(ObjectsMsg{Conn: -1})
	if m.View() != before {
		t.Error("an unknown connection must not change anything")
	}
}

func TestNoConnections(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 30, 8))
	if len(m.rows()) != 0 {
		t.Error("no rows")
	}
	if _, cmd := m.Init(), 0; cmd != 0 {
		t.Error("nothing to load")
	}
	m, _ = key(m, "j")
	m, _ = key(m, "enter")
	m, _ = click(m, 3, treeTop)
}

func TestHighlightsStopShortOfThePanelEdge(t *testing.T) {
	m := build(30, 12, two()...)
	m.SetOpen(1, "books.json", true)
	m.SetFocused(true)
	m.cursor = 2
	m, _ = m.Update(tea.MouseMotionMsg{X: ox + 3, Y: oy + treeTop + 1})
	c := lipgloss.NewCanvas(30, 12)
	c.Compose(lipgloss.NewLayer(m.View()))
	for y := treeTop; y < 12; y++ {
		last := c.CellAt(29, y)
		if last == nil || last.Style.Bg == nil {
			t.Fatalf("row %d: no background in the last cell", y)
		}
		if r, g, b, _ := last.Style.Bg.RGBA(); r>>8 != 0x07 || g>>8 != 0x36 || b>>8 != 0x42 { // chrome #073642
			t.Errorf("row %d: the last cell is %02x%02x%02x, not the panel colour", y, r>>8, g>>8, b>>8)
		}
	}
}

// file is a one-off: its single object is named after it.
func file(name string, count int) stub {
	return stub{name: name, kind: connection.KindFile, objs: []connection.Object{{Name: name, Count: count}}}
}

func TestAFileIsOneFlatEntry(t *testing.T) {
	m := build(30, 12, file("clubs.csv", 91), file("example.csv", 1250))
	lines := screen(m)
	want := []string{
		"   clubs.csv" + strings.Repeat(" ", 15) + "91", // no chevron, no second line, the count right-aligned
		"   example.csv" + strings.Repeat(" ", 10) + "1,250",
	}
	for i, w := range want {
		if got := strings.TrimRight(lines[treeTop+i], " "); got != w {
			t.Errorf("row %d = %q, want %q", i, got, w)
		}
	}
	if strings.ContainsAny(strings.Join(lines, ""), "▾▸") {
		t.Error("a file has no chevron")
	}
	if n := len(m.rows()); n != 2 {
		t.Errorf("two files are two rows, got %d", n)
	}
	// Clicking the entry opens its object; there is nothing to expand.
	x, y := at(m, 1)
	_, cmd := click(m, x, y)
	if cmd == nil {
		t.Fatal("no command")
	}
	msg, ok := cmd().(OpenMsg)
	if !ok || msg.Conn != 1 || msg.Object.Name != "example.csv" || msg.Object.Count != 1250 {
		t.Errorf("%+v %v", msg, ok)
	}
}

func TestSavedConnectionsAreListedBeforeFilesAndKeepTheirIndex(t *testing.T) {
	// Given: file, server, file.
	m := build(30, 14,
		file("a.csv", 3),
		stub{name: "prod", objs: objs("books", "authors")},
		file("b.json", 2),
	)
	lines := screen(m)[treeTop:]
	want := []string{"▾ prod", "books", "authors", "a.csv", "b.json"}
	for i, w := range want {
		if !strings.Contains(lines[i], w) {
			t.Fatalf("row %d = %q, want %q\n%s", i, lines[i], w, strings.Join(lines, "\n"))
		}
	}
	// What the shell is told still uses the connection's own index.
	for row, wantConn := range map[int]int{1: 1, 3: 0, 4: 2} {
		x, y := at(m, row)
		_, cmd := click(m, x, y)
		if cmd == nil {
			t.Fatalf("row %d opens nothing", row)
		}
		if msg := cmd().(OpenMsg); msg.Conn != wantConn {
			t.Errorf("row %d opened connection %d, want %d", row, msg.Conn, wantConn)
		}
	}
}

func TestAFileThatFailsAndRetries(t *testing.T) {
	calls := 0
	bad := stub{name: "bad.json", kind: connection.KindFile, err: errors.New("boom"), calls: &calls}
	m := New([]connection.Connection{bad})
	m.SetRect(image.Rect(ox, oy, ox+30, oy+12))

	// While loading: the name and a "…", and no second line.
	loadingLines := screen(m)
	if !strings.HasSuffix(strings.TrimRight(loadingLines[treeTop], " "), "…") || strings.Contains(strings.Join(loadingLines, ""), "loading") {
		t.Errorf("loading: %q", loadingLines[treeTop])
	}
	m, _ = drive(m, m.Init())
	lines := screen(m)
	if !strings.HasSuffix(strings.TrimRight(lines[treeTop], " "), "!") || !strings.Contains(lines[treeTop+1], "! boom") {
		t.Fatalf("failed:\n%s", strings.Join(lines, "\n"))
	}
	// Clicking the file itself retries (and so does the error line).
	for _, row := range []int{0, 1} {
		x, y := at(m, row)
		var cmd tea.Cmd
		m, cmd = click(m, x, y)
		if cmd == nil {
			t.Fatalf("row %d: no retry", row)
		}
		m, _ = drive(m, cmd)
	}
	if calls != 3 {
		t.Errorf("listed %d times, want 3 (start and two retries)", calls)
	}
	// A loading file is not clickable.
	m2 := New([]connection.Connection{file("slow.csv", 1)})
	m2.SetRect(image.Rect(ox, oy, ox+30, oy+12))
	x, y := at(m2, 0)
	if _, cmd := click(m2, x, y); cmd != nil {
		t.Error("a file still loading cannot be opened yet")
	}
}

func TestFlatEntriesAreMatchedByTheirName(t *testing.T) {
	m := build(30, 12, file("people.csv", 3), file("books.json", 2), stub{name: "prod", objs: objs("people_table")})
	m.SetFocused(true)
	m, _ = key(m, "/")
	m = typeText(m, "peo")
	text := strings.Join(screen(m), "\n")
	if !strings.Contains(text, "people.csv") || !strings.Contains(text, "people_table") || strings.Contains(text, "books.json") {
		t.Errorf("filter peo:\n%s", text)
	}
}

func TestFlatEntryKeyboardAndHighlight(t *testing.T) {
	m := build(30, 12, file("a.csv", 3), file("b.csv", 4))
	m.SetFocused(true)
	m, _ = key(m, "down")
	for _, k := range []string{"enter", " "} {
		_, cmd := key(m, k)
		if cmd == nil {
			t.Fatalf("%q opens nothing", k)
		}
		if msg, ok := cmd().(OpenMsg); !ok || msg.Object.Name != "b.csv" {
			t.Errorf("%q: %+v", k, cmd())
		}
	}
	// left has no meaning for a flat entry (there is nothing to collapse).
	m2, cmd := key(m, "left")
	if cmd != nil || m2.Cursor() != 1 || m2.RowCount() != 2 {
		t.Error("left must do nothing on a file")
	}
	// The open file is marked with the accent bar.
	m.SetOpen(1, "b.csv", true)
	lines := screen(m)
	if !strings.HasPrefix(lines[treeTop+1], "▎") || strings.HasPrefix(lines[treeTop], "▎") {
		t.Errorf("only the open file is marked:\n%q\n%q", lines[treeTop], lines[treeTop+1])
	}
}

func TestDeleteWord(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""}, {"books", ""}, {"foo bar", "foo "}, {"foo ", ""}, {"foo   ", ""},
		{"  foo", "  "}, {"a b c", "a b "}, {"héllo wörld", "héllo "}, {" ", ""},
	} {
		if got := deleteWord(c.in); got != c.want {
			t.Errorf("deleteWord(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWordDeleteKeys(t *testing.T) {
	// The same gesture under the names terminals give it (see the key probe in the plan).
	keys := []tea.KeyPressMsg{
		{Code: tea.KeyBackspace, Mod: tea.ModCtrl}, // "ctrl+backspace"
		{Code: 'h', Mod: tea.ModCtrl},              // "ctrl+h": the legacy ctrl+backspace
		{Code: 'w', Mod: tea.ModCtrl},
		{Code: tea.KeyBackspace, Mod: tea.ModAlt},
	}
	for _, k := range keys {
		m := build(30, 12, two()...)
		m, _ = click(m, ox+4, oy+filterY)
		m = typeText(m, "foo bar")
		m, _ = m.Update(k)
		if m.Filter() != "foo " {
			t.Errorf("%q: filter %q, want %q", k.String(), m.Filter(), "foo ")
		}
		m, _ = m.Update(k)
		if m.Filter() != "" {
			t.Errorf("%q twice: filter %q", k.String(), m.Filter())
		}
		if !m.Editing() {
			t.Errorf("%q: still editing", k.String())
		}
	}
	// Plain backspace is not mistaken for it.
	m := build(30, 12, two()...)
	m, _ = click(m, ox+4, oy+filterY)
	m = typeText(m, "foo bar")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.Filter() != "foo ba" {
		t.Errorf("plain backspace removes one letter: %q", m.Filter())
	}
}

func TestMountedObjectsAreMarkedLighterThanTheActiveOne(t *testing.T) {
	m := build(30, 12, two()...)
	plain := m.View()
	m.SetMounted([]Mount{{Conn: 1, Object: "books.json"}})
	mounted := m.View()
	if mounted == plain || ansi.Strip(mounted) != ansi.Strip(plain) {
		t.Error("a mounted object changes colour only")
	}
	if strings.Contains(strings.Join(screen(m), ""), "▎") {
		t.Error("no accent bar: that is for the active tab")
	}
	m.SetOpen(1, "books.json", true)
	active := m.View()
	if active == mounted {
		t.Error("the active object looks different from a merely mounted one")
	}
	m.SetMounted(nil)
	m.SetOpen(0, "", false)
	if m.View() != plain {
		t.Error("unmounting everything restores the plain look")
	}
}

func TestAddReplaceAndRemoveChangeTheList(t *testing.T) {
	m := build(30, 12, two()...)
	cmd := m.Add(stub{name: "cities.csv", objs: []connection.Object{{Name: "cities.csv", Count: 9}}})
	m, _ = drive(m, cmd, m.Expand(2))
	if v := strings.Join(screen(m), "\n"); !strings.Contains(v, "cities.csv") || !strings.Contains(v, "9") {
		t.Errorf("an added connection is listed with its count:\n%s", v)
	}
	if m.UID(2) == 0 || m.UID(2) == m.UID(1) || m.UID(3) != 0 {
		t.Errorf("identities: %d %d %d", m.UID(1), m.UID(2), m.UID(3))
	}

	old := m.UID(0)
	m, _ = drive(m, m.Replace(0, stub{name: "renamed.csv", objs: []connection.Object{{Name: "renamed.csv", Count: 5}}}), m.Expand(0))
	if v := strings.Join(screen(m), "\n"); !strings.Contains(v, "renamed.csv") || strings.Contains(v, "people.csv") {
		t.Errorf("replaced:\n%s", v)
	}
	if m.UID(0) == old {
		t.Error("a replaced entry is a new identity")
	}
	if cmd := m.Replace(9, stub{name: "x"}); cmd != nil {
		t.Error("replacing what is not there does nothing")
	}

	m.Remove(1)
	if v := strings.Join(screen(m), "\n"); strings.Contains(v, "books.json") {
		t.Errorf("removed:\n%s", v)
	}
	m.Remove(9) // harmless
	m.Remove(-1)
}

func TestAnAnswerForAReplacedEntryIsDropped(t *testing.T) {
	m := build(30, 12, two()...)
	stale := m.UID(0)
	m, _ = drive(m, m.Replace(0, stub{name: "new.csv", objs: []connection.Object{{Name: "new.csv", Count: 1}}}), m.Expand(0))
	m, _ = m.Update(ObjectsMsg{UID: stale, Conn: 0, Objects: objs("ghost")})
	if strings.Contains(strings.Join(screen(m), "\n"), "ghost") {
		t.Error("the late answer for the old connection was applied")
	}
	m, _ = m.Update(ObjectsMsg{Conn: 0, Objects: objs("by-hand")}) // UID 0: callers that build it by hand
	if !strings.Contains(strings.Join(screen(m), "\n"), "by-hand") {
		t.Error("UID 0 means do not check")
	}
}

func TestRemovingTheOpenConnectionClearsTheMark(t *testing.T) {
	m := build(30, 12, two()...)
	m.SetOpen(1, "books.json", true)
	m.Remove(0) // books.json moves to index 0 and is still the open one
	if !strings.Contains(strings.Join(screen(m), "\n"), "▎") {
		t.Error("the open object keeps its mark when the connection before it goes")
	}
	m.Remove(0)
	m.SetMounted(nil)
	if strings.Contains(strings.Join(screen(m), "\n"), "▎") {
		t.Error("removing the open connection clears the mark")
	}
}

func TestTheHighlightedRowUsesTheTableCellColour(t *testing.T) {
	m := build(30, 12, two()...)
	m.focused = true
	m.cursor = 0
	if !strings.Contains(m.View(), "48;2;15;74;90") { // #0F4A5A
		t.Error("the keyboard cursor row is #0F4A5A, like the table's active cell")
	}
	m.focused = false
	m.hover = 1
	if !strings.Contains(m.View(), "48;2;15;74;90") {
		t.Error("so is the row under the pointer")
	}
}

func TestEveryHighlightedStateUsesTheTableCellColour(t *testing.T) {
	const cell, old = "48;2;15;74;90", "48;2;30;73;81" // #0F4A5A, and the greyer #1E4951 it replaced
	for name, setup := range map[string]func(m *Model){
		"open row":    func(m *Model) { m.SetOpen(1, "books.json", true) },
		"cursor":      func(m *Model) { m.focused, m.cursor = true, 1 },
		"hover":       func(m *Model) { m.hover = 1 },
		"filter box":  func(m *Model) { m.focused, m.editing = true, true },
		"open+cursor": func(m *Model) { m.SetOpen(0, "people.csv", true); m.focused, m.cursor = true, 1 },
	} {
		m := build(30, 12, two()...)
		setup(&m)
		v := m.View()
		if !strings.Contains(v, cell) {
			t.Errorf("%s: no #0F4A5A highlight", name)
		}
		if strings.Contains(v, old) {
			t.Errorf("%s: still draws the old #1E4951", name)
		}
	}
}

func TestAServerDoesNotConnectUntilItIsOpened(t *testing.T) {
	calls := 0
	srv := stub{name: "prod", objs: objs("books", "authors"), calls: &calls}
	file := stub{name: "a.csv", kind: "file", objs: objs("a.csv")}
	m := New([]connection.Connection{srv, file})
	m.SetRect(image.Rect(ox, oy, ox+30, oy+12))
	m, _ = drive(m, m.Init())
	if calls != 0 {
		t.Fatalf("starting up listed the server (%d calls)", calls)
	}
	lines := screen(m)
	if !strings.Contains(lines[3], "▸ prod") || strings.Contains(strings.Join(lines, "\n"), "loading") || strings.Contains(strings.Join(lines, "\n"), "books") {
		t.Errorf("collapsed and quiet:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(strings.Join(lines, "\n"), "a.csv") {
		t.Error("files load at once")
	}
	// A filter does not connect it either.
	m = typeText(func() Model { m, _ = key(m, "/"); return m }(), "pro")
	if calls != 0 {
		t.Error("filtering must not connect")
	}
	m, _ = key(m, "esc")
	m, _ = key(m, "esc")
	// The first expansion connects, once.
	m, cmd := key(m, "enter")
	if cmd == nil {
		t.Fatal("opening it connects")
	}
	m, _ = drive(m, cmd)
	if calls != 1 || !strings.Contains(strings.Join(screen(m), "\n"), "books") {
		t.Errorf("calls %d:\n%s", calls, strings.Join(screen(m), "\n"))
	}
	// Collapsing and expanding again does not reconnect.
	m, _ = key(m, "left")
	m, cmd = key(m, "right")
	m, _ = drive(m, cmd)
	if calls != 1 {
		t.Errorf("%d calls", calls)
	}
}

func TestTheRightArrowNeverOpensATab(t *testing.T) {
	m := build(30, 12, stub{name: "prod", objs: objs("books", "authors")}, stub{name: "a.csv", kind: "file", objs: objs("a.csv")})
	m, _ = key(m, "down") // books
	m, cmd := key(m, "right")
	if cmd != nil {
		t.Error("right on an object opens nothing")
	}
	m, _ = key(m, "enter")
	_, cmd = key(m, "enter")
	if cmd == nil {
		t.Error("enter on an object still opens it")
	}
	f := build(30, 12, stub{name: "a.csv", kind: "file", objs: objs("a.csv")})
	if _, cmd := key(f, "right"); cmd != nil {
		t.Error("right on a file opens nothing either")
	}
}

func TestResourcesAreNestedUnderTheirConnection(t *testing.T) {
	m := build(30, 12, stub{name: "prod", objs: objs("books")})
	l := screen(m)
	conn, obj := l[3], l[4]
	ci := ansi.StringWidth(conn[:strings.Index(conn, "prod")])
	oi := ansi.StringWidth(obj[:strings.Index(obj, "books")])
	if oi != ci+1 {
		t.Errorf("a resource starts one cell right of its connection's name:\n%s\n%s", conn, obj)
	}
}

func schemaObjs() []connection.Object {
	mk := func(schema, table string, n int) connection.Object {
		return connection.Object{Name: schema + "." + table, Group: schema, Label: table, Count: n}
	}
	return []connection.Object{mk("public", "users", 10), mk("public", "posts", 20), mk("shop", "orders", 30)}
}

func TestSchemasAreHeadingsTheirTablesNestUnder(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	s := strings.Join(screen(m), "\n")
	for _, want := range []string{"pg", "▾ public", "▾ shop", "users", "posts", "orders"} {
		if !strings.Contains(s, want) {
			t.Fatalf("%q missing:\n%s", want, s)
		}
	}
	if strings.Contains(s, "public.users") {
		t.Errorf("a table shows its own name under its schema, not the qualified one:\n%s", s)
	}
	rows := m.rows()
	kinds := []rowKind{rowConn, rowGroup, rowObject, rowObject, rowGroup, rowObject}
	if len(rows) != len(kinds) {
		t.Fatalf("%d rows, want %d", len(rows), len(kinds))
	}
	for i, k := range kinds {
		if rows[i].kind != k {
			t.Errorf("row %d is kind %d, want %d", i, rows[i].kind, k)
		}
	}
}

func TestClickingASchemaFoldsAndUnfoldsIt(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	x, y := at(m, 1) // the public heading
	m, cmd := click(m, x, y)
	if cmd != nil {
		t.Error("folding a schema opens nothing")
	}
	if s := strings.Join(screen(m), "\n"); strings.Contains(s, "users") || !strings.Contains(s, "▸ public") || !strings.Contains(s, "orders") {
		t.Errorf("public folded, shop untouched:\n%s", s)
	}
	m, _ = click(m, x, y)
	if !strings.Contains(strings.Join(screen(m), "\n"), "users") {
		t.Error("a second click unfolds it")
	}
}

func TestClickingATableOpensItByItsQualifiedName(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	x, y := at(m, 2)
	_, cmd := click(m, x, y)
	if cmd == nil {
		t.Fatal("a click opens the table")
	}
	om, ok := cmd().(OpenMsg)
	if !ok || om.Object.Name != "public.users" {
		t.Errorf("%+v", om)
	}
}

func TestKeysWalkSchemas(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	m.SetFocused(true)
	m, _ = key(m, "down") // public
	m, _ = key(m, "left")
	if rows := m.rows(); len(rows) != 4 { // pg, public (folded), shop, orders
		t.Errorf("left folds the schema: %d rows", len(rows))
	}
	m, _ = key(m, "right")
	if len(m.rows()) != 6 {
		t.Error("right unfolds it")
	}
	m, _ = key(m, "down")
	m, _ = key(m, "left") // from a table: up to its schema, not the connection
	if m.cursor != 1 {
		t.Errorf("left from a table goes to its schema: cursor %d", m.cursor)
	}
	m, _ = key(m, "left")
	m, _ = key(m, "left") // folded schema: on to the connection
	if m.cursor != 0 {
		t.Errorf("then to the connection: cursor %d", m.cursor)
	}
}

func TestFilteringMatchesSchemaNamesAndShowsEveryHeadingItNeeds(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	m.filter = "shop"
	s := strings.Join(screen(m), "\n")
	if !strings.Contains(s, "orders") || strings.Contains(s, "users") || !strings.Contains(s, "shop") {
		t.Errorf("a schema's name finds its tables:\n%s", s)
	}
	m.filter = "users"
	s = strings.Join(screen(m), "\n")
	if !strings.Contains(s, "▾ public") || strings.Contains(s, "orders") {
		t.Errorf("a table match keeps its heading:\n%s", s)
	}
}

func TestCollapsingAndExpandingStillWorkWhileAFilterIsApplied(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	m.SetFocused(true)
	m, _ = key(m, "/")
	m = typeText(m, "u")   // matches "users" (and, by its heading, nothing else)
	m, _ = key(m, "enter") // keep the filter, leave the box
	if m.Editing() || m.Filter() != "u" {
		t.Fatal("the filter is kept and the box is left")
	}
	rows := func() int { return len(m.rows()) }
	before := rows() // pg, public, users, ...
	if before < 3 {
		t.Fatalf("the filter shows the matches: %d rows", before)
	}
	m.cursor = 0 // the connection's row
	m, _ = key(m, "left")
	if rows() != 1 {
		t.Errorf("left collapses the connection even with the filter on: %d rows", rows())
	}
	m, _ = key(m, "right")
	if rows() != before {
		t.Errorf("and right opens it again: %d, want %d", rows(), before)
	}
	// The same for a schema heading.
	m.cursor = 1
	if m.rows()[1].kind != rowGroup {
		t.Fatal("row 1 is the schema")
	}
	m, _ = key(m, "left")
	if rows() >= before {
		t.Errorf("a schema folds: %d rows", rows())
	}
	m, _ = key(m, "right")
	if rows() != before {
		t.Errorf("and unfolds: %d", rows())
	}
	// Clicking works too, and what was collapsed is forgotten when the filter goes.
	m, _ = click(m, ox+3, oy+treeTop) // the connection's row
	if rows() != 1 {
		t.Errorf("a click collapses it as well: %d", rows())
	}
	m, _ = key(m, "esc") // clears the filter
	if m.Filter() != "" {
		t.Fatal("cleared")
	}
	if got := len(m.rows()); got < 6 {
		t.Errorf("without the filter the connection is open as it was: %d rows", got)
	}
}

func TestFilteringNeverConnectsAServerEvenWhenOpening(t *testing.T) {
	calls := 0
	c := stub{name: "pg", objs: schemaObjs(), calls: &calls}
	m := New([]connection.Connection{c})
	m.SetRect(image.Rect(ox, oy, ox+40, oy+20))
	m, _ = drive(m, m.Init())
	m.filter = "pg" // matches by its name, but nothing was listed yet
	m.SetFocused(true)
	m.cursor = 0
	m, cmd := key(m, "right")
	if cmd != nil || calls != 0 {
		t.Errorf("opening a row while filtering lists nothing: %d calls", calls)
	}
}

func TestPastingIntoTheSidebarFilter(t *testing.T) {
	m := build(40, 20, stub{name: "pg", objs: schemaObjs()})
	m.SetFocused(true)
	m = m.Paste("ignored: the box is not open")
	if m.Filter() != "" {
		t.Error("nothing is pasted when the box is not taking text")
	}
	m, _ = key(m, "/")
	m = m.Paste("us\ners")
	if m.Filter() != "us ers" {
		t.Errorf("line breaks become spaces: %q", m.Filter())
	}
	m = m.Paste(strings.Repeat("x", 200))
	if len(m.Filter()) != 64 {
		t.Errorf("the filter keeps its limit: %d", len(m.Filter()))
	}
}
