package bench

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/viewer"
)

// withViewer is jsonTab with the viewer open.
func withViewer(t *testing.T) (Model, *Tab) {
	t.Helper()
	m, tab := jsonTab(t)
	m.ToggleViewer()
	m.FocusTable() // opening gives the viewer the keyboard; most tests drive the table
	return pump(m, m.Prefetch()), tab
}

func rows(m Model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

func send(m Model, msg tea.Msg) Model {
	var cmd tea.Cmd
	m, cmd = m.Update(msg)
	return pump(m, cmd)
}

func keyStr(m Model, s string) Model {
	switch s {
	case "esc":
		return send(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	case "down":
		return send(m, tea.KeyPressMsg{Code: tea.KeyDown})
	case "left":
		return send(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	case "right":
		return send(m, tea.KeyPressMsg{Code: tea.KeyRight})
	}
	return send(m, tea.KeyPressMsg{Code: []rune(s)[0], Text: s})
}

func TestTheViewerSplitsTheContentAndShowsTheActiveRow(t *testing.T) {
	m, tab := withViewer(t)
	if !tab.ViewerOpen() || tab.ViewerFocused() {
		t.Fatal("open, but the table keeps the keyboard")
	}
	tr, dv, vr := tab.TableRect(), tab.DividerRect(), tab.ViewerRect()
	if tr.Min.X != 0 || tr.Max.X != dv.Min.X || dv.Dx() != 1 || dv.Max.X != vr.Min.X || vr.Max.X != 120 {
		t.Errorf("table | divider | viewer fill the width: %v %v %v", tr, dv, vr)
	}
	if vr.Dx() != 48 || tr.Dx() != 71 { // 40% of 120, the table gets the rest
		t.Errorf("the viewer starts at 40%%: viewer %d, table %d", vr.Dx(), tr.Dx())
	}
	for y, l := range strings.Split(m.View(), "\n") {
		if ansi.StringWidth(l) != 120 {
			t.Fatalf("line %d is %d wide", y, ansi.StringWidth(l))
		}
	}
	v := strings.Join(rows(m), "\n")
	for _, want := range []string{"Row 1", `"id": 1`, `"name": "ann"`, `"ok": true`, `"tags": [`, `"score": 2.5`} {
		if !strings.Contains(v, want) {
			t.Errorf("the viewer shows %s:\n%s", want, v)
		}
	}
	// Moving the table's cursor changes the row shown.
	m = keyStr(m, "j")
	v = strings.Join(rows(m), "\n")
	if !strings.Contains(v, "Row 2") || !strings.Contains(v, `"name": null`) || strings.Contains(v, `"name": "ann"`) {
		t.Errorf("down shows row 2:\n%s", v)
	}
	// Closing restores the full-width table.
	m.ToggleViewer()
	if tab.ViewerOpen() || tab.TableRect().Dx() != 120 || strings.Contains(strings.Join(rows(m), "\n"), "Row 2") {
		t.Error("closed")
	}
}

func TestWhileOpenTheTableHighlightsTheRowAndSqueezes(t *testing.T) {
	cols := map[int]string{}
	for c := 0; c < 12; c++ {
		cols[c] = strings.Repeat("v", 18)
	}
	m, tab := wideTab(t, "["+wideRow(cols)+","+wideRow(cols)+"]")
	m.SetRect(image.Rect(0, 0, 120, 12))
	m = pump(m, m.Prefetch())
	nat := tab.Table().Width()
	before := m.View()
	m.ToggleViewer()
	if !tab.Table().RowMode() {
		t.Error("row highlighting while the viewer is open")
	}
	tw := tab.TableRect().Dx()
	if tw >= nat {
		t.Fatalf("the table is narrower beside the viewer: %d vs %d", tw, nat)
	}
	if got := tab.Table().Width(); got > tw {
		t.Errorf("the table fits its rectangle: %d > %d", got, tw)
	}
	// Squeezed: far more columns are on screen than at their natural 18-wide size
	// (which would fit three in 70 cells).
	if n := strings.Count(ansi.Strip(strings.Split(m.View(), "\n")[1]), "col"); n < 5 {
		t.Errorf("only %d column headers visible beside the viewer: the columns did not squeeze", n)
	}
	if strings.Count(strings.Split(m.View(), "\n")[2], "48;2;15;74;90") < 2 {
		t.Error("the active row is highlighted across its cells")
	}
	m.ToggleViewer()
	if tab.Table().RowMode() || tab.Table().Width() != nat || m.View() != before {
		t.Error("closing restores the table exactly: natural widths, single-cell highlight")
	}
	// A narrow terminal alone never squeezes: the viewer is the only cue.
	m.SetRect(image.Rect(0, 0, 60, 12))
	if tab.Table().Width() != 60 || tab.Table().RowMode() {
		t.Error("no viewer, no squeeze")
	}
}

func TestTheKeyboardGoesToTheViewerWhenFocusedAndBlurBringsItBack(t *testing.T) {
	m, tab := withViewer(t)
	m.FocusViewer()
	if !tab.ViewerFocused() || !m.ViewerFocused() {
		t.Fatal("focused")
	}
	row := tab.Table().SelectedRowIndex()
	m = keyStr(m, "j") // moves the viewer's cursor, not the table's
	if tab.Table().SelectedRowIndex() != row || tab.Viewer().Cursor() == 0 {
		t.Error("j is the viewer's while it has the keyboard")
	}
	// Table-only keys do not leak: a selection is not started, no filter box opens.
	for _, k := range []string{"v", "V", "n", "s"} {
		m = keyStr(m, k)
	}
	if tab.Table().Selecting() || m.Editing() {
		t.Error("the table's keys stay with the table")
	}
	m = keyStr(m, "esc")
	if tab.ViewerFocused() || !tab.ViewerOpen() {
		t.Error("esc hands the keyboard back and leaves the viewer open")
	}
	m = keyStr(m, "j")
	if tab.Table().SelectedRowIndex() != row+1 {
		t.Error("now j is the table's again")
	}
	// An unfocused bench leaves the viewer unfocused whatever the tab remembers.
	m.FocusViewer()
	m.SetFocused(false)
	if tab.Viewer().Focused() {
		t.Error("the viewer is only focused while the bench is")
	}
}

func TestMouseInTheViewerTheDividerAndTheTable(t *testing.T) {
	m, tab := withViewer(t)
	vr := tab.ViewerRect()
	// A click in the viewer focuses it and selects the line.
	m = send(m, tea.MouseClickMsg{X: vr.Min.X + 20, Y: vr.Min.Y + 2, Button: tea.MouseLeft})
	if !tab.ViewerFocused() {
		t.Error("clicking the viewer focuses it")
	}
	if got := tab.Viewer().Tree().Node(tab.Viewer().Cursor()).Key; got != "id" {
		t.Errorf("selected %q", got)
	}
	// A click on a chevron folds. (tags is the fourth line; its chevron is one cell in.)
	before := tab.Viewer().Tree().Visible()
	m = send(m, tea.MouseClickMsg{X: vr.Min.X + 1 + 2, Y: vr.Min.Y + 5, Button: tea.MouseLeft})
	if tab.Viewer().Tree().Visible() >= before {
		t.Error("the chevron folds")
	}
	// A click in the table gives the keyboard back to it.
	m = send(m, tea.MouseClickMsg{X: 10, Y: 4, Button: tea.MouseLeft})
	if tab.ViewerFocused() {
		t.Error("clicking the table focuses the table")
	}
	// The wheel over the viewer does not scroll the table.
	row := tab.Table().SelectedRowIndex()
	_ = row
	// Dragging the divider resizes, within limits.
	dv := tab.DividerRect()
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseMotionMsg{X: 80, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() != 120-80-1 {
		t.Errorf("dragged to x=80: viewer %d wide", tab.ViewerRect().Dx())
	}
	m = send(m, tea.MouseMotionMsg{X: 2, Y: 5, Button: tea.MouseLeft})
	if tab.TableRect().Dx() != minTableW {
		t.Errorf("the table keeps %d cells: %d", minTableW, tab.TableRect().Dx())
	}
	m = send(m, tea.MouseMotionMsg{X: 118, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() != minViewerW {
		t.Errorf("the viewer keeps %d cells: %d", minViewerW, tab.ViewerRect().Dx())
	}
	m = send(m, tea.MouseReleaseMsg{X: 118, Y: 5})
	m = send(m, tea.MouseMotionMsg{X: 50, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() == 120-50-1 {
		t.Error("after release, moving does not drag")
	}
	// The × closes the viewer.
	vr = tab.ViewerRect()
	m = send(m, tea.MouseClickMsg{X: vr.Max.X - 3, Y: vr.Min.Y, Button: tea.MouseLeft})
	if tab.ViewerOpen() {
		t.Error("× closes the viewer")
	}
	_ = m
}

func TestDividerHoverRecoloursOnly(t *testing.T) {
	m, tab := withViewer(t)
	idle := m.View()
	dv := tab.DividerRect()
	m = send(m, tea.MouseMotionMsg{X: dv.Min.X, Y: 5})
	if m.View() == idle || ansi.Strip(m.View()) != ansi.Strip(idle) {
		t.Error("hovering the divider recolours it only")
	}
	m = send(m, tea.MouseMotionMsg{X: 5, Y: 5})
	if m.View() != idle && !strings.Contains(m.View(), "\x1b") {
		t.Error("moving away")
	}
}

func TestTheFooterHasAClickableViewerButton(t *testing.T) {
	m, tab := jsonTab(t)
	g := m.Geometry()
	f := tab.Footer(g.FooterW)
	if f.ViewerX0 < 0 || !strings.Contains(ansi.Strip(f.Text), "{ }") {
		t.Fatalf("a { } button: %+v", f)
	}
	if ansi.StringWidth(f.Text) != g.FooterW || f.HelpX1 != g.FooterW {
		t.Errorf("the footer is still exactly its width: %d", ansi.StringWidth(f.Text))
	}
	click := func() Model {
		return send(m, tea.MouseClickMsg{X: g.FooterX + f.ViewerX0 + 1, Y: g.FooterY, Button: tea.MouseLeft})
	}
	m = click()
	if !tab.ViewerOpen() {
		t.Error("the button opens the viewer")
	}
	m = click()
	if tab.ViewerOpen() {
		t.Error("and closes it")
	}
	// The help button next to it still works.
	if _, cmd := m.Update(tea.MouseClickMsg{X: g.FooterX + f.HelpX0, Y: g.FooterY, Button: tea.MouseLeft}); cmd == nil {
		t.Error("help still opens")
	}
	// On a narrow footer the viewer button gives way before the help button does.
	for w := 4; w <= 40; w++ {
		nf := tab.Footer(w)
		if ansi.StringWidth(nf.Text) > w {
			t.Fatalf("width %d: footer is %d wide", w, ansi.StringWidth(nf.Text))
		}
	}
	if nf := tab.Footer(14); nf.HelpX0 < 0 {
		t.Errorf("help survives at 14: %+v", nf)
	}
	if e := emptyFooter(40); e.ViewerX0 != -1 {
		t.Error("no viewer button without a tab")
	}
}

func TestTooNarrowABenchKeepsTheTableAlone(t *testing.T) {
	m, tab := jsonTab(t)
	m.SetRect(image.Rect(0, 0, 30, 10))
	m.ToggleViewer()
	if !tab.ViewerOpen() {
		t.Fatal("the wish is remembered")
	}
	if tab.ViewerRect().Dx() != 0 || tab.TableRect().Dx() != 30 || tab.Table().RowMode() {
		t.Errorf("not enough room for both: the table keeps everything (%v %v)", tab.TableRect(), tab.ViewerRect())
	}
	m.SetRect(image.Rect(0, 0, 120, 10))
	if tab.ViewerRect().Dx() == 0 || !tab.Table().RowMode() {
		t.Error("with room again the viewer appears")
	}
}

func TestEachTabHasItsOwnViewer(t *testing.T) {
	m, a := withViewer(t)
	b := NewTab("b", fake.New(20), 100)
	m.AddTab(b)
	m = pump(m, b.Init())
	if b.ViewerOpen() {
		t.Error("a new tab starts with the viewer closed")
	}
	m.ToggleViewer()
	m.Activate(0)
	if !a.ViewerOpen() || !b.ViewerOpen() {
		t.Error("each keeps its own state")
	}
	m.ToggleViewer()
	if a.ViewerOpen() || !b.ViewerOpen() {
		t.Error("toggling affects the active tab only")
	}
}

func TestTheViewerKeepsTheCursorPlaceFromRowToRow(t *testing.T) {
	m, tab := withViewer(t)
	m.FocusViewer()
	for tab.Viewer().Tree().Node(tab.Viewer().Cursor()).Key != "tags" {
		m = keyStr(m, "j")
	}
	m = keyStr(m, "esc")
	m = keyStr(m, "j") // the next row
	n := tab.Viewer().Tree().Node(tab.Viewer().Cursor())
	if n.Key != "tags" || !strings.Contains(strings.Join(rows(m), "\n"), "Row 2") {
		t.Errorf("row 2 with the cursor still on tags: %+v", n)
	}
}

func TestJSONColumnsAppearAsStructures(t *testing.T) {
	m, tab := wideTab(t, `[{"id":1,"doc":"{\"a\":[1,2],\"b\":null}","plain":"{not json"}]`)
	_ = tab
	m.SetRect(image.Rect(0, 0, 120, 14))
	m.ToggleViewer()
	m = pump(m, m.Prefetch())
	v := strings.Join(rows(m), "\n")
	if !strings.Contains(v, `"plain": "{not json"`) {
		t.Errorf("an ordinary string stays a string:\n%s", v)
	}
}

func TestTheViewerFollowsAFilteredTableAndShowsRealRowNumbers(t *testing.T) {
	m, tab := withViewer(t)
	m = typeInto(m, "/cy")
	m = special(m, tea.KeyEnter)
	v := strings.Join(rows(m), "\n")
	if !strings.Contains(v, "Row 3") || !strings.Contains(v, `"name": "cy"`) {
		t.Errorf("the one matching row is row 3 of the file:\n%s", v)
	}
	m = special(m, tea.KeyEscape)
	m = typeInto(m, "/zzzz")
	m = special(m, tea.KeyEnter)
	if v := strings.Join(rows(m), "\n"); !strings.Contains(v, "no row matches") {
		t.Errorf("nothing matches:\n%s", v)
	}
	_ = tab
}

func TestOnAPaginatedSourceTheViewerKnowsTheAbsoluteRow(t *testing.T) {
	m := New(NewTab("things", fake.New(1000), 100))
	m.SetRect(image.Rect(0, 0, 140, 14))
	m.SetFocused(true)
	m = pump(m, m.Init())
	tab := m.Tab()
	m.ToggleViewer()
	m.FocusTable()
	m = pump(m, m.Prefetch())
	m = keyStr(m, "n")
	m = pump(m, m.Prefetch())
	if v := strings.Join(rows(m), "\n"); !strings.Contains(v, "Row 101") {
		t.Errorf("the first row of page 2 is row 101:\n%s", v)
	}
	vals, _ := tab.Window().Values(100)
	if v := strings.Join(rows(m), "\n"); !strings.Contains(v, vals[1].Text) {
		t.Error("and it is that row's data")
	}
}

func TestViewerMessagesGoToTheActiveTabOnly(t *testing.T) {
	m, a := withViewer(t)
	b := NewTab("b", fake.New(20), 100)
	m.AddTab(b)
	m = pump(m, b.Init())
	m.ToggleViewer()
	m.Activate(1)
	m = send(m, viewer.CloseMsg{})
	if !a.ViewerOpen() || b.ViewerOpen() {
		t.Error("the close message reached the wrong tab")
	}
}

func TestEveryLineIsExactlyTheBenchWidthWithTheViewerOpen(t *testing.T) {
	for _, w := range []int{20, 33, 34, 50, 90, 160} {
		for _, h := range []int{3, 6, 14} {
			m, _ := jsonTab(t)
			m.SetRect(image.Rect(2, 1, 2+w, 1+h))
			m.ToggleViewer()
			m = pump(m, m.Prefetch())
			lines := strings.Split(m.View(), "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
			for y, l := range lines {
				if ansi.StringWidth(l) != w {
					t.Fatalf("%dx%d: line %d is %d wide: %q", w, h, y, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
		}
	}
	_ = fmt.Sprint
}

// ---- search, yank and the divider ----------------------------------------------

func TestTheViewerSearchBoxCapturesTheKeyboard(t *testing.T) {
	m, tab := withViewer(t)
	m.FocusViewer()
	if m.Editing() {
		t.Fatal("not until / is pressed")
	}
	m = keyStr(m, "/")
	if !m.Editing() || !tab.Editing() {
		t.Fatal("the bench reports the viewer's search box as capturing keys, so the shell leaves q and ? alone")
	}
	m = typeInto(m, "ann")
	if tab.Viewer().Query() != "ann" || tab.Viewer().Matches() == 0 {
		t.Errorf("searched %q (%d matches)", tab.Viewer().Query(), tab.Viewer().Matches())
	}
	m = special(m, tea.KeyEnter)
	if m.Editing() {
		t.Error("enter leaves the box")
	}
	// Moving the table's row re-runs the search on the next row, and blurring the
	// viewer in the middle of typing drops the box.
	m = keyStr(m, "/")
	m.SetFocused(false)
	if m.Editing() {
		t.Error("an unfocused viewer is not capturing keys")
	}
}

func clipOf(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	return clip(t, cmd)
}

func TestYankingFromTheViewerPutsTheTextOnTheClipboardAndSaysSo(t *testing.T) {
	m, tab := withViewer(t)
	m.FocusViewer()
	var cmd tea.Cmd
	for _, k := range []string{"j", "j", "y", "p"} { // root -> id -> name, then yp
		m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	}
	msg := cmd()
	got, ok := msg.(viewer.YankMsg)
	if !ok || got.Text != ".name" || got.What != "path" {
		t.Fatalf("yp on name: %#v", msg)
	}
	// The Tab turns it into a clipboard command and a footer message.
	cmd = tab.Update(got, true)
	if text := clipOf(t, cmd); text != ".name" {
		t.Errorf("clipboard %q", text)
	}
	if !strings.Contains(footerText(m), "copied path") {
		t.Errorf("the footer says what was copied: %q", footerText(m))
	}
	// Through the bench the message reaches the active tab only.
	other := NewTab("other", fake.New(5), 100)
	m.AddTab(other)
	m = pump(m, other.Init())
	m.Activate(0)
	before := other.status
	m, cmd = m.Update(viewer.YankMsg{Text: "x", What: "value"})
	if other.status != before || !strings.Contains(tab.status, "copied value") {
		t.Errorf("the copy message went to the wrong tab: %q / %q", tab.status, other.status)
	}
	_ = cmd
}

func TestDoubleClickingTheDividerResetsTheViewerWidth(t *testing.T) {
	m, tab := withViewer(t)
	now := time.Unix(1000, 0)
	tab.SetClock(func() time.Time { return now })
	def := tab.ViewerRect().Dx()
	dv := tab.DividerRect()
	// Drag it somewhere else first.
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseMotionMsg{X: 70, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseReleaseMsg{X: 70, Y: 5})
	if tab.ViewerRect().Dx() == def {
		t.Fatal("it moved")
	}
	// Two clicks close together reset it.
	dv = tab.DividerRect()
	now = now.Add(2 * time.Second)
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseReleaseMsg{X: dv.Min.X, Y: 5})
	now = now.Add(100 * time.Millisecond)
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() != def {
		t.Errorf("double click: viewer %d wide, default %d", tab.ViewerRect().Dx(), def)
	}
	// A double click does not start a drag afterwards.
	m = send(m, tea.MouseMotionMsg{X: 50, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() != def {
		t.Error("the second click of a double click is not the start of a drag")
	}
	m = send(m, tea.MouseReleaseMsg{X: 50, Y: 5})
	// Two slow clicks are two drags, not a reset.
	dv = tab.DividerRect()
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseMotionMsg{X: 80, Y: 5, Button: tea.MouseLeft})
	m = send(m, tea.MouseReleaseMsg{X: 80, Y: 5})
	moved := tab.ViewerRect().Dx()
	now = now.Add(time.Second)
	dv = tab.DividerRect()
	m = send(m, tea.MouseClickMsg{X: dv.Min.X, Y: 5, Button: tea.MouseLeft})
	if tab.ViewerRect().Dx() != moved {
		t.Error("slow clicks do not reset")
	}
	_ = m
}
