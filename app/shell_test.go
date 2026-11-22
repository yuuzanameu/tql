package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/bench"
	"tql/rail"
	"tql/source/fake"
)

func fakeHarness(t *testing.T, w, h int) *harness { return start(t, fake.New(1000), w, h) }

// at finds s on screen and clicks just inside its first cell.
func (h *harness) clickText(s string) {
	h.t.Helper()
	x, y := h.find(s)
	h.click(x+1, y)
}

func (h *harness) motion(x, y int) {
	h.deliver(tea.MouseMotionMsg{X: x, Y: y})
}

func (h *harness) drag(fromX, toX, y int) {
	h.deliver(tea.MouseClickMsg{X: fromX, Y: y, Button: tea.MouseLeft})
	h.deliver(tea.MouseMotionMsg{X: toX, Y: y, Button: tea.MouseLeft})
}

func (h *harness) release(x, y int) {
	h.deliver(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (h *harness) divider() layoutRect {
	r := h.m.Shell().Rects().Divider
	return layoutRect{x: r.Min.X}
}

type layoutRect struct{ x int }

func TestScreenIsExactlyTheTerminalSize(t *testing.T) {
	for _, size := range [][2]int{{40, 8}, {50, 12}, {80, 24}, {120, 40}, {200, 60}} {
		for _, collapsed := range []bool{false, true} {
			h := fakeHarness(t, size[0], size[1])
			if collapsed {
				h.collapseSidebar()
			}
			lines := h.screen()
			if len(lines) != size[1] {
				t.Fatalf("%v collapsed=%v: %d lines", size, collapsed, len(lines))
			}
			for y, l := range lines {
				if w := ansi.StringWidth(l); w != size[0] {
					t.Fatalf("%v collapsed=%v: line %d is %d wide", size, collapsed, y, w)
				}
			}
		}
	}
}

func TestEverythingIsOnScreen(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	for _, want := range []string{"⛁", "⇄", "Tables", "test", "rows 1–100 of 1,000", "? help", "id int64"} {
		h.wantText(want)
	}
	if h.m.Focus() != FocusBench {
		t.Error("the bench starts focused")
	}
}

func TestRailSwitchesViewsAndCollapses(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	before := h.m.Shell().Rects().Bench

	// Connections switches the sidebar's view; it does not collapse it.
	h.click(1, rail.GlyphY(rail.Connections))
	h.wantText("Connections")
	if !h.m.Shell().Visible() || h.m.Rail().Current != rail.Connections {
		t.Fatal("clicking the other item switches the view")
	}
	if h.m.Shell().Rects().Bench != before {
		t.Error("switching the view must not move the bench")
	}

	// Clicking the active item collapses the sidebar: the bench takes its space.
	h.click(1, rail.GlyphY(rail.Connections))
	if h.m.Shell().Visible() {
		t.Fatal("the active item collapses the sidebar")
	}
	after := h.m.Shell().Rects().Bench
	if after.Dx() != before.Dx()+29 || after.Min.X != 3 {
		t.Errorf("bench %v -> %v", before, after)
	}
	h.wantNoText("nothing here yet")
	// Full screen keeps the rail, the tab bar and the footer.
	for _, want := range []string{"⛁", "⇄", "test", "rows 1–100 of 1,000", "? help", "id int64"} {
		h.wantText(want)
	}
	if h.m.Focus() != FocusBench {
		t.Error("collapsing leaves the bench focused")
	}

	// Any rail item brings it back; Tables shows its own view.
	h.click(1, rail.GlyphY(rail.Tables))
	if !h.m.Shell().Visible() || h.m.Rail().Current != rail.Tables {
		t.Fatal("a rail click reopens the sidebar")
	}
	h.wantText("Tables")
	if h.m.Shell().Rects().Bench != before {
		t.Error("the bench returns to its old size")
	}
}

func TestRailTooltipAppearsOnHover(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.wantNoText(" Connections ")
	h.motion(1, rail.GlyphY(rail.Connections))
	h.wantText(" Connections ")
	h.motion(60, 20)
	h.wantNoText(" Connections ")
	// Hovering the blank part of the rail, or the strip above the first item, shows nothing.
	h.motion(1, 0)
	h.wantNoText(" Connections ")
}

func TestDraggingTheDivider(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	x := h.divider().x
	if x != 31 {
		t.Fatalf("the divider starts at column 31, not %d", x)
	}
	before := h.screen()

	h.motion(x, 10) // hovering highlights it but changes no text
	hovered := h.m.View().Content
	if ansi.Strip(hovered) != strings.Join(before, "\n") || hovered == strings.Join(before, "\n") {
		t.Error("hover should change the divider's colour only")
	}

	h.drag(x, 45, 10)
	if got := h.m.Shell().SidebarWidth(); got != 42 {
		t.Fatalf("sidebar %d, want 42 (the divider follows the pointer)", got)
	}
	if h.m.Shell().Rects().Divider.Min.X != 45 || h.m.Shell().Rects().Bench.Min.X != 46 {
		t.Errorf("rects %+v", h.m.Shell().Rects())
	}
	// The bench re-laid itself out: its footer and table moved with it.
	if h.geo().TableX != 47 || h.geo().FooterX != 47 {
		t.Errorf("geometry %+v", h.geo())
	}
	h.wantText("rows 1–100 of 1,000")

	// The drag keeps tracking away from the divider, even over the bench or off its rows.
	h.deliver(tea.MouseMotionMsg{X: 70, Y: 0, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 60 { // 70-3 = 67 would be wider than half the screen
		t.Errorf("sidebar %d", h.m.Shell().SidebarWidth())
	}
	h.deliver(tea.MouseMotionMsg{X: 50, Y: 0, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 47 {
		t.Errorf("the drag keeps tracking over the bench: %d", h.m.Shell().SidebarWidth())
	}
	h.deliver(tea.MouseMotionMsg{X: 5, Y: 39, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 16 {
		t.Errorf("clamped at the minimum, got %d", h.m.Shell().SidebarWidth())
	}
	h.deliver(tea.MouseMotionMsg{X: 119, Y: 39, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 60 {
		t.Errorf("clamped at half the screen, got %d", h.m.Shell().SidebarWidth())
	}
	h.release(119, 39)

	// After the release, motion no longer drags.
	h.deliver(tea.MouseMotionMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 60 {
		t.Error("the drag must have ended on release")
	}
}

func TestADragEndsWhenTheButtonIsReleasedOutsideTheWindow(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.drag(31, 40, 10)
	h.deliver(tea.MouseMotionMsg{X: 50, Y: 10}) // buttonless motion: the release was lost
	if h.m.Shell().SidebarWidth() != 37 {
		t.Fatalf("width %d", h.m.Shell().SidebarWidth())
	}
	h.deliver(tea.MouseMotionMsg{X: 90, Y: 10, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 37 {
		t.Errorf("a dead drag must not resume: %d", h.m.Shell().SidebarWidth())
	}
}

func TestDoubleClickResetsTheDividerWidth(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	now := time.Unix(1000, 0)
	h.m.SetClock(func() time.Time { return now })

	h.drag(31, 50, 10)
	h.release(50, 10)
	if h.m.Shell().SidebarWidth() != 47 {
		t.Fatalf("width %d", h.m.Shell().SidebarWidth())
	}
	x := h.divider().x // now 50

	now = now.Add(2 * time.Second)
	h.click(x, 10) // a first click only starts a drag
	h.release(x, 10)
	if h.m.Shell().SidebarWidth() != 47 {
		t.Error("a single click must not reset")
	}
	now = now.Add(150 * time.Millisecond)
	h.click(x, 10) // the second, soon enough, resets
	if got := h.m.Shell().SidebarWidth(); got != 28 {
		t.Errorf("double click should reset to 28, got %d", got)
	}
	h.deliver(tea.MouseMotionMsg{X: 80, Y: 10, Button: tea.MouseLeft})
	if h.m.Shell().SidebarWidth() != 28 {
		t.Error("a reset must not leave a drag running")
	}
	// Two clicks far apart in time are two single clicks.
	now = now.Add(5 * time.Second)
	h.click(31, 10)
	h.release(31, 10)
	now = now.Add(2 * time.Second)
	h.drag(31, 40, 10)
	if h.m.Shell().SidebarWidth() != 37 {
		t.Errorf("slow clicks should not reset: %d", h.m.Shell().SidebarWidth())
	}
}

func TestClicksStillLandOnTheRightCellWithPanesAround(t *testing.T) {
	h := fakeHarness(t, 140, 40)
	check := func(when string) {
		t.Helper()
		h.deliver(tea.KeyPressMsg{Code: 'g', Text: "g"}) // back to the top
		h.clickText("Ben Iyer")                          // row 2, name column
		pos, ok := h.tab().Table().Active()
		if !ok || pos.Row != 1 || pos.Col != 1 {
			t.Fatalf("%s: active cell %v %v, want row 1 col 1", when, pos, ok)
		}
	}
	check("sidebar open")
	h.collapseSidebar()
	check("sidebar collapsed")
	h.click(1, rail.GlyphY(rail.Tables))
	h.drag(h.divider().x, 50, 10)
	h.release(50, 10)
	check("after dragging the divider")
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	check("after resizing the terminal")
}

func TestFocusFollowsClicksAndGatesKeys(t *testing.T) {
	h := fakeHarness(t, 120, 40)

	// Click the sidebar: it takes the focus, and the table stops seeing keys.
	h.click(10, 10)
	if h.m.Focus() != FocusSidebar {
		t.Fatal("clicking the sidebar focuses it")
	}
	before := h.m.View().Content
	h.key("down")
	if h.tab().Table().SelectedRowIndex() != 0 {
		t.Error("the table must not move while the sidebar has focus")
	}
	_ = before

	// The shell's own keys still work from the sidebar.
	h.key("?")
	h.wantText("Keys & mouse")
	h.key("esc")
	h.wantNoText("Keys & mouse")

	// Clicking the bench gives the focus back; keys work again.
	h.click(h.geo().TableX+20, h.geo().TableTop+5)
	if h.m.Focus() != FocusBench {
		t.Fatal("clicking the bench focuses it")
	}
	h.key("down")
	if h.tab().Table().SelectedRowIndex() == 0 {
		t.Error("the table should move again")
	}
}

func TestQuitWorksFromAnyPane(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.click(10, 10) // sidebar focused
	h.key("q")
	if !h.quit {
		t.Error("q quits whichever pane has focus")
	}
}

func TestFocusIsShownWithoutMovingAnything(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	bench := h.m.View().Content
	h.click(10, 10)
	sidebar := h.m.View().Content
	if bench == sidebar {
		t.Error("the focused pane should look different")
	}
	if ansi.Strip(bench) != ansi.Strip(sidebar) {
		t.Error("focus must change colours only")
	}
}

func TestAHiddenSidebarCannotHoldFocus(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.click(10, 10)
	h.deliver(tea.WindowSizeMsg{Width: 45, Height: 30})
	if h.m.Shell().Visible() || h.m.Focus() != FocusBench {
		t.Fatalf("at 45 columns the sidebar is hidden (visible=%v) and the bench focused (%v)", h.m.Shell().Visible(), h.m.Focus())
	}
	h.wantText("⛁") // the rail stays
	h.wantText("test")
	h.wantNoText("nothing here yet")
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !h.m.Shell().Visible() {
		t.Error("the sidebar returns when there is room")
	}
	if h.m.Focus() != FocusBench {
		t.Error("focus stays on the bench")
	}
}

func TestACollapsedSidebarStaysCollapsedWhateverTheSize(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.collapseSidebar()
	h.deliver(tea.WindowSizeMsg{Width: 220, Height: 50})
	if h.m.Shell().Visible() {
		t.Error("an explicit collapse survives a resize")
	}
}

func TestTooSmallTerminal(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.deliver(tea.WindowSizeMsg{Width: 30, Height: 5})
	h.wantText("terminal too small")
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.wantNoText("terminal too small")
	h.wantText("rows 1–100 of 1,000")
}

func TestWheelOnlyScrollsTheBench(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	if h.firstID() != "1" {
		t.Fatalf("starts at id 1, got %s", h.firstID())
	}
	h.deliver(tea.MouseWheelMsg{X: 10, Y: 10, Button: tea.MouseWheelDown}) // over the sidebar
	if h.firstID() != "1" {
		t.Error("the wheel over the sidebar must not scroll the table")
	}
	h.deliver(tea.MouseWheelMsg{X: h.geo().TableX + 20, Y: 10, Button: tea.MouseWheelDown})
	if h.firstID() != "4" {
		t.Errorf("the wheel over the bench scrolls it: first id %s", h.firstID())
	}
}

func TestResizingReflowsTheBench(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.deliver(tea.WindowSizeMsg{Width: 90, Height: 20})
	r := h.m.Shell().Rects()
	if r.Bench.Dx() != 90-32 || h.geo().FooterY != 19 || h.tab().Table().Height() > 18 {
		t.Errorf("bench %v geometry %+v table height %d", r.Bench, h.geo(), h.tab().Table().Height())
	}
	for y, l := range h.screen() {
		if ansi.StringWidth(l) != 90 {
			t.Fatalf("line %d is %d wide", y, ansi.StringWidth(l))
		}
	}
	if len(h.screen()) != 20 {
		t.Errorf("%d lines", len(h.screen()))
	}
}

func TestTheHelpBoxSitsOverEverything(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.key("?")
	h.wantText("Keys & mouse")
	h.wantText("drag divider")
	h.wantText("switch sidebar")
	for _, want := range []string{"⛁", "test", "rows 1–100"} {
		h.wantText(want) // the panes stay visible around the box
	}
	// While it is open the shell ignores clicks on the rail and the divider.
	h.click(1, rail.GlyphY(rail.Connections)) // outside the box: closes it, nothing else
	h.wantNoText("Keys & mouse")
	if h.m.Rail().Current != rail.Tables {
		t.Error("the click that closes the box must not also act on the rail")
	}
}

func TestEmptyBench(t *testing.T) {
	h := &harness{t: t, m: New(nil)}
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.run(h.m.Init())
	for _, want := range []string{"Nothing open", "? help", "⛁"} {
		h.wantText(want)
	}
	// The tab bar and the footer are still there, so the help button works.
	h.clickText("? help")
	h.wantText("Keys & mouse")
	h.key("esc")
	// The sidebar still collapses and the rest still reflows.
	h.collapseSidebar()
	h.wantText("Nothing open")
	h.key("q")
	if !h.quit {
		t.Error("q quits")
	}
	for y, l := range h.screen() {
		if ansi.StringWidth(l) != 100 {
			t.Fatalf("line %d is %d wide", y, ansi.StringWidth(l))
		}
	}
}

func TestLoadingAndErrorStatesLiveInTheBench(t *testing.T) {
	src := fake.New(1000)
	src.Latency = 200 * time.Millisecond
	h := &harness{t: t, m: New(bench.NewTab("slow", src, 100))}
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.wantText("loading…")
	h.wantText("slow") // the tab bar is already there
	h.wantText("? help")
	h.wantText("⛁") // and so is the rail
}
