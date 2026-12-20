package app

import (
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
	"github.com/yuuzanameu/tql/internal/theme"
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
	for _, want := range []string{"⌂", "Tables", "test", "rows 1–100 of 1,000", "? help", "id int64"} {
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
	h.click(1, h.m.Rail().GlyphY(rail.Home))
	h.wantText("Connections")
	if !h.m.Shell().Visible() || h.m.Rail().Current != rail.Home {
		t.Fatal("clicking the other item switches the view")
	}
	if h.m.Shell().Rects().Bench != before {
		t.Error("switching the view must not move the bench")
	}

	// Clicking the active item collapses the sidebar: the bench takes its space.
	h.click(1, h.m.Rail().GlyphY(0))
	h.click(1, h.m.Rail().GlyphY(0))
	if h.m.Shell().Visible() {
		t.Fatal("the active item collapses the sidebar")
	}
	after := h.m.Shell().Rects().Bench
	if after.Dx() != before.Dx()+29 || after.Min.X != 3 {
		t.Errorf("bench %v -> %v", before, after)
	}
	h.wantNoText("/ filter") // the sidebar is gone
	// Full screen keeps the rail, the tab bar and the footer.
	for _, want := range []string{"⌂", "test", "rows 1–100 of 1,000", "? help", "id int64"} {
		h.wantText(want)
	}
	if h.m.Focus() != FocusBench {
		t.Error("collapsing leaves the bench focused")
	}

	// Any rail item brings it back; Tables shows its own view.
	h.click(1, h.m.Rail().GlyphY(0))
	if !h.m.Shell().Visible() || h.m.Rail().Current != 0 {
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
	h.motion(1, h.m.Rail().GlyphY(rail.Home))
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
	if h.geo().TableX != 46 || h.geo().FooterX != 47 { // the table starts where the bench starts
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
	h.click(1, h.m.Rail().GlyphY(0))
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
	h.key("q") // the first only asks; the second quits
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
	h.wantText("⌂") // the rail stays
	h.wantText("test")
	h.wantNoText("/ filter")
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
	h.wantText("switch workbench")
	for _, want := range []string{"⌂", "test", "rows 1–100"} {
		h.wantText(want) // the panes stay visible around the box
	}
	// While it is open the shell ignores clicks on the rail and the divider.
	h.click(1, h.m.Rail().GlyphY(rail.Home)) // outside the box: closes it, nothing else
	h.wantNoText("Keys & mouse")
	if h.m.Rail().Current != 0 {
		t.Error("the click that closes the box must not also act on the rail")
	}
}

func TestEmptyBench(t *testing.T) {
	h := &harness{t: t, m: New(Options{})}
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.run(h.m.Init())
	for _, want := range []string{"All keys and mouse gestures", "? help", "⌂"} {
		h.wantText(want)
	}
	// The tab bar and the footer are still there, so the help button works.
	h.clickText("? help")
	h.wantText("Keys & mouse")
	h.key("esc")
	// The sidebar still collapses and the rest still reflows.
	h.collapseSidebar()
	h.wantText("All keys and mouse gestures")
	h.key("q")
	h.key("q") // the first only asks; the second quits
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
	h := &harness{t: t, m: New(Options{Tab: bench.NewTab("slow", src, 100)})}
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.wantText("loading…")
	h.wantText("slow") // the tab bar is already there
	h.wantText("? help")
	h.wantText("⌂") // and so is the rail
}

// ---- phase 4 feedback: rail order, toggle, background, tab close ----------

func TestRailHasHomeThenTheWorkbenches(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	railRow := func(i int) string { return ansi.Cut(h.screen()[h.m.Rail().GlyphY(i)], 0, rail.Width) }
	if !strings.Contains(railRow(rail.Home), "⌂") || railRow(0) != "▎te" || h.m.Rail().GlyphY(0) <= h.m.Rail().GlyphY(rail.Home) {
		t.Errorf("home %q sits above the workbench %q", railRow(rail.Home), railRow(0))
	}
	if h.m.Rail().Current != 0 {
		t.Error("the file's workbench is shown at start")
	}
	h.wantText("Tables")
}

func TestSidebarToggleAtTheBottomOfTheRail(t *testing.T) {
	const height = 40
	h := fakeHarness(t, 120, height)
	y := rail.ToggleGlyphY(height)
	rowAt := func() string { return ansi.Cut(h.screen()[y], 0, 3) } // cells, not bytes: « is two bytes

	if rowAt() != " « " {
		t.Fatalf("toggle while open: %q", rowAt())
	}
	// Hovering names the action.
	h.motion(1, y)
	h.wantText(" Collapse sidebar ")
	h.motion(60, 20)
	h.wantNoText(" Collapse sidebar ")

	before := h.m.Rail().Current
	h.click(1, y)
	if h.m.Shell().Visible() {
		t.Fatal("the toggle collapses the sidebar")
	}
	if rowAt() != " » " {
		t.Errorf("toggle while collapsed: %q", rowAt())
	}
	h.wantText("test") // the bench, tab bar and footer remain
	h.wantText("? help")
	h.motion(1, y)
	h.wantText(" Expand sidebar ")

	h.click(1, y)
	if !h.m.Shell().Visible() {
		t.Fatal("the toggle brings it back")
	}
	if rowAt() != " « " {
		t.Errorf("toggle after reopening: %q", rowAt())
	}
	if h.m.Rail().Current != before {
		t.Error("the toggle must not change which view the sidebar shows")
	}

	// Clicking a rail item still collapses and reopens it, as before.
	h.click(1, h.m.Rail().GlyphY(0))
	if h.m.Shell().Visible() {
		t.Error("the active item still collapses")
	}
	h.click(1, h.m.Rail().GlyphY(rail.Home))
	if !h.m.Shell().Visible() || h.m.Rail().Current != rail.Home {
		t.Error("another item still reopens on its own view")
	}
}

func TestClosingTheTabFromItsButton(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	line := h.screen()[h.geo().TabBarY]
	bx := h.m.Shell().Rects().Bench.Min.X
	x := ansi.StringWidth(line[:strings.Index(line, "×")])
	if x < bx {
		t.Fatalf("× at %d is outside the bench", x)
	}

	// Hovering recolours it only.
	before := h.m.View().Content
	h.motion(x, h.geo().TabBarY)
	if h.m.View().Content == before || ansi.Strip(h.m.View().Content) != ansi.Strip(before) {
		t.Error("hovering the × should change its colour only")
	}

	h.click(x, h.geo().TabBarY)
	if h.m.Bench().Tab() != nil {
		t.Fatal("clicking × unmounts the tab")
	}
	for _, want := range []string{"All keys and mouse gestures", "? help", "⌂"} {
		h.wantText(want)
	}
	h.wantNoText("rows 1–100")
	h.wantNoText("id int64")

	// The shell keeps working around the empty bench.
	h.click(1, rail.ToggleGlyphY(40))
	h.click(1, rail.ToggleGlyphY(40))
	h.clickText("? help")
	h.wantText("Keys & mouse")
	h.key("esc")
	// Late messages from the closed tab's requests are ignored.
	h.deliver(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.wantText("All keys and mouse gestures")
}

func TestOpeningTheTabTitleIsTheFileName(t *testing.T) {
	h := fakeHarness(t, 120, 40)
	h.wantText(" test  ×") // the tab's label and its button
}

// painted fails the test if any cell of the rendered screen lacks a background.
func painted(t *testing.T, what string, v tea.View, w, h int) {
	t.Helper()
	c := lipgloss.NewCanvas(w, h)
	c.Compose(lipgloss.NewLayer(v.Content))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := c.CellAt(x, y)
			if cell != nil && cell.Width == 0 {
				continue // second half of a wide character
			}
			if cell == nil || cell.Style.Bg == nil {
				t.Fatalf("%s: cell (%d,%d) has no background", what, x, y)
			}
			if _, _, _, a := cell.Style.Bg.RGBA(); a != 0xffff {
				t.Fatalf("%s: cell (%d,%d) background is not fully opaque (alpha %#x)", what, x, y, a)
			}
		}
	}
	// The terminal's own background must never be redefined: that makes the window
	// translucent in terminals with opacity. Cells are painted explicitly instead.
	if v.BackgroundColor != nil {
		t.Errorf("%s: the view must not set the terminal background", what)
	}
}

func sameColour(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestNoCellIsEverLeftUnpainted(t *testing.T) {
	const w, hgt = 120, 40
	states := map[string]func(h *harness){
		"default":          func(h *harness) {},
		"collapsed":        func(h *harness) { h.collapseSidebar() },
		"narrow":           func(h *harness) { h.deliver(tea.WindowSizeMsg{Width: 45, Height: 20}) },
		"too small":        func(h *harness) { h.deliver(tea.WindowSizeMsg{Width: 30, Height: 5}) },
		"help box":         func(h *harness) { h.key("?") },
		"rail tooltip":     func(h *harness) { h.motion(1, h.m.Rail().GlyphY(rail.Home)) },
		"toggle tooltip":   func(h *harness) { h.motion(1, rail.ToggleGlyphY(hgt)) },
		"divider hover":    func(h *harness) { h.motion(31, 10) },
		"divider drag":     func(h *harness) { h.drag(31, 50, 10) },
		"sidebar focused":  func(h *harness) { h.click(10, 10) },
		"connections view": func(h *harness) { h.click(1, h.m.Rail().GlyphY(rail.Home)) },
		"second page":      func(h *harness) { h.clickBar(" › ") },
		"column selected": func(h *harness) {
			h.deliver(tea.MouseClickMsg{X: h.geo().TableX + 12, Y: h.geo().TableTop, Button: tea.MouseLeft})
		},
		"tab close hover":   func(h *harness) { x, _ := h.find("×"); h.motion(x, h.geo().TabBarY) },
		"tab closed":        func(h *harness) { x, _ := h.find("×"); h.click(x, h.geo().TabBarY) },
		"closed + help box": func(h *harness) { x, _ := h.find("×"); h.click(x, h.geo().TabBarY); h.key("?") },
	}
	for name, setup := range states {
		h := fakeHarness(t, w, hgt)
		setup(h)
		painted(t, name, h.m.View(), h.m.w, h.m.h)
	}
	// The loading screen and the empty bench too.
	src := fake.New(1000)
	src.Latency = time.Second
	h := &harness{t: t, m: New(Options{Tab: bench.NewTab("slow", src, 100)})}
	h.deliver(tea.WindowSizeMsg{Width: w, Height: hgt})
	painted(t, "loading", h.m.View(), w, hgt)
	e := &harness{t: t, m: New(Options{})}
	e.deliver(tea.WindowSizeMsg{Width: w, Height: hgt})
	painted(t, "empty bench", e.m.View(), w, hgt)
}

func TestTheDividerAndSidebarShareOnePanelColour(t *testing.T) {
	// The seam: between the sidebar's last column and the divider there is no
	// change of colour. (The rail, by contrast, is deliberately a different tone.)
	h := fakeHarness(t, 120, 40)
	r := h.m.Shell().Rects()
	c := lipgloss.NewCanvas(120, 40)
	c.Compose(lipgloss.NewLayer(h.m.View().Content))
	for y := 0; y < 40; y++ {
		last := c.CellAt(r.Sidebar.Max.X-1, y)
		div := c.CellAt(r.Divider.Min.X, y)
		if last == nil || div == nil || last.Style.Bg == nil || div.Style.Bg == nil {
			t.Fatalf("row %d: a seam cell has no background", y)
		}
		if !sameColour(last.Style.Bg, div.Style.Bg) {
			t.Fatalf("row %d: sidebar and divider backgrounds differ", y)
		}
	}
}

// luminance and contrast follow the WCAG definitions.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	f := func(v uint32) float64 {
		x := float64(v>>8) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
}

func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// shortHarness opens the 5-row example file with the sidebar open, so there is
// plenty of empty bench space under the table.
func shortHarness(t *testing.T) *harness {
	t.Helper()
	src, err := memory.Open("../../testdata/example.json", "")
	if err != nil {
		t.Fatal(err)
	}
	return start(t, src, 120, 40)
}

func TestSurfacesAreLayeredLikeBeekeeper(t *testing.T) {
	h := shortHarness(t)
	r := h.m.Shell().Rects()
	g := h.geo()
	c := lipgloss.NewCanvas(120, 40)
	c.Compose(lipgloss.NewLayer(h.m.View().Content))
	bg := func(x, y int) color.Color {
		cell := c.CellAt(x, y)
		if cell == nil || cell.Style.Bg == nil {
			t.Fatalf("(%d,%d) has no background", x, y)
		}
		return cell.Style.Bg
	}
	// Row 0 is the active row, so sample the rows below it, in a column that is not selected.
	colX := g.TableX + 18

	surfaces := []struct {
		name string
		got  color.Color
		want string
	}{
		{"rail", bg(0, 30), theme.HexBackground},
		{"sidebar", bg(r.Sidebar.Min.X+5, 30), theme.HexChrome},
		{"divider", bg(r.Divider.Min.X, 30), theme.HexChrome},
		{"tab bar", bg(r.Bench.Min.X+70, g.TabBarY), theme.HexChrome},
		{"active tab", bg(r.Bench.Min.X+3, g.TabBarY), theme.HexContent},
		{"empty bench space", bg(r.Bench.Min.X+10, 30), theme.HexBackground},
		{"table header", bg(colX, g.TableTop), theme.HexHeader},
		{"even table row", bg(colX, g.TableTop+3), "#042e38"},
		{"odd table row", bg(colX, g.TableTop+2), "#002b36"},
		{"footer", bg(r.Bench.Min.X+60, g.FooterY), theme.HexChrome},
	}
	for _, s := range surfaces {
		if got := hexOf(s.got); !strings.EqualFold(got, s.want) {
			t.Errorf("%s is %s, want %s", s.name, got, s.want)
		}
	}

	// Neighbouring surfaces are told apart: at least Beekeeper's own contrast
	// between its panels and its content (about 1.15), and in most places more.
	pairs := []struct {
		a, b string
		min  float64
	}{
		{"rail", "sidebar", 1.25},
		{"sidebar", "empty bench space", 1.25},
		{"tab bar", "empty bench space", 1.25},
		{"footer", "empty bench space", 1.25},
		{"active tab", "tab bar", 1.10},
		{"table header", "empty bench space", 1.2},
		{"even table row", "empty bench space", 1.1},
		{"odd table row", "empty bench space", 1.1},
	}
	by := map[string]color.Color{}
	for _, s := range surfaces {
		by[s.name] = s.got
	}
	for _, p := range pairs {
		if got := contrast(by[p.a], by[p.b]); got < p.min {
			t.Errorf("%s vs %s: contrast %.2f, want at least %.2f", p.a, p.b, got, p.min)
		}
	}
}

func TestPanelsKeepTheirColourWhenThingsOverlayThem(t *testing.T) {
	// The help box is a panel too, never see-through.
	h := fakeHarness(t, 120, 40)
	h.key("?")
	_, x, y := h.m.modalBox()
	c := lipgloss.NewCanvas(120, 40)
	c.Compose(lipgloss.NewLayer(h.m.View().Content))
	inner := c.CellAt(x+3, y+2)
	if inner == nil || inner.Style.Bg == nil || !strings.EqualFold(hexOf(inner.Style.Bg), theme.HexChrome) {
		t.Errorf("the help box should be a chrome-coloured panel, got %v", inner)
	}
}

func TestTheTableFillsTheBenchEdgeToEdge(t *testing.T) {
	for _, collapsed := range []bool{false, true} {
		h := fakeHarness(t, 120, 40)
		if collapsed {
			h.collapseSidebar()
		}
		b := h.m.Shell().Rects().Bench
		g := h.geo()
		if g.TableX != b.Min.X {
			t.Fatalf("collapsed=%v: the table starts at %d, the bench at %d", collapsed, g.TableX, b.Min.X)
		}
		if w := h.tab().Table().Width(); w != b.Dx() {
			t.Errorf("collapsed=%v: the table is %d wide, the bench %d: no margin left or right", collapsed, w, b.Dx())
		}

		c := lipgloss.NewCanvas(120, 40)
		c.Compose(lipgloss.NewLayer(h.m.View().Content))
		bgAt := func(x, y int) string { return hexOf(c.CellAt(x, y).Style.Bg) }
		blank := strings.ToLower(theme.HexBackground)
		for _, y := range []int{g.TableTop, g.TableTop + 3, g.FooterY - 3} {
			if got := bgAt(b.Min.X, y); got == blank {
				t.Errorf("collapsed=%v row %d: the first column of the bench is empty space, not the table", collapsed, y)
			}
			if got := bgAt(b.Max.X-1, y); got == blank {
				t.Errorf("collapsed=%v row %d: the last column of the bench is empty space, not the table", collapsed, y)
			}
		}
		// Between the table and the footer there is no dark band: the row of the thin
		// scrollbar sits on the footer's own colour, edge to edge.
		for x := b.Min.X; x < b.Max.X; x++ {
			if got := bgAt(x, g.FooterY-1); got == blank {
				t.Fatalf("collapsed=%v: cell (%d,%d) between the table and the footer is the dark background", collapsed, x, g.FooterY-1)
			}
		}
		if got := bgAt(b.Min.X+10, g.FooterY-1); !strings.EqualFold(got, theme.HexChrome) {
			t.Errorf("collapsed=%v: the scrollbar row's empty half should match the footer (%s), got %s", collapsed, theme.HexChrome, got)
		}
	}
}
