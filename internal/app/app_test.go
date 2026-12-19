package app

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/fake"
	"github.com/yuuzanameu/tql/internal/source/memory"
)

// harness drives the model like Bubble Tea would: deliver a message, run the
// commands it returns, feed their results back, until nothing is left.
type harness struct {
	t    *testing.T
	m    Model
	quit bool
}

func start(t *testing.T, src source.Source, w, h int) *harness {
	t.Helper()
	// The real path: a connection, listed by the sidebar, whose first object is
	// opened automatically, exactly as `tql file` does.
	hs := &harness{t: t, m: New(Options{
		Connections: []connection.Connection{connection.FromSource("test", "file", -1, src)},
		PageSize:    100,
		OpenFirst:   true,
	})}
	hs.deliver(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	if hs.tab() == nil || !hs.tab().Ready() {
		t.Fatalf("source did not open and load")
	}
	return hs
}

// benchLine is screen line y without the rail, sidebar and divider.
func (h *harness) benchLine(y int) string {
	line := h.screen()[y]
	return ansi.Cut(line, h.m.Shell().Rects().Bench.Min.X, ansi.StringWidth(line))
}

// collapseSidebar clicks the active rail item, as a user would.
func (h *harness) collapseSidebar() {
	h.t.Helper()
	h.click(1, h.m.Rail().GlyphY(h.m.Rail().Current))
	if h.m.Shell().Visible() {
		h.t.Fatal("the sidebar should be collapsed")
	}
}

func (h *harness) tab() *bench.Tab     { return h.m.Bench().Tab() }
func (h *harness) geo() bench.Geometry { return h.m.Bench().Geometry() }

// run executes cmd and everything it triggers.
func (h *harness) run(cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tea.QuitMsg:
			h.quit = true
		default:
			queue = append(queue, h.deliverCmd(msg))
		}
	}
}

func (h *harness) deliverCmd(msg tea.Msg) tea.Cmd {
	next, cmd := h.m.Update(msg)
	h.m = next.(Model)
	return cmd
}

func (h *harness) deliver(msg tea.Msg) { h.run(h.deliverCmd(msg)) }

func (h *harness) key(s string) {
	switch s {
	case "esc":
		h.deliver(tea.KeyPressMsg{Code: tea.KeyEscape})
	case "down":
		h.deliver(tea.KeyPressMsg{Code: tea.KeyDown})
	default:
		r := []rune(s)[0]
		h.deliver(tea.KeyPressMsg{Code: r, Text: s})
	}
}

func (h *harness) click(x, y int) {
	h.deliver(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// screen is the rendered view, one string per line, without styling.
func (h *harness) screen() []string {
	return strings.Split(ansi.Strip(h.m.View().Content), "\n")
}

func (h *harness) text() string { return strings.Join(h.screen(), "\n") }

// find returns the screen cell of the first occurrence of s.
func (h *harness) find(s string) (x, y int) {
	h.t.Helper()
	for y, line := range h.screen() {
		if i := strings.Index(line, s); i >= 0 {
			return ansi.StringWidth(line[:i]), y
		}
	}
	h.t.Fatalf("%q not on screen:\n%s", s, h.text())
	return 0, 0
}

// clickBar clicks the text s on the bottom bar (the pager and help button),
// not an identical string elsewhere, such as a line number in the table.
func (h *harness) clickBar(s string) {
	h.t.Helper()
	line := h.screen()[h.geo().FooterY]
	i := strings.Index(line, s)
	if i < 0 {
		h.t.Fatalf("%q not on the bar: %q", s, line)
	}
	h.click(ansi.StringWidth(line[:i])+1, h.geo().FooterY)
}

func (h *harness) wantText(s string) {
	h.t.Helper()
	if !strings.Contains(h.text(), s) {
		h.t.Fatalf("%q not on screen:\n%s", s, h.text())
	}
}

func (h *harness) wantNoText(s string) {
	h.t.Helper()
	if strings.Contains(h.text(), s) {
		h.t.Fatalf("%q unexpectedly on screen:\n%s", s, h.text())
	}
}

// bottomLine is the line carrying the pager / row label.
func (h *harness) bottomLine() string { return strings.TrimSpace(h.screen()[h.geo().FooterY]) }

func offsets(src *fake.Source) []int {
	var out []int
	for _, q := range src.Calls() {
		out = append(out, q.Offset)
	}
	return out
}

func TestPaginatedSource(t *testing.T) {
	src := fake.New(1000)
	h := start(t, src, 120, 40)

	h.wantText("rows 1–100 of 1,000")
	h.wantText(" 10 ") // the last page number
	if got := h.tab().Pager().TotalPages; got != 10 {
		t.Fatalf("pages %d", got)
	}
	h.wantText("Asha Iyer") // row 1 content

	// Next page: the gutter continues from 101, the cursor is back on row 1.
	h.key("down")
	h.key("down")
	h.clickBar(" › ")
	h.wantText("rows 101–200 of 1,000")
	if h.tab().Slice().RowBase() != 100 || h.tab().Table().SelectedRowIndex() != 0 {
		t.Fatalf("base %d, active row %d", h.tab().Slice().RowBase(), h.tab().Table().SelectedRowIndex())
	}
	h.wantText(" 101 ")
	h.wantNoText("rows 1–100")

	// Only the pages actually visited were fetched: no prefetching ahead.
	if got := fmt.Sprint(offsets(src)); got != "[0 100]" {
		t.Errorf("fetched offsets %s, want [0 100]", got)
	}

	// Jump to the last page; g/G stay within the page.
	h.clickBar(" 10 ")
	h.wantText("rows 901–1,000 of 1,000")
	h.key("G")
	if h.tab().Table().SelectedRowIndex() != 99 {
		t.Errorf("G went to page row %d", h.tab().Table().SelectedRowIndex())
	}
	h.wantText(" 1000 ")
	h.key("g")
	if h.tab().Table().SelectedRowIndex() != 0 {
		t.Errorf("g went to page row %d", h.tab().Table().SelectedRowIndex())
	}
}

func TestPageChangeKeepsColumnSelectionAndScroll(t *testing.T) {
	h := start(t, fake.New(500), 100, 30)
	h.deliver(tea.MouseClickMsg{X: h.geo().TableX + 12, Y: h.geo().TableTop, Button: tea.MouseLeft}) // select a column
	col, ok := h.tab().Table().SelectedColumn()
	if !ok {
		t.Fatal("no column selected")
	}
	h.clickBar(" › ")
	if c, ok := h.tab().Table().SelectedColumn(); !ok || c != col {
		t.Errorf("column selection lost across pages: %v %v", c, ok)
	}
}

func TestSinglePageHidesThePager(t *testing.T) {
	h := start(t, fake.New(50), 120, 40)
	h.wantText("50 rows")
	h.wantNoText("‹")
	h.wantNoText("›")
}

func TestLocalSourcesAreNotPaginated(t *testing.T) {
	var b strings.Builder
	b.WriteString("n,v\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&b, "%d,x\n", i)
	}
	src, err := memory.FromCSV(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, src, 120, 40)
	if h.tab().Slice() != nil {
		t.Fatal("local sources must not be sliced")
	}
	h.wantText("500 rows")
	h.wantNoText("‹")
	h.key("G")
	if h.tab().Table().SelectedRowIndex() != 499 {
		t.Errorf("G went to row %d, want the very last", h.tab().Table().SelectedRowIndex())
	}
}

func TestHelpModal(t *testing.T) {
	h := start(t, fake.New(1000), 120, 40)
	h.wantNoText("Keys & mouse")

	h.key("?")
	h.wantText("Keys & mouse")
	h.wantText("half page up")
	h.wantText("change page")
	h.wantText("rows 1–100 of 1,000") // the bar stays visible around the box

	// The table doesn't see keys while it is open; q closes instead of quitting.
	h.key("down")
	if h.tab().Table().SelectedRowIndex() != 0 {
		t.Error("table moved while the help box was open")
	}
	h.key("q")
	if h.quit {
		t.Fatal("q must close the box, not quit")
	}
	h.wantNoText("Keys & mouse")

	// Esc and ? also close it.
	h.key("?")
	h.key("esc")
	h.wantNoText("Keys & mouse")
	h.key("?")
	h.key("?")
	h.wantNoText("Keys & mouse")

	// The clickable "? help" button opens it; clicks inside keep it open,
	// clicks outside close it.
	h.clickBar("? help")
	h.wantText("Keys & mouse")
	bx, by := h.find("Keys & mouse")
	h.click(bx, by)
	h.wantText("Keys & mouse")
	h.click(0, 0)
	h.wantNoText("Keys & mouse")

	// With the box closed again, keys reach the table.
	h.key("down")
	if h.tab().Table().SelectedRowIndex() != 1 {
		t.Error("table should move again")
	}

	h.key("?")
	h.deliver(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if h.quit {
		t.Error("ctrl+c does not quit, even from the help box")
	}
	if h.m.HelpOpen() {
		t.Error("it is escape: the box closes")
	}
}

func TestHelpModalFitsNarrowTerminals(t *testing.T) {
	for _, w := range []int{30, 45, 70, 140} {
		h := start(t, fake.New(1000), w, 40)
		box, x, _ := h.m.modalBox()
		if bw := ansiWidth(box); bw > w || x < 0 {
			t.Errorf("width %d: box %d wide at x=%d", w, bw, x)
		}
		for _, want := range []string{"half page up", "select cell", "change page", "quit"} {
			if !strings.Contains(ansi.Strip(box), want) {
				t.Errorf("width %d: %q dropped from the help box", w, want)
			}
		}
	}
}

func ansiWidth(s string) int {
	w := 0
	for _, l := range strings.Split(s, "\n") {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

func TestBarAdaptsToWidth(t *testing.T) {
	h := start(t, fake.New(5000), 160, 40)
	for width := 14; width <= 120; width += 7 {
		l := h.tab().Footer(width)
		if w := ansi.StringWidth(l.Text); w > width {
			t.Errorf("width %d: bar is %d wide", width, w)
		}
		if l.HelpX0 >= 0 {
			plain := ansi.Strip(l.Text)
			cut := ansi.Cut(plain, l.HelpX0, l.HelpX1)
			if cut != "?" && cut != "? help" {
				t.Errorf("width %d: help button region holds %q", width, cut)
			}
		}
	}
	// Plenty of room: label and full help button.
	l := h.tab().Footer(100)
	if p := ansi.Strip(l.Text); !strings.Contains(p, "rows 1–100 of 5,000") || !strings.HasSuffix(p, "? help") {
		t.Errorf("wide bar: %q", p)
	}
}

func TestErrorsShowInTheBarAndKeepThePagerUsable(t *testing.T) {
	src := fake.New(1000)
	src.Fail = func(q source.Query) error {
		if q.Offset >= 300 {
			return fmt.Errorf("boom")
		}
		return nil
	}
	h := start(t, src, 120, 40)
	h.clickBar(" 10 ")
	h.wantText("error: boom")
	h.wantText("(r: retry)")
	h.clickBar(" 1 ") // pages that still work stay reachable
	h.wantText("rows 1–100 of 1,000")
	h.wantNoText("error: boom")
}

// ---- sorting -----------------------------------------------------------------

// headerLine is the screen line carrying the column headers.
func (h *harness) headerLine() string { return h.screen()[h.geo().TableTop] }

// arrowX is the screen x of the sort arrow in a column's header cell: the
// first arrow glyph to the right of the column's name.
func (h *harness) arrowX(col string) int {
	h.t.Helper()
	line := h.headerLine()
	i := strings.Index(line, col)
	if i < 0 {
		h.t.Fatalf("header %q not on screen: %q", col, line)
	}
	rest := line[i:]
	j := strings.IndexAny(rest, "▲▼")
	if j < 0 {
		h.t.Fatalf("no sort arrow right of %q: %q", col, line)
	}
	return ansi.StringWidth(line[:i]) + ansi.StringWidth(rest[:j])
}

func (h *harness) clickArrowWith(col string, button tea.MouseButton, mod tea.KeyMod) {
	h.t.Helper()
	h.deliver(tea.MouseClickMsg{X: h.arrowX(col), Y: h.geo().TableTop, Button: button, Mod: mod})
	h.deliver(tea.MouseMotionMsg{X: 0, Y: 0}) // pointer leaves the table
}

// clickArrow clicks a column's sort arrow (with mod held for multi-column sorts).
func (h *harness) clickArrow(col string, mod tea.KeyMod) {
	h.t.Helper()
	h.clickArrowWith(col, tea.MouseLeft, mod)
}

// unsort right-clicks a column's arrow, which removes it from the sort.
func (h *harness) unsort(col string) {
	h.t.Helper()
	h.clickArrowWith(col, tea.MouseRight, 0)
}

// order lists the given words in the order their rows appear, top to bottom.
func (h *harness) order(words ...string) string {
	h.t.Helper()
	type hit struct {
		y int
		w string
	}
	var hits []hit
	for y, line := range h.screen()[h.geo().TableTop+1:] {
		for _, w := range words {
			if strings.Contains(line, " "+w+" ") || strings.Contains(line, " "+w) && strings.HasSuffix(strings.TrimSpace(line), w) {
				hits = append(hits, hit{y, w})
			}
		}
	}
	var out []string
	for _, h := range hits {
		out = append(out, h.w)
	}
	return strings.Join(out, " ")
}

const peopleCSV = "id,name,city\n3,carol,B\n1,alice,A\n2,bob,B\n10,dave,A\n"

func peopleHarness(t *testing.T) *harness {
	src, err := memory.FromCSV(strings.NewReader(peopleCSV))
	if err != nil {
		t.Fatal(err)
	}
	return start(t, src, 100, 30)
}

func TestSortACSVFromTheHeader(t *testing.T) {
	h := peopleHarness(t)
	all := []string{"alice", "bob", "carol", "dave"}
	if got := h.order(all...); got != "carol alice bob dave" {
		t.Fatalf("file order: %s", got)
	}
	// Unsorted: the faint ▲ on every column, nothing descending.
	h.wantText("▲")
	h.wantNoText("▼")

	// Two directions: the first click sorts descending, then it flips.
	h.clickArrow("name", 0)
	if got := h.order(all...); got != "dave carol bob alice" {
		t.Errorf("name desc: %s", got)
	}
	h.wantText("▼")

	h.clickArrow("name", 0)
	if got := h.order(all...); got != "alice bob carol dave" {
		t.Errorf("name asc: %s", got)
	}
	h.wantNoText("▼")

	h.clickArrow("name", 0)
	if got := h.order(all...); got != "dave carol bob alice" {
		t.Errorf("name desc again: %s", got)
	}

	// The way back to the file's own order is a right-click on the arrow.
	h.unsort("name")
	if got := h.order(all...); got != "carol alice bob dave" {
		t.Errorf("sort cleared: %s", got)
	}
	h.wantNoText("▼")

	// A CSV id column sorts as numbers (1, 2, 3, 10) although it is text.
	h.clickArrow("id", 0)
	if got := h.order(all...); got != "dave carol bob alice" {
		t.Errorf("id desc should be numeric (10, 3, 2, 1): %s", got)
	}
	h.clickArrow("id", 0)
	if got := h.order(all...); got != "alice bob carol dave" {
		t.Errorf("id asc should be numeric (1, 2, 3, 10): %s", got)
	}
}

func TestMultiColumnSortIsStable(t *testing.T) {
	h := peopleHarness(t)
	all := []string{"alice", "bob", "carol", "dave"}
	h.clickArrow("city", 0) // descending: B before A, file order inside each city
	if got := h.order(all...); got != "carol bob alice dave" {
		t.Fatalf("city desc keeps file order inside each city: %s", got)
	}
	h.clickArrow("name", tea.ModShift) // a second key, descending
	if got := h.order(all...); got != "carol bob dave alice" {
		t.Errorf("city, name desc: %s", got)
	}
	h.wantText("▼1")
	h.wantText("▼2")
	h.clickArrow("name", tea.ModShift) // flips the second key
	if got := h.order(all...); got != "bob carol alice dave" {
		t.Errorf("city desc, name asc: %s", got)
	}
	h.wantText("▲2")
	h.clickArrow("name", tea.ModAlt) // alt works too: flips back
	if got := h.order(all...); got != "carol bob dave alice" {
		t.Errorf("alt flips too: %s", got)
	}
	h.unsort("name") // removes just the second key
	if got := h.order(all...); got != "carol bob alice dave" {
		t.Errorf("second key removed: %s", got)
	}
	if strings.Contains(h.headerLine(), "▼1") {
		t.Errorf("a single key shows no number: %q", h.headerLine())
	}
}

// firstID is the id in the first body row (skipping the line number and cursor bar).
func (h *harness) firstID() string {
	h.t.Helper()
	line := strings.ReplaceAll(h.benchLine(h.geo().TableTop+1), "▎", " ")
	f := strings.Fields(line)
	if len(f) < 2 {
		h.t.Fatalf("no first row: %q", line)
	}
	return f[1]
}

func TestSortingAPaginatedSourceRestartsAtPageOne(t *testing.T) {
	src := fake.New(1000)
	h := start(t, src, 140, 40)

	// Header metadata from the schema: key glyphs, type labels and NULLs.
	h.wantText("⚷ id int64")
	h.wantText("⚿ city string")
	h.wantText("(NULL)") // every 7th note

	// Only id is sortable in the fake source, so it alone carries the faint
	// arrow, and hovering another header changes nothing.
	if n := strings.Count(h.headerLine(), "▲"); n != 1 {
		t.Errorf("want one idle arrow (id), got %d: %q", n, h.headerLine())
	}
	line := h.headerLine()
	i := strings.Index(line, "name")
	h.deliver(tea.MouseMotionMsg{X: ansi.StringWidth(line[:i]), Y: h.geo().TableTop})
	if h.headerLine() != line {
		t.Error("hovering an unsortable header must not change it")
	}
	if h.firstID() != "1" {
		t.Fatalf("natural order starts at id 1, got %s", h.firstID())
	}

	// Go to page 3, move the cursor, then sort: the first click is descending.
	h.clickBar(" › ")
	h.clickBar(" › ")
	h.key("down")
	h.key("down")
	h.wantText("rows 201–300 of 1,000")
	h.clickArrow("id", 0)
	h.wantText("rows 1–100 of 1,000")
	if h.tab().Table().SelectedRowIndex() != 0 || h.tab().Slice().RowBase() != 0 {
		t.Errorf("a sort starts from the top: row %d base %d", h.tab().Table().SelectedRowIndex(), h.tab().Slice().RowBase())
	}
	if h.firstID() != "1000" {
		t.Errorf("descending: first id %s, want 1000", h.firstID())
	}
	calls := src.Calls()
	last := calls[len(calls)-1]
	if len(last.Sort) != 1 || last.Sort[0].Column != "id" || !last.Sort[0].Desc || last.Offset != 0 {
		t.Errorf("the source was asked %+v, not reversed locally", last)
	}

	h.clickArrow("id", 0) // flips to ascending
	if h.firstID() != "1" {
		t.Errorf("ascending: first id %s, want 1", h.firstID())
	}
	calls = src.Calls()
	if last := calls[len(calls)-1]; len(last.Sort) != 1 || last.Sort[0].Desc {
		t.Errorf("ascending query %+v", last)
	}

	// Paging works inside the new order: descending, the last page ends with id 1.
	h.clickArrow("id", 0)
	h.clickBar(" 10 ")
	h.wantText("rows 901–1,000 of 1,000")
	h.key("G")
	lastLine := strings.ReplaceAll(h.benchLine(h.geo().TableTop+h.tab().Table().Height()-2), "▎", " ") // minus the cursor bar
	if got := strings.Fields(lastLine)[1]; got != "1" {
		t.Errorf("last row of the descending order has id %q, want 1", got)
	}

	// A right-click on the arrow returns to the source's natural order, from the top.
	h.unsort("id")
	h.wantText("rows 1–100 of 1,000")
	calls = src.Calls()
	if last := calls[len(calls)-1]; len(last.Sort) != 0 || last.Offset != 0 {
		t.Errorf("cleared sort should query without a sort: %+v", last)
	}
	if h.firstID() != "1" {
		t.Errorf("natural order: first id %s", h.firstID())
	}
}

func TestHelpMentionsSorting(t *testing.T) {
	h := start(t, fake.New(1000), 120, 40)
	h.key("?")
	h.wantText("add sort key")
	h.wantText("clear sort")
}

func TestHelpBoxFitsATypicalTerminalAndMentionsTheSidebar(t *testing.T) {
	for _, size := range [][2]int{{100, 40}, {120, 40}, {140, 40}, {160, 50}} {
		h := start(t, fake.New(1000), size[0], size[1])
		box, _, y := h.m.modalBox()
		if hgt := len(strings.Split(box, "\n")); hgt > size[1] || y < 0 {
			t.Errorf("%v: the help box is %d lines tall, the terminal %d", size, hgt, size[1])
		}
		plain := ansi.Strip(box)
		for _, want := range []string{"open it, or expand", "filter the tree", "move in the tree", "change page", "quit"} {
			if !strings.Contains(plain, want) {
				t.Errorf("%v: %q missing from the help box", size, want)
			}
		}
	}
}

// clipboardText recognises Bubble Tea's set-clipboard message (an unexported
// string type) and returns its text.
func clipboardText(msg tea.Msg) (string, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.String {
		return v.String(), true
	}
	return "", false
}

// hover moves the pointer without pressing anything, as a real mouse does.
func (h *harness) hover(x, y int) { h.deliver(tea.MouseMotionMsg{X: x, Y: y}) }

// hoverBench puts the pointer over the bench's table, which gives it the keyboard.
func (h *harness) hoverBench() {
	g := h.geo()
	h.hover(g.TableX+3, g.TableTop+2)
}
