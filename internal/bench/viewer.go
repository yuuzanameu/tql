package bench

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/jsontree"
	"github.com/yuuzanameu/tql/internal/theme"
	"github.com/yuuzanameu/tql/internal/viewer"
)

// The JSON viewer is a pane to the right of the table, in the same tab:
//
//	| table ... | │ | JSON viewer |
//
// It shows the active row as a foldable JSON document and follows the cursor. While
// it is open the table highlights the whole row and squeezes its columns (never
// below a floor) to leave room. Its width is the tab's own and the divider between
// the two is draggable.
const (
	minTableW  = 20 // the table never gets narrower than this beside the viewer
	minViewerW = 12
	defaultPct = 40 // the viewer's share of the content when first opened

	doubleClick = 400 * time.Millisecond // two clicks on the divider closer than this reset its width
)

var (
	divIdle = lipgloss.NewStyle().Foreground(theme.Raised).Background(theme.Chrome)
	divHot  = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1")).Background(theme.Chrome)
	divDrag = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454")).Background(theme.Chrome)
)

// viewerShown reports whether the viewer is open and there is room for it.
func (t *Tab) viewerShown() bool {
	return t.viewerOpen && !t.schemaOpen && t.dataArea().Dx() >= minTableW+1+minViewerW
}

// viewerWidth is the viewer's width for the content area it has, clamped so that
// the table keeps its minimum.
func (t *Tab) viewerWidth() int {
	total := t.dataArea().Dx()
	w := t.viewerW
	if w <= 0 {
		w = total * defaultPct / 100
	}
	return min(max(w, minViewerW), total-minTableW-1)
}

// SetClock replaces the clock used to tell double clicks (for tests).
func (t *Tab) SetClock(now func() time.Time) { t.now = now }

// ViewerOpen reports whether the user has the viewer open.
func (t *Tab) ViewerOpen() bool { return t.viewerOpen }

// ViewerFocused reports whether the viewer, not the table, holds the keyboard.
func (t *Tab) ViewerFocused() bool { return t.viewerShown() && t.focusView }

// Viewer, TableRect, DividerRect and ViewerRect are for tests and the shell.
func (t *Tab) Viewer() viewer.Model         { return t.viewer }
func (t *Tab) TableRect() image.Rectangle   { return t.tableR }
func (t *Tab) DividerRect() image.Rectangle { return t.divR }
func (t *Tab) ViewerRect() image.Rectangle  { return t.viewR }

// OpenViewer opens the viewer (a no-op if it is open), giving it the keyboard when
// focus is set.
func (t *Tab) OpenViewer(focus bool) {
	t.viewerOpen = true
	t.focusView = focus
	t.layout()
	t.syncViewer()
}

// CloseViewer closes it and gives the keyboard back to the table.
func (t *Tab) CloseViewer() {
	t.viewerOpen, t.focusView, t.dragDiv, t.divHot = false, false, false, false
	t.layout()
}

// ToggleViewer opens the viewer and puts the keyboard in it, or closes it. (The
// table stays the thing being looked at either way: the viewer only shows its
// active row.)
func (t *Tab) ToggleViewer() {
	if t.query != nil && !t.query.shown {
		return // nothing to look at yet
	}
	t.schemaOpen = false // the viewer is about the data: go back to it
	if t.viewerOpen {
		t.CloseViewer()
		return
	}
	t.OpenViewer(true)
}

// FocusTable gives the keyboard back to the table.
func (t *Tab) FocusTable() { t.focusView = false; t.applyFocus() }

// applyFocus tells the viewer whether it holds the keyboard.
func (t *Tab) applyFocus() {
	t.viewer.SetFocused(t.benchFocused && t.viewerShown() && t.focusView)
	if t.query != nil {
		t.query.syncEditor(t.benchFocused)
	}
}

// setBenchFocus records whether the bench has the keyboard at all.
func (t *Tab) setBenchFocus(f bool) {
	t.benchFocused = f
	t.applyFocus()
}

// layoutPanes splits the content area between the table, the divider and the viewer.
func (t *Tab) layoutPanes() {
	a := t.dataArea()
	if !t.viewerShown() {
		t.tableR, t.divR, t.viewR = a, image.Rectangle{}, image.Rectangle{}
		t.table.SetFit(false)
		t.table.SetRowMode(false)
		return
	}
	vw := t.viewerWidth()
	t.tableR = image.Rect(a.Min.X, a.Min.Y, a.Max.X-vw-1, a.Max.Y)
	t.divR = image.Rect(t.tableR.Max.X, a.Min.Y, t.tableR.Max.X+1, a.Max.Y)
	t.viewR = image.Rect(t.divR.Max.X, a.Min.Y, a.Max.X, a.Max.Y)
	t.table.SetFit(true)
	t.table.SetRowMode(true)
	t.viewer.SetRect(t.viewR)
}

// syncViewer makes the viewer show the table's active row: it rebuilds the
// document when the row (or the rows the window holds) changed, and keeps the
// cursor on the same place in the document so stepping through rows keeps looking
// at the same column.
func (t *Tab) syncViewer() {
	if !t.viewerShown() {
		return
	}
	pos, ok := t.table.Active()
	if !ok {
		t.viewRow = -1
		if n, _ := t.filter.Len(); n == 0 && t.filter.Active() {
			t.viewer.SetMessage("no row matches")
		} else if !t.win.Ready() {
			t.viewer.SetMessage("loading…")
		} else {
			t.viewer.SetMessage("no rows")
		}
		return
	}
	abs := t.absRow(pos.Row)
	ver := t.win.Version()
	if abs == t.viewRow && ver == t.viewVer {
		return
	}
	vals, loaded := t.win.Values(abs)
	if !loaded {
		t.viewRow = -1
		t.viewer.SetMessage("loading…")
		return
	}
	tree, err := jsontree.Parse([]byte(t.object(vals, [2]int{0, len(vals) - 1}, "")))
	if err != nil {
		t.viewRow = -1
		t.viewer.SetMessage("this row cannot be shown: " + err.Error())
		return
	}
	if t.viewer.HasDoc() {
		t.viewPath = t.viewer.Path()
	}
	t.viewer.SetDoc(tree, t.viewPath)
	t.viewer.SetTitle("Row " + commas(abs+1))
	t.viewRow, t.viewVer = abs, ver
	t.applyFocus()
}

// viewerMouse routes a mouse message when the viewer is showing. It reports
// whether the message was fully dealt with (the table must not see it).
func (t *Tab) viewerMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	if !t.viewerShown() {
		return nil, false
	}
	m := msg.Mouse()
	in := func(r image.Rectangle) bool { return image.Pt(m.X, m.Y).In(r) }
	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		switch {
		case ev.Button == tea.MouseLeft && in(t.divR):
			if now := t.now(); now.Sub(t.lastDivClick) < doubleClick {
				// A double click on the divider puts the viewer back to its default width.
				t.viewerW, t.dragDiv, t.lastDivClick = 0, false, time.Time{}
				return nil, true
			} else {
				t.lastDivClick = now
			}
			t.dragDiv = true
			return nil, true
		case in(t.viewR):
			t.focusView = true
			t.applyFocus()
			var cmd tea.Cmd
			t.viewer, cmd = t.viewer.Update(ev)
			return cmd, true
		case in(t.tableR):
			t.focusView = false // a click in the table hands the keyboard back to it
			t.applyFocus()
		}
	case tea.MouseMotionMsg:
		if t.dragDiv {
			if ev.Button != tea.MouseLeft {
				t.dragDiv = false
			} else {
				t.viewerW = t.area.Max.X - ev.X - 1
				t.layout()
				t.syncViewer()
				return nil, true
			}
		}
		t.divHot = in(t.divR)
		t.viewer, _ = t.viewer.Update(ev) // hover, and a scrollbar drag that wandered off
	case tea.MouseReleaseMsg:
		t.dragDiv = false
		t.viewer, _ = t.viewer.Update(ev)
	case tea.MouseWheelMsg:
		if in(t.viewR) {
			t.viewer, _ = t.viewer.Update(ev)
			return nil, true
		}
	}
	return nil, false
}

// contentLines draws the content area: exactly h lines of w cells.
func (t *Tab) contentLines(w, h int) []string {
	if t.query != nil {
		return t.queryLines(w, h)
	}
	return t.dataLines(w, h)
}

// dataLines draws the table (and the viewer beside it), or the structure view.
func (t *Tab) dataLines(w, h int) []string {
	if t.schemaOpen {
		lines := strings.Split(t.schemaView.View(), "\n")
		for len(lines) < h {
			lines = append(lines, strings.Repeat(" ", w))
		}
		for i := range lines {
			lines[i] = padTo(ansi.Truncate(lines[i], w, ""), w)
		}
		return lines[:h]
	}
	tw := w
	if t.viewerShown() {
		tw = t.tableR.Dx()
	}
	blank := strings.Repeat(" ", max(tw, 0))
	lines := make([]string, h)
	for i := range lines {
		lines[i] = blank
	}
	// Every line of the table's view is exactly its Width() wide, so nothing needs
	// measuring: pad to the pane, or cut when the pane is narrower than the table.
	tableW := t.table.Width()
	for i, l := range strings.Split(t.table.View(), "\n") {
		if i >= h {
			break
		}
		if tableW <= tw {
			lines[i] = l + strings.Repeat(" ", tw-tableW)
		} else {
			lines[i] = padTo(ansi.Truncate(l, tw, ""), tw)
		}
	}
	if !t.viewerShown() {
		return lines
	}
	style := divIdle
	switch {
	case t.dragDiv:
		style = divDrag
	case t.divHot:
		style = divHot
	}
	glyph := style.Render("│")
	for i, l := range strings.Split(t.viewer.View(), "\n") {
		if i >= h {
			break
		}
		lines[i] = padTo(lines[i], tw) + glyph + l
	}
	for i := range lines {
		if ansi.StringWidth(lines[i]) < w {
			lines[i] = padTo(lines[i], w)
		}
	}
	return lines
}

// ResizeViewer widens the viewer by d cells (narrows it when d is negative); the
// table gives way. The width is clamped as when dragging.
func (t *Tab) ResizeViewer(d int) {
	t.viewerW = t.viewerWidth() + d
	t.layout()
	t.syncViewer()
}

// ResetViewerWidth returns the viewer to its default share, as a double click on
// the divider does.
func (t *Tab) ResetViewerWidth() {
	t.viewerW = 0
	t.layout()
	t.syncViewer()
}
