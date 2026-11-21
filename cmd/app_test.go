package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/source"
	"tql/source/fake"
	"tql/source/memory"
)

// harness drives the model like Bubble Tea would: deliver a message, run the
// commands it returns, feed their results back, until nothing is left.
type harness struct {
	t    *testing.T
	m    model
	quit bool
}

func start(t *testing.T, src source.Source, w, h int) *harness {
	t.Helper()
	hs := &harness{t: t, m: newApp(src, 100)}
	hs.deliver(tea.WindowSizeMsg{Width: w, Height: h})
	hs.run(hs.m.Init())
	if !hs.m.win.Ready() {
		t.Fatalf("source did not load: %v", hs.m.win.Err())
	}
	return hs
}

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
	h.m = next.(model)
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
	line := h.screen()[h.m.barY]
	i := strings.Index(line, s)
	if i < 0 {
		h.t.Fatalf("%q not on the bar: %q", s, line)
	}
	h.click(ansi.StringWidth(line[:i])+1, h.m.barY)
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
func (h *harness) bottomLine() string { return strings.TrimSpace(h.screen()[h.m.barY]) }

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
	if got := h.m.pager.TotalPages; got != 10 {
		t.Fatalf("pages %d", got)
	}
	h.wantText("Asha Iyer") // row 1 content

	// Next page: the gutter continues from 101, the cursor is back on row 1.
	h.key("down")
	h.key("down")
	h.clickBar(" › ")
	h.wantText("rows 101–200 of 1,000")
	if h.m.slice.RowBase() != 100 || h.m.table.SelectedRowIndex() != 0 {
		t.Fatalf("base %d, active row %d", h.m.slice.RowBase(), h.m.table.SelectedRowIndex())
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
	if h.m.table.SelectedRowIndex() != 99 {
		t.Errorf("G went to page row %d", h.m.table.SelectedRowIndex())
	}
	h.wantText(" 1000 ")
	h.key("g")
	if h.m.table.SelectedRowIndex() != 0 {
		t.Errorf("g went to page row %d", h.m.table.SelectedRowIndex())
	}
}

func TestPageChangeKeepsColumnSelectionAndScroll(t *testing.T) {
	h := start(t, fake.New(500), 100, 30)
	h.deliver(tea.MouseClickMsg{X: h.m.tableX + 12, Y: h.m.topY, Button: tea.MouseLeft}) // select a column
	col, ok := h.m.table.SelectedColumn()
	if !ok {
		t.Fatal("no column selected")
	}
	h.clickBar(" › ")
	if c, ok := h.m.table.SelectedColumn(); !ok || c != col {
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
	if h.m.slice != nil {
		t.Fatal("local sources must not be sliced")
	}
	h.wantText("500 rows")
	h.wantNoText("‹")
	h.key("G")
	if h.m.table.SelectedRowIndex() != 499 {
		t.Errorf("G went to row %d, want the very last", h.m.table.SelectedRowIndex())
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
	if h.m.table.SelectedRowIndex() != 0 {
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
	if h.m.table.SelectedRowIndex() != 1 {
		t.Error("table should move again")
	}

	h.key("?")
	h.deliver(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !h.quit {
		t.Error("ctrl+c must always quit")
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
		l := h.m.barLayout(width)
		if w := ansi.StringWidth(l.text); w > width {
			t.Errorf("width %d: bar is %d wide", width, w)
		}
		if l.helpX0 >= 0 {
			plain := ansi.Strip(l.text)
			cut := ansi.Cut(plain, l.helpX0, l.helpX1)
			if cut != "?" && cut != "? help" {
				t.Errorf("width %d: help button region holds %q", width, cut)
			}
		}
	}
	// Plenty of room: label and full help button.
	l := h.m.barLayout(100)
	if p := ansi.Strip(l.text); !strings.Contains(p, "rows 1–100 of 5,000") || !strings.HasSuffix(p, "? help") {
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
