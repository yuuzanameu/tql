package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/pager"
	"tql/source"
	"tql/source/fake"
	"tql/source/memory"
	"tql/source/window"
	"tql/table"
)

const (
	padX        = 4  // blank columns on the left/right of the table
	padY        = 2  // blank lines above/below
	maxColWidth = 28 // cap for auto-sized columns

	defaultPageSize = 100 // rows per page for paginated (non-local) sources
	maxPageSize     = 500
)

type model struct {
	table table.Model
	win   *window.Window
	// slice and pager exist only for non-local sources, which are paginated.
	// Local sources (files already in memory) scroll continuously.
	slice *table.Slice
	pager pager.Model

	schema   source.Schema // the source's columns, to turn sort clicks back into names
	modal    bool          // the keys & mouse help box is open
	haveCols bool          // columns are sized once the first page has arrived
	w, h     int

	// Screen positions computed in relayout().
	tableX, topY     int
	barX, barY, barW int
}

func (m model) Init() tea.Cmd { return m.win.Init() }

// syncPager keeps the pager's page count and the table's slice in step with
// the data, which may grow or shrink as pages arrive.
func (m *model) syncPager() {
	if m.slice == nil {
		return
	}
	n, _ := m.win.Len()
	m.pager.SetTotal(n)
	m.slice.SetRange(m.pager.Start(), m.pager.PerPage)
}

// tableColumns maps a source's schema onto the table's columns: key glyphs,
// type labels, sort arrows and number alignment all come from the metadata, and
// all of it is optional.
func tableColumns(schema source.Schema, caps source.Caps) []table.Column {
	cols := make([]table.Column, len(schema.Columns))
	for i, c := range schema.Columns {
		tc := table.Column{Title: c.Name, Label: c.Label}
		switch {
		case c.Flags&source.PrimaryKey != 0:
			tc.Key = table.KeyPrimary
		case c.Flags&source.Reference != 0:
			tc.Key = table.KeyForeign
		}
		tc.Sortable = c.Flags&source.Sortable != 0 && caps.MaxSortKeys > 0
		if c.Kind == source.KindNumber {
			tc.Align = table.AlignRight
		}
		cols[i] = tc
	}
	return cols
}

// applySort makes the source re-query in the new order. The table never
// reorders anything itself; it asked, and here the answer is fetched. A new
// sort starts again from the top of page 1.
func (m model) applySort(keys []table.SortKey) (tea.Model, tea.Cmd) {
	sort := make([]source.SortKey, 0, len(keys))
	for _, k := range keys {
		if k.Col >= 0 && k.Col < len(m.schema.Columns) {
			sort = append(sort, source.SortKey{Column: m.schema.Columns[k.Col].Name, Desc: k.Desc})
		}
	}
	cmds := []tea.Cmd{m.win.SetQuery(source.Query{Sort: sort})}
	m.table.SetSort(keys)
	if m.slice != nil {
		m.pager.SetPage(0)
		m.slice.SetRange(0, m.pager.PerPage)
	}
	m.table.ToTop()
	m.relayout()
	cmds = append(cmds, m.table.Prefetch())
	return m, tea.Batch(cmds...)
}

func (m model) onHelpButton(x, y int) bool {
	l := m.barLayout(m.barW)
	return l.helpX0 >= 0 && y == m.barY && x >= m.barX+l.helpX0 && x < m.barX+l.helpX1
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case table.SortMsg:
		return m.applySort(msg.Keys)
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		if m.modal {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc", "?", "q", "enter":
				m.modal = false
			}
			return m, nil // the table never sees keys while the box is open
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "?":
			m.modal = true
			return m, nil
		case "r":
			cmds = append(cmds, m.win.Retry())
		}
	case tea.MouseMsg:
		if m.modal {
			if c, ok := msg.(tea.MouseClickMsg); ok && !m.inModal(c.X, c.Y) {
				m.modal = false
			}
			return m, nil
		}
		if c, ok := msg.(tea.MouseClickMsg); ok && c.Button == tea.MouseLeft && m.onHelpButton(c.X, c.Y) {
			m.modal = true
			return m, nil
		}
	}

	cmds = append(cmds, m.win.Update(msg)) // data first, so the rest sees fresh counts
	if !m.haveCols && m.win.Ready() {
		m.schema, _ = m.win.Schema()
		caps := m.win.Caps()
		m.table.SetMaxSortKeys(caps.MaxSortKeys)
		m.table.SetColumns(table.FitColumns(tableColumns(m.schema, caps), m.win.Sample(), 6, maxColWidth))
		m.haveCols = true
	}

	m.syncPager()
	if m.slice != nil {
		var changed bool
		if m.pager, changed = m.pager.Update(msg); changed {
			m.slice.SetRange(m.pager.Start(), m.pager.PerPage)
			m.table.ToTop() // a new page starts at its first row
		}
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	cmds = append(cmds, cmd)
	m.relayout()                            // size, page and row count may all have changed
	cmds = append(cmds, m.table.Prefetch()) // ask for whatever is now on screen
	return m, tea.Batch(cmds...)
}

// relayout fits the table into the padded terminal area and centres the
// block (table, blank line, bottom bar). It runs after every message, so
// resizing the terminal or zooming with ctrl+/- reflows instantly.
func (m *model) relayout() {
	if m.w <= 0 || m.h <= 0 {
		return
	}
	availW := max(m.w-2*padX, 1)
	availH := max(m.h-2*padY, 1)
	m.table.SetSize(availW, availH-2) // leave the blank line and the bar

	blockH := m.table.Height() + 2
	m.topY = max((m.h-blockH)/2, 0)
	m.tableX = max((m.w-m.table.Width())/2, 0)
	m.table.SetOrigin(m.tableX, m.topY)

	m.barW = min(max(m.table.Width(), 46), availW)
	m.barX = max((m.w-m.barW)/2, 0)
	m.barY = m.topY + m.table.Height() + 1
	m.pager.SetOrigin(m.barX, m.barY)
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m model) View() tea.View {
	var out string
	switch {
	case m.w < 20 || m.h < 6:
		out = "terminal too small"
	case !m.win.Ready():
		msg := dim.Render("loading…")
		if err := m.win.Err(); err != nil {
			msg = warn.Render(ansi.Truncate("error: "+err.Error()+"  (r: retry, q: quit)", m.w-2, "…"))
		}
		out = strings.Repeat("\n", m.h/2) + indent(msg, max((m.w-lipgloss.Width(msg))/2, 0))
	default:
		out = strings.Repeat("\n", m.topY) +
			indent(m.table.View(), m.tableX) + "\n\n" +
			indent(m.barLayout(m.barW).text, m.barX)
		if m.modal {
			box, x, y := m.modalBox()
			out = overlay(out, m.w, m.h, box, x, y)
		}
	}
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover needs motion events
	return v
}

// newApp wires a source to the table. Non-local sources are paginated;
// local ones (files already in memory) scroll continuously.
func newApp(src source.Source, pageSize int) model {
	m := model{}
	var data table.Data
	if src.Caps().Local {
		m.win = window.New(src)
		data = m.win
	} else {
		size := min(max(pageSize, 10), maxPageSize)
		// One request per page, and no prefetching beyond the page on screen.
		m.win = window.New(src, window.WithPageSize(size), window.WithMargin(0))
		m.slice = table.NewSlice(m.win, size)
		m.pager = pager.New(size)
		data = m.slice
	}
	m.table = table.New(table.WithData(data))
	return m
}

// loadFile reads a data file into memory. The format comes from the extension
// unless it is given explicitly ("json" or "csv").
func loadFile(path, format string) (source.Source, error) {
	format = strings.ToLower(format)
	if format != "" && format != "json" && format != "csv" {
		return nil, fmt.Errorf("unknown format %q: use json or csv", format)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	if format == "" {
		switch ext := strings.ToLower(filepath.Ext(path)); ext {
		case ".json":
			format = "json"
		case ".csv":
			format = "csv"
		case ".jsonl", ".ndjson":
			return nil, fmt.Errorf("%s: JSON Lines is not supported yet (expected a JSON array of objects)", path)
		default:
			return nil, fmt.Errorf("%s: cannot tell the format from the extension; use -format json or -format csv", path)
		}
	}

	var src *memory.Source
	if format == "json" {
		src, err = memory.FromJSON(file)
	} else {
		src, err = memory.FromCSV(file)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return src, nil
}

func openSource(path, format string, fakeRows, fakeCols int, latency time.Duration) (source.Source, error) {
	if fakeRows > 0 {
		s := fake.New(fakeRows)
		s.Cols = fakeCols
		s.Latency = latency
		return s, nil
	}
	return loadFile(path, format)
}

// needFile checks there is something to open: a file, or generated rows. There
// is deliberately no default file.
func needFile(path string, fakeRows int) error {
	if path == "" && fakeRows == 0 {
		return errors.New("no file given")
	}
	return nil
}

// fatal reports an error the way command-line tools do: one line, no timestamp.
func fatal(err error) {
	fmt.Fprintf(os.Stderr, "tql: %v\n", err)
	os.Exit(1)
}

func main() {
	format := flag.String("format", "", "file format: json or csv (default: from the file extension)")
	fakeRows := flag.Int("fake", 0, "browse N generated rows instead of a file (for development)")
	fakeCols := flag.Int("cols", 0, "number of columns for -fake (default 8); try 30 to scroll sideways")
	pageSize := flag.Int("page-size", defaultPageSize, "rows per page for non-local sources (10-500)")
	latency := flag.Duration("latency", 0, "artificial per-request latency for -fake, e.g. 150ms")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [flags] [file.json | file.csv]\n\n", os.Args[0])
		fmt.Fprintln(os.Stderr, "A .json file must hold an array of objects; a .csv file needs a header row.")
		fmt.Fprintln(os.Stderr)
		flag.PrintDefaults()
	}
	flag.Parse()

	path := flag.Arg(0)
	if err := needFile(path, *fakeRows); err != nil {
		fmt.Fprintf(os.Stderr, "tql: %v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}
	src, err := openSource(path, *format, *fakeRows, *fakeCols, *latency)
	if err != nil {
		fatal(err)
	}

	m := newApp(src, *pageSize)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fatal(err)
	}
}
