// Package layout does the arithmetic of the screen: a fixed-width rail, an
// optional resizable sidebar, a one-cell divider and the bench filling the rest.
// It knows nothing about what is drawn in the panes.
package layout

import "image"

// Config holds the fixed numbers. All widths are terminal cells.
type Config struct {
	RailW          int // the navigation rail
	DividerW       int // between sidebar and bench
	MinSidebar     int
	DefaultSidebar int
	MinBench       int // the bench never gets narrower than this
}

// DefaultConfig suits a typical terminal.
func DefaultConfig() Config {
	return Config{RailW: 3, DividerW: 1, MinSidebar: 16, DefaultSidebar: 28, MinBench: 30}
}

// Shell is the horizontal split of the screen.
//
//	| rail | sidebar | divider | bench |
//
// The sidebar can be collapsed (the bench then takes its space and the rail
// stays) and resized by dragging the divider. Nothing here is persisted.
type Shell struct {
	Config
	width, height int
	open          bool // the user wants the sidebar open
	sidebarW      int  // the width the user chose, before clamping
}

// New returns a shell with the sidebar open at its default width.
func New(c Config) Shell {
	return Shell{Config: c, open: true, sidebarW: c.DefaultSidebar}
}

// Resize sets the screen size.
func (s *Shell) Resize(w, h int) { s.width, s.height = max(w, 0), max(h, 0) }

func (s Shell) Width() int  { return s.width }
func (s Shell) Height() int { return s.height }

// maxSidebar is the widest the sidebar may be: at most half the screen, and
// never so wide that the bench drops below its minimum.
func (s Shell) maxSidebar() int {
	return min(s.width/2, s.width-s.RailW-s.DividerW-s.MinBench)
}

// Fits reports whether the screen is wide enough to show the sidebar at all.
func (s Shell) Fits() bool { return s.maxSidebar() >= s.MinSidebar }

// Open reports whether the user wants the sidebar open (it may still be hidden
// because the screen is too narrow).
func (s Shell) Open() bool { return s.open }

// SetOpen opens or collapses the sidebar.
func (s *Shell) SetOpen(open bool) { s.open = open }

// Toggle flips the sidebar.
func (s *Shell) Toggle() { s.open = !s.open }

// Visible reports whether the sidebar is on screen.
func (s Shell) Visible() bool { return s.open && s.Fits() }

// SidebarWidth is the sidebar's current width, clamped to what fits.
func (s Shell) SidebarWidth() int {
	return min(max(s.sidebarW, s.MinSidebar), max(s.maxSidebar(), s.MinSidebar))
}

// SetSidebarWidth sets the width the user wants; it is clamped when used, so a
// wide choice survives a narrow terminal and comes back when there is room.
func (s *Shell) SetSidebarWidth(w int) { s.sidebarW = w }

// ResetSidebarWidth returns to the default width.
func (s *Shell) ResetSidebarWidth() { s.sidebarW = s.DefaultSidebar }

// DragTo sets the width so the divider sits under screen column x, which is
// what dragging the divider does.
func (s *Shell) DragTo(x int) {
	w := min(max(x-s.RailW, s.MinSidebar), max(s.maxSidebar(), s.MinSidebar))
	s.sidebarW = w
}

// Rects is where everything goes. The rectangles tile the screen exactly.
type Rects struct {
	Rail, Sidebar, Divider, Bench image.Rectangle
	SidebarVisible                bool
}

// Rects lays the screen out.
func (s Shell) Rects() Rects {
	r := Rects{Rail: image.Rect(0, 0, min(s.RailW, s.width), s.height)}
	x := r.Rail.Max.X
	if s.Visible() {
		sw := s.SidebarWidth()
		r.SidebarVisible = true
		r.Sidebar = image.Rect(x, 0, x+sw, s.height)
		r.Divider = image.Rect(x+sw, 0, x+sw+s.DividerW, s.height)
		x += sw + s.DividerW
	}
	r.Bench = image.Rect(x, 0, s.width, s.height)
	return r
}

// In reports whether the point is inside the rectangle.
func In(r image.Rectangle, x, y int) bool { return image.Pt(x, y).In(r) }
