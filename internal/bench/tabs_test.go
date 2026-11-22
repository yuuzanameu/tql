package bench

import (
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/source/fake"
)

// pump runs commands to completion, feeding every result back to the bench.
func pump(m Model, cmds ...tea.Cmd) Model {
	for len(cmds) > 0 {
		c := cmds[0]
		cmds = cmds[1:]
		if c == nil {
			continue
		}
		msg := c() // once: a command is run exactly one time
		if b, ok := msg.(tea.BatchMsg); ok {
			cmds = append(cmds, b...)
			continue
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m
}

// many builds a bench with n tabs named t00, t01, ... (the last one active).
func many(t *testing.T, n, width int) Model {
	t.Helper()
	m := New(nil)
	m.SetRect(image.Rect(0, 0, width, 12))
	for i := 0; i < n; i++ {
		tab := NewTab(fmt.Sprintf("table-%02d", i), fake.New(50), 100)
		tab.SetKey(Key{Conn: 0, Object: fmt.Sprintf("table-%02d", i)})
		m.AddTab(tab)
		m = pump(m, tab.Init())
	}
	return m
}

func barLine(m Model) string { return ansi.Strip(strings.Split(m.View(), "\n")[0]) }

// inView reports whether tab i has a slot in the strip.
func inView(m Model, i int) bool {
	for _, s := range m.strip(m.rect.Dx()).slots {
		if s.idx == i {
			return true
		}
	}
	return false
}

func titles(m Model) []string {
	var out []string
	for _, t := range m.Tabs() {
		out = append(out, t.Title())
	}
	return out
}

func TestNewTabsOpenAtTheEndAndBecomeActive(t *testing.T) {
	m := many(t, 3, 100)
	if got := strings.Join(titles(m), " "); got != "table-00 table-01 table-02" {
		t.Errorf("order: %s", got)
	}
	if m.ActiveIndex() != 2 || m.Tab().Title() != "table-02" {
		t.Errorf("active %d", m.ActiveIndex())
	}
	if m.Find(Key{0, "table-01"}) != 1 || m.Find(Key{0, "nope"}) != -1 {
		t.Error("Find locates a mounted object by its key")
	}
	if len(m.Mounted()) != 3 {
		t.Errorf("mounted %v", m.Mounted())
	}
}

func TestClickingATabSelectsItAndKeepsItsState(t *testing.T) {
	m := many(t, 3, 100)
	// Move the cursor in tab 2, switch to tab 0, come back: still there.
	m, _ = m.Update(tea.MouseClickMsg{X: 5, Y: 6, Button: tea.MouseLeft})
	before := m.Tab().Table().SelectedRowIndex()
	m, _ = m.Update(tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft}) // first tab's title
	if m.ActiveIndex() != 0 {
		t.Fatalf("active %d", m.ActiveIndex())
	}
	m, _ = m.Update(tea.MouseClickMsg{X: 3 + 2*(len("table-00")+5), Y: 0, Button: tea.MouseLeft})
	if m.ActiveIndex() != 2 || m.Tab().Table().SelectedRowIndex() != before {
		t.Errorf("tab 2 should come back as it was left (row %d, was %d)", m.Tab().Table().SelectedRowIndex(), before)
	}
}

func TestClosingTheActiveTabActivatesItsRightNeighbourElseItsLeft(t *testing.T) {
	m := many(t, 4, 100) // 0 1 2 3, active 3
	m.Activate(1)
	m.CloseAt(1)
	if m.Tab().Title() != "table-02" {
		t.Errorf("closing 1 should activate its right neighbour, got %s", m.Tab().Title())
	}
	m.Activate(2) // table-03, the last
	m.CloseAt(2)
	if m.Tab().Title() != "table-02" {
		t.Errorf("closing the last should activate its left neighbour, got %s", m.Tab().Title())
	}
	// Closing a background tab leaves the active one alone, even though its index moves.
	m.Activate(1)
	act := m.Tab()
	m.CloseAt(0)
	if m.Tab() != act || m.ActiveIndex() != 0 {
		t.Error("closing a tab before the active one must not change which tab is active")
	}
	m.CloseAt(0)
	m.CloseAt(0)
	if m.Tab() != nil || m.ActiveIndex() != -1 || len(m.Tabs()) != 0 {
		t.Error("closing every tab gives the empty state")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Nothing open") {
		t.Error("empty bench")
	}
}

func TestTheCrossAndMiddleClickCloseAnyTab(t *testing.T) {
	m := many(t, 3, 100)
	cx := 1 + (len("table-00") + 5) - 2 // the × of the first (inactive) tab
	if m.closeAt(cx, 0) != 0 {
		t.Fatalf("× of tab 0 not found at x=%d: %q", cx, barLine(m))
	}
	m2, _ := m.Update(tea.MouseClickMsg{X: cx, Y: 0, Button: tea.MouseLeft})
	if len(m2.Tabs()) != 2 || m2.Tabs()[0].Title() != "table-01" || m2.Tab().Title() != "table-02" {
		t.Errorf("× on a background tab closes that tab: %v", titles(m2))
	}
	m3, _ := m.Update(tea.MouseClickMsg{X: 4, Y: 0, Button: tea.MouseMiddle})
	if len(m3.Tabs()) != 2 || m3.Tabs()[0].Title() != "table-01" {
		t.Errorf("middle-click closes the tab under it: %v", titles(m3))
	}
	if m4, _ := m.Update(tea.MouseClickMsg{X: 4, Y: 0, Button: tea.MouseRight}); len(m4.Tabs()) != 3 {
		t.Error("right-click does nothing")
	}
}

func TestTabsShrinkBeforeTheyScroll(t *testing.T) {
	// Long titles take 22 cells each; five of them need 110.
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 100, 10))
	for i := 0; i < 5; i++ {
		m.AddTab(NewTab(strings.Repeat("x", 30)+fmt.Sprint(i), fake.New(5), 100))
	}
	st := m.strip(100)
	if st.scrolls {
		t.Fatalf("five tabs fit once shrunk: %+v", st)
	}
	for _, s := range st.slots {
		if s.w >= tabMaxW || s.w < tabMinW {
			t.Errorf("slot %+v: should have shrunk to between %d and %d", s, tabMinW, tabMaxW)
		}
	}
	// With room, they stay at the maximum.
	m.SetRect(image.Rect(0, 0, 200, 10))
	for _, s := range m.strip(200).slots {
		if s.w != tabMaxW {
			t.Errorf("with room a tab is %d wide", s.w)
		}
	}
	// Too many for even the minimum: the strip scrolls.
	m.SetRect(image.Rect(0, 0, 40, 10))
	if st := m.strip(40); !st.scrolls {
		t.Error("five 12-cell tabs do not fit in 40")
	}
}

func TestEveryTabStaysReachableAmongTwenty(t *testing.T) {
	m := many(t, 20, 60)
	st := m.strip(60)
	if !st.scrolls {
		t.Fatal("twenty tabs scroll")
	}
	line := barLine(m)
	if !strings.HasPrefix(line, " ‹") || !strings.HasSuffix(line, "›") || ansi.StringWidth(line) != 60 {
		t.Errorf("buttons at both ends: %q", line)
	}
	// The newest tab is active, so the strip was scrolled to show it.
	if !inView(m, 19) {
		t.Errorf("the active tab is in view: %q", line)
	}
	if !st.canLeft && m.strip(60).offset == 0 {
		t.Error("scrolled to the end, so there is more to the left")
	}
	// Walk the whole strip with the › / ‹ buttons: every title is seen.
	seen := map[string]bool{}
	for range 40 {
		m, _ = m.Update(tea.MouseClickMsg{X: 1, Y: 0, Button: tea.MouseLeft}) // ‹
	}
	for range 40 {
		for _, s := range m.strip(60).slots {
			seen[m.tabs[s.idx].Title()] = true
		}
		m, _ = m.Update(tea.MouseClickMsg{X: 59, Y: 0, Button: tea.MouseLeft}) // ›
	}
	if len(seen) != 20 {
		t.Errorf("only %d of 20 tabs were reachable", len(seen))
	}
	// Scrolling did not change which tab is active.
	if m.ActiveIndex() != 19 {
		t.Errorf("scrolling the strip must not select anything, active %d", m.ActiveIndex())
	}
	// At the ends the buttons are dim and do nothing more.
	if m.strip(60).canRight {
		t.Error("at the right end there is nothing further")
	}
	left := barLine(m)
	m, _ = m.Update(tea.MouseClickMsg{X: 59, Y: 0, Button: tea.MouseLeft})
	if barLine(m) != left {
		t.Error("› at the end changes nothing")
	}
}

func TestTheWheelOverTheStripScrollsItWithOrWithoutShift(t *testing.T) {
	m := many(t, 20, 60)
	start := m.strip(60).offset
	m, _ = m.Update(tea.MouseWheelMsg{X: 30, Y: 0, Button: tea.MouseWheelUp})
	if m.strip(60).offset != start-1 {
		t.Errorf("wheel up scrolls left: %d -> %d", start, m.strip(60).offset)
	}
	m, _ = m.Update(tea.MouseWheelMsg{X: 30, Y: 0, Button: tea.MouseWheelDown, Mod: tea.ModShift})
	m, _ = m.Update(tea.MouseWheelMsg{X: 30, Y: 0, Button: tea.MouseWheelRight})
	if m.strip(60).offset != start {
		t.Errorf("shift or horizontal wheel scrolls too: %d", m.strip(60).offset)
	}
	// Elsewhere the wheel belongs to the table, not the strip.
	before := m.strip(60).offset
	m, _ = m.Update(tea.MouseWheelMsg{X: 30, Y: 5, Button: tea.MouseWheelUp})
	if m.strip(60).offset != before {
		t.Error("the wheel over the table must not scroll the strip")
	}
}

func TestActivatingATabScrollsItIntoView(t *testing.T) {
	m := many(t, 20, 60)
	m.Activate(0)
	if !inView(m, 0) {
		t.Errorf("tab 0 should be in view: %q", barLine(m))
	}
	m.Activate(10)
	if !inView(m, 10) {
		t.Errorf("tab 10 should be in view: %q", barLine(m))
	}
}

func TestBackgroundTabsKeepLoading(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 80, 12))
	a := NewTab("a", fake.New(50), 100)
	b := NewTab("b", fake.New(50), 100)
	m.AddTab(a)
	m.AddTab(b) // b is active; a has not loaded yet
	m = pump(m, a.Init(), b.Init())
	if !a.Ready() || !b.Ready() {
		t.Errorf("a window's data reaches it whether or not its tab is active (a=%v b=%v)", a.Ready(), b.Ready())
	}
}

func TestOnlyTheActiveTabGetsKeysAndTheMouse(t *testing.T) {
	m := many(t, 2, 80)
	m.SetFocused(true)
	other := m.Tabs()[0].Table().SelectedRowIndex()
	for range 3 {
		m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if m.Tabs()[0].Table().SelectedRowIndex() != other {
		t.Error("a background tab must not move")
	}
	if m.Tabs()[1].Table().SelectedRowIndex() == other {
		t.Error("the active tab moves")
	}
}

func TestCloseAndDropConn(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 100, 10))
	for _, k := range []Key{{0, "a"}, {1, "b"}, {1, "c"}, {2, "d"}} {
		tab := NewTab(k.Object, fake.New(5), 100)
		tab.SetKey(k)
		m.AddTab(tab)
	}
	m.Activate(3) // d, connection 2
	m.CloseConn(1)
	if got := strings.Join(titles(m), " "); got != "a d" || m.Tab().Title() != "d" {
		t.Errorf("CloseConn closes that connection's tabs only: %s (active %s)", got, m.Tab().Title())
	}
	m.DropConn(0) // connection 0 removed: a goes, d's connection becomes 1
	if got := strings.Join(titles(m), " "); got != "d" {
		t.Errorf("DropConn: %s", got)
	}
	if k, _ := m.Tab().Key(); k != (Key{1, "d"}) {
		t.Errorf("later connections move up one: %+v", k)
	}
	if m.Find(Key{1, "d"}) != 0 {
		t.Error("and Find follows")
	}
}

func originTab(m Model, title, origin string, conn int) Model {
	tab := NewTab(title, fake.New(5), 100)
	tab.SetKey(Key{Conn: conn, Object: title})
	tab.SetOrigin(origin)
	m.AddTab(tab)
	return m
}

func TestOnlyTabsThatShareANameGetTheirConnectionAdded(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 120, 12))
	m = originTab(m, "books", "prod", 0)
	m = originTab(m, "authors", "prod", 0)
	bar := barLine(m)
	if strings.Contains(bar, "·") || !strings.Contains(bar, "books") || !strings.Contains(bar, "authors") {
		t.Errorf("no clash, no suffix: %q", bar)
	}
	m = originTab(m, "books", "staging", 1)
	bar = barLine(m)
	if !strings.Contains(bar, "books · prod") || !strings.Contains(bar, "books · staging") || strings.Contains(bar, "authors ·") {
		t.Errorf("the clashing two say where they are from: %q", bar)
	}
	// Close the clash and the suffix goes away again.
	m.CloseTab()
	if strings.Contains(barLine(m), "·") {
		t.Errorf("%q", barLine(m))
	}
}

func TestTheObjectNameComesFirstWhenTabsAreNarrow(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(0, 0, 40, 12))
	m = originTab(m, "brands", "horizon staging", 0)
	m = originTab(m, "brands", "horizon production", 1)
	if bar := barLine(m); strings.Count(bar, "brands") != 2 {
		t.Errorf("both names survive truncation: %q", bar)
	}
}

func TestHoveringATabShowsItsFullName(t *testing.T) {
	m := New(nil)
	m.SetRect(image.Rect(10, 2, 130, 14))
	m = originTab(m, "brands", "horizon staging", 0)
	m = originTab(m, "a.csv", "a.csv", 1)
	if _, _, _, ok := m.TabTip(); ok {
		t.Error("nothing hovered")
	}
	st := m.strip(m.rect.Dx())
	x := m.rect.Min.X + st.slots[0].x + 2
	m, _ = m.Update(tea.MouseMotionMsg{X: x, Y: m.rect.Min.Y})
	text, tx, ty, ok := m.TabTip()
	if !ok || text != "horizon staging : brands" || ty != m.rect.Min.Y+1 || tx != m.rect.Min.X+st.slots[0].x {
		t.Errorf("%q %d,%d %v", text, tx, ty, ok)
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: m.rect.Min.X + st.slots[1].x + 2, Y: m.rect.Min.Y})
	if text, _, _, _ := m.TabTip(); text != "a.csv" {
		t.Errorf("a file's tip is just its name: %q", text)
	}
	m, _ = m.Update(tea.MouseMotionMsg{X: x, Y: m.rect.Min.Y + 3})
	if _, _, _, ok := m.TabTip(); ok {
		t.Error("moving off the tab bar hides it")
	}
}
