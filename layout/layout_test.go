package layout

import (
	"image"
	"testing"
)

func shell(w, h int) Shell {
	s := New(DefaultConfig())
	s.Resize(w, h)
	return s
}

// tiles checks that the rectangles cover the screen exactly, left to right.
func tiles(t *testing.T, s Shell) Rects {
	t.Helper()
	r := s.Rects()
	x := 0
	for _, rect := range []image.Rectangle{r.Rail, r.Sidebar, r.Divider, r.Bench} {
		if rect.Empty() {
			continue
		}
		if rect.Min.X != x || rect.Min.Y != 0 || rect.Max.Y != s.Height() {
			t.Fatalf("%dx%d: %v does not continue at x=%d: %+v", s.Width(), s.Height(), rect, x, r)
		}
		x = rect.Max.X
	}
	if x != s.Width() {
		t.Fatalf("%dx%d: panes end at %d: %+v", s.Width(), s.Height(), x, r)
	}
	return r
}

func TestDefaultLayout(t *testing.T) {
	r := tiles(t, shell(120, 40))
	if r.Rail.Dx() != 3 || r.Sidebar.Dx() != 28 || r.Divider.Dx() != 1 || r.Bench.Dx() != 120-3-28-1 || !r.SidebarVisible {
		t.Errorf("%+v", r)
	}
}

func TestEveryWidthTilesTheScreen(t *testing.T) {
	for w := 0; w <= 200; w++ {
		for _, open := range []bool{true, false} {
			s := shell(w, 24)
			s.SetOpen(open)
			tiles(t, s)
			if r := s.Rects(); r.Bench.Dx() < 0 || (s.Visible() && r.Bench.Dx() < s.MinBench) {
				t.Fatalf("width %d: bench is %d wide", w, r.Bench.Dx())
			}
		}
	}
}

func TestCollapsedBenchKeepsTheRail(t *testing.T) {
	s := shell(120, 40)
	s.Toggle()
	r := tiles(t, s)
	if r.SidebarVisible || !r.Sidebar.Empty() || !r.Divider.Empty() {
		t.Errorf("collapsed: %+v", r)
	}
	if r.Rail.Dx() != 3 || r.Bench.Min.X != 3 || r.Bench.Dx() != 117 {
		t.Errorf("the rail stays and the bench takes the rest: %+v", r)
	}
	s.Toggle()
	if !s.Visible() || s.Rects().Sidebar.Dx() != 28 {
		t.Error("reopening returns the sidebar at its width")
	}
}

func TestSidebarWidthIsClamped(t *testing.T) {
	s := shell(120, 40)
	s.SetSidebarWidth(2)
	if s.SidebarWidth() != 16 {
		t.Errorf("min: %d", s.SidebarWidth())
	}
	s.SetSidebarWidth(500)
	if got, want := s.SidebarWidth(), 60; got != want { // half of 120
		t.Errorf("max is half the screen: %d, want %d", got, want)
	}
	s = shell(60, 40) // below ~68 columns the bench minimum, not half the screen, is the limit
	s.SetSidebarWidth(500)
	if got, want := s.SidebarWidth(), 60-3-1-30; got != want { // the bench keeps its minimum
		t.Errorf("max keeps the bench at 30: %d, want %d", got, want)
	}
}

func TestNarrowScreensHideTheSidebarAndRestoreIt(t *testing.T) {
	s := shell(120, 40)
	s.SetSidebarWidth(40)
	s.Resize(49, 40) // 3 + 16 + 1 + 30 = 50 is the least that fits
	if s.Fits() || s.Visible() {
		t.Fatal("no room for a sidebar at 49 columns")
	}
	if r := tiles(t, s); r.Bench.Dx() != 46 {
		t.Errorf("bench %d", r.Bench.Dx())
	}
	if !s.Open() {
		t.Error("the user's choice must survive")
	}
	s.Resize(50, 40)
	if !s.Fits() || !s.Visible() || s.SidebarWidth() != 16 {
		t.Errorf("at 50 columns: fits=%v visible=%v width=%d", s.Fits(), s.Visible(), s.SidebarWidth())
	}
	s.Resize(160, 40)
	if s.SidebarWidth() != 40 {
		t.Errorf("the chosen width returns when there is room: %d", s.SidebarWidth())
	}
	// A collapsed sidebar stays collapsed whatever the size.
	s.SetOpen(false)
	s.Resize(200, 40)
	if s.Visible() {
		t.Error("collapsed must stay collapsed")
	}
}

func TestDragging(t *testing.T) {
	s := shell(120, 40)
	r := s.Rects()
	if !In(r.Divider, 31, 5) || In(r.Divider, 30, 5) || In(r.Divider, 32, 5) {
		t.Fatalf("the divider is exactly column 31: %+v", r.Divider)
	}
	s.DragTo(45) // pointer at column 45: the divider moves there
	if r := s.Rects(); r.Divider.Min.X != 45 || r.Sidebar.Dx() != 42 {
		t.Errorf("after drag: %+v", r)
	}
	s.DragTo(0)
	if s.SidebarWidth() != 16 {
		t.Errorf("dragging left stops at the minimum: %d", s.SidebarWidth())
	}
	s.DragTo(999)
	if s.SidebarWidth() != 60 {
		t.Errorf("dragging right stops at half the screen: %d", s.SidebarWidth())
	}
	s.ResetSidebarWidth()
	if s.SidebarWidth() != 28 {
		t.Errorf("reset: %d", s.SidebarWidth())
	}
}

func TestInHandlesEmptyRects(t *testing.T) {
	var r image.Rectangle
	if In(r, 0, 0) {
		t.Error("an empty rectangle contains nothing")
	}
}
