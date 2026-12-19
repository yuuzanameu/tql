// Package bench is the main working area: a tab bar, the content of the active
// tab (a table with its pager and sort) and a footer. A Tab is everything that
// belongs to one open object; the bench around it only lays it out.
package bench

import (
	"image"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/jsontree"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/pager"
	"github.com/yuuzanameu/tql/internal/schemaview"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/window"
	"github.com/yuuzanameu/tql/internal/table"
	"github.com/yuuzanameu/tql/internal/textedit"
	"github.com/yuuzanameu/tql/internal/viewer"
)

const (
	// DefaultPageSize is the number of rows per page of a paginated source.
	DefaultPageSize = 100
	// MaxPageSize caps a requested page size.
	MaxPageSize = 500

	maxColWidth = 28 // cap for auto-sized columns
)

// Tab is one open object: its data window, table, pager and sort state.
// Non-local sources are paginated; local ones (files already in memory) scroll
// continuously and have neither slice nor pager.
type Tab struct {
	title  string
	origin string // the connection the object came from (shown only to tell same-named tabs apart)
	key    Key    // which object this tab shows, once the shell says so
	hasKey bool
	win    *window.Window
	table  table.Model
	slice  *table.Slice
	pager  pager.Model

	keys         keymap.Map   // what each key does (see package keymap)
	viewer       viewer.Model // the JSON viewer, drawn beside the table while open
	viewerOpen   bool         // the user has it open
	viewerW      int          // the width they dragged it to (0: the default share)
	focusView    bool         // the viewer, not the table, holds the keyboard
	benchFocused bool         // the bench has the keyboard at all
	dragDiv      bool         // the divider is being dragged
	lastDivClick time.Time    // for telling a double click on the divider
	now          func() time.Time
	divHot       bool // the pointer is over the divider
	viewRow      int  // the data row the viewer shows (-1: none)
	viewVer      int  // the window version it was built from
	viewPath     []jsontree.Part
	tableR       image.Rectangle // where the table, the divider and the viewer are on screen
	divR, viewR  image.Rectangle

	filter     *table.Filter  // the "/" filter over what the table shows (this page, or a local file)
	filterIn   textedit.Input // what has been typed into the filter box
	editing    bool           // the filter box has the keyboard
	focusMatch bool           // put the cursor on the first matching cell as soon as there is a row

	schema   source.Schema // the source's columns, to turn sort clicks back into names
	haveCols bool          // columns are sized once the first page has arrived

	src          source.Source // what the tab shows, kept to ask it for its structure
	pageSize     int           // rows per page for a non-local source
	query        *queryState   // set for a query tab: the editor above the results
	schemaOpen   bool          // the structure is showing instead of the data
	schemaView   schemaview.Model
	schemaID     int  // tells this tab's answers from another tab's
	schemaLoaded bool // the structure has been read (r reads it again)

	notice string // what the shell wants said in the footer for now ("press q again to quit")
	status string // a short message in the footer ("copied 3 rows"), until the next key or click

	area   image.Rectangle // where the table goes, in screen coordinates
	footer image.Rectangle // the footer row
}

// Key identifies the object a tab shows: which connection, which object. The
// shell uses it to open an object that is already mounted by switching to its tab.
type Key struct {
	Conn   int
	Object string
}

// SetOrigin names the connection the tab's object came from.
func (t *Tab) SetOrigin(name string) { t.origin = name }

// SetKey records which object the tab shows.
func (t *Tab) SetKey(k Key) { t.key, t.hasKey = k, true }

// Key returns the object the tab shows (ok false when none was set).
func (t *Tab) Key() (Key, bool) { return t.key, t.hasKey }

// NewTab wires a source to a table. pageSize applies to non-local sources.
func NewTab(title string, src source.Source, pageSize int) *Tab {
	t := &Tab{title: title, viewer: viewer.New(), viewRow: -1, now: time.Now, keys: keymap.Default(), pageSize: pageSize,
		schemaView: schemaview.New(keymap.Default()), schemaID: int(nextSchemaID.Add(1))}
	t.attach(src)
	return t
}

// attach makes src the data of the tab: its window, pager, filter and table are built
// anew (an older window is closed, which cancels its requests). A query tab does this
// for every result it gets.
func (t *Tab) attach(src source.Source) {
	if t.win != nil {
		t.win.Close()
	}
	t.src = src
	t.slice, t.pager = nil, pager.Model{}
	t.schema, t.haveCols, t.schemaLoaded = source.Schema{}, false, false
	t.viewRow, t.viewVer, t.viewPath = -1, 0, nil
	t.filterIn.Set("")
	t.editing, t.focusMatch, t.status = false, false, ""
	var data table.Data
	if src.Caps().Local {
		t.win = window.New(src)
		data = t.win
	} else {
		size := min(max(t.pageSize, 10), MaxPageSize)
		// One request per page, and no prefetching beyond the page on screen.
		// A page flip is an expensive fetch and a held key can flip many: the first
		// flip after a pause loads at once, the rest wait until you stop.
		t.win = window.New(src, window.WithPageSize(size), window.WithMargin(0),
			window.WithDebounce(150*time.Millisecond, 3*time.Second),
			window.WithLeadingFetch(300*time.Millisecond))
		t.slice = table.NewSlice(t.win, size)
		t.pager = pager.New(size)
		data = t.slice
	}
	// The filter sits between the table and its data, and is transparent until a
	// query is set. Its rows change when the window's do or the page moves.
	t.filter = table.NewFilter(data, func() int {
		start := 0
		if t.slice != nil {
			start = t.pager.Start()
		}
		return t.win.Version()*1_000_003 + start
	})
	t.table = table.New(table.WithData(t.filter))
	t.table.KeyMap = table.KeyMapFor(t.keys)
}

// Prefetch asks the data for whatever is on screen. While a filter is in force it
// asks for the whole page instead: a filtered table with no matches yet has no
// rows on screen to ask for, but the rows it has not seen are what it must load.
func (t *Tab) Prefetch() tea.Cmd {
	if t.filter.Active() {
		return t.filter.Want(0, 0)
	}
	return t.table.Prefetch()
}

// Close stops everything the tab has in flight. The tab is not used afterwards.
func (t *Tab) Close() {
	t.cancelQuery()
	t.win.Close()
}

// Init starts loading the source.
func (t *Tab) Init() tea.Cmd { return t.win.Init() }

// Read-only views for the shell and for tests.
func (t *Tab) Title() string          { return t.title }
func (t *Tab) Table() table.Model     { return t.table }
func (t *Tab) Pager() pager.Model     { return t.pager }
func (t *Tab) Slice() *table.Slice    { return t.slice }
func (t *Tab) Window() *window.Window { return t.win }

// Ready reports whether the first page has loaded.
func (t *Tab) Ready() bool { return t.win.Ready() }

// setArea positions the table and footer, in screen coordinates.
func (t *Tab) setArea(tableRect, footerRect image.Rectangle) {
	t.area, t.footer = tableRect, footerRect
	t.layout()
}

func (t *Tab) layout() {
	if t.area.Empty() {
		return
	}
	if t.query != nil {
		t.layoutQuery()
	}
	t.layoutPanes()
	t.table.SetSize(t.tableR.Dx(), t.tableR.Dy())
	t.table.SetOrigin(t.tableR.Min.X, t.tableR.Min.Y)
	t.schemaView.SetRect(t.area)
	t.pager.SetOrigin(t.footer.Min.X, t.footer.Min.Y)
	t.applyFocus()
}

// syncPager keeps the pager's page count and the table's slice in step with
// the data, which may grow or shrink as pages arrive.
func (t *Tab) syncPager() {
	if t.slice == nil {
		return
	}
	n, _ := t.win.Len()
	t.pager.SetTotal(n)
	t.slice.SetRange(t.pager.Start(), t.pager.PerPage)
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
func (t *Tab) applySort(keys []table.SortKey) tea.Cmd {
	sort := make([]source.SortKey, 0, len(keys))
	for _, k := range keys {
		if k.Col >= 0 && k.Col < len(t.schema.Columns) {
			sort = append(sort, source.SortKey{Column: t.schema.Columns[k.Col].Name, Desc: k.Desc})
		}
	}
	cmds := []tea.Cmd{t.win.SetQuery(source.Query{Sort: sort})}
	t.table.SetSort(keys)
	if t.slice != nil {
		t.pager.SetPage(0)
		t.slice.SetRange(0, t.pager.PerPage)
	}
	t.table.ToTop()
	t.layout()
	cmds = append(cmds, t.Prefetch())
	return tea.Batch(cmds...)
}

// Update handles a message for this tab. Window messages and mouse messages
// are always processed (a scrollbar drag must end wherever the pointer is
// released); keys only count when the bench has focus.
func (t *Tab) Update(msg tea.Msg, focused bool) tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case table.SortMsg:
		return t.applySort(msg.Keys)
	case table.YankMsg:
		if t.schemaOpen {
			return t.schemaYank(msg)
		}
		return t.yank(msg)
	case schemaMsg:
		t.schemaLoaded = t.gotSchema(msg)
		return nil
	case formatDone:
		return t.gotFormat(msg)
	case queryDone:
		if t.query == nil {
			return nil
		}
		return t.gotQuery(msg)
	case viewer.YankMsg:
		t.status = "copied " + msg.What
		return tea.SetClipboard(msg.Text)
	case viewer.BlurMsg:
		t.FocusTable()
		return nil
	case viewer.CloseMsg:
		t.CloseViewer()
		return nil
	case tea.MouseClickMsg:
		t.status = ""
		t.editing = false // a click elsewhere ends typing in the filter box
		if t.query != nil {
			t.queryClick(msg.X, msg.Y)
		}
	case tea.KeyPressMsg:
		if !focused {
			return nil
		}
		t.status = ""
		if t.schemaOpen {
			return t.schemaKey(msg)
		}
		if t.query != nil {
			if cmd, done := t.queryKey(msg); done {
				return cmd
			}
		}
		if t.ViewerFocused() {
			var cmd tea.Cmd
			t.viewer, cmd = t.viewer.Update(msg)
			return cmd
		}
		if t.editing {
			return t.editFilter(msg)
		}
		switch {
		case t.keys.Is(keymap.TableFilter, msg):
			t.editing = true
			t.filterIn.End()
			return nil
		case msg.String() == "esc":
			// First esc clears a selection or a selected column (the table's own
			// business); with neither, it clears the filter.
			if _, col := t.table.SelectedColumn(); t.filterIn.Value() != "" && !t.table.Selecting() && !col {
				t.setFilter("")
				return t.Prefetch()
			}
		case t.keys.Is(keymap.TableRetry, msg):
			cmds = append(cmds, t.win.Retry())
		case t.keys.Is(keymap.TablePageNext, msg) || t.keys.Is(keymap.TablePagePrev, msg):
			// Next and previous page, for sources that are paginated. These keys
			// are the table's only while it has the keyboard: the shell routes keys
			// to the focused pane, so a future query editor would get them as text.
			if t.slice != nil {
				d := 1
				if t.keys.Is(keymap.TablePagePrev, msg) {
					d = -1
				}
				if t.pager.SetPage(t.pager.Page + d) {
					t.slice.SetRange(t.pager.Start(), t.pager.PerPage)
					t.table.ToTop()
					t.focusMatch = t.filter.Active() // the new page's first match
				}
			}
		}
	}

	if _, ok := msg.(tea.MouseMsg); ok && t.schemaOpen {
		var cmd tea.Cmd
		t.schemaView, cmd = t.schemaView.Update(msg)
		return cmd
	}
	if mm, ok := msg.(tea.MouseMsg); ok && t.query != nil && t.queryMouse(mm) {
		return nil
	}
	if mm, ok := msg.(tea.MouseMsg); ok {
		if cmd, done := t.viewerMouse(mm); done {
			t.layout()
			t.syncViewer()
			return cmd
		}
	}

	cmds = append(cmds, t.win.Update(msg)) // data first, so the rest sees fresh counts
	if !t.haveCols && t.win.Ready() {
		t.schema, _ = t.win.Schema()
		caps := t.win.Caps()
		t.table.SetMaxSortKeys(caps.MaxSortKeys)
		t.table.SetColumns(table.FitColumns(tableColumns(t.schema, caps), t.win.Sample(), 6, maxColWidth))
		t.haveCols = true
	}

	t.syncPager()
	if t.slice != nil {
		var changed bool
		if t.pager, changed = t.pager.Update(msg); changed {
			t.slice.SetRange(t.pager.Start(), t.pager.PerPage)
			t.table.ToTop() // a new page starts at its first row
		}
	}

	var cmd tea.Cmd
	t.table, cmd = t.table.Update(msg)
	cmds = append(cmds, cmd)
	t.placeCursor()                   // rows that were still loading may have arrived
	t.layout()                        // size, page and row count may all have changed
	t.syncViewer()                    // the viewer follows the active row
	cmds = append(cmds, t.Prefetch()) // ask for whatever is now on screen
	return tea.Batch(cmds...)
}

// Hint is a display-only binding: it never matches a key, it only documents a
// gesture or key handled elsewhere.
func Hint(keys, desc string) key.Binding {
	return key.NewBinding(key.WithKeys("·"+keys), key.WithHelp(keys, desc))
}

// HelpGroups lists this tab's keys and mouse gestures for the help box. The keys
// are the ones in force, not the defaults.
func (t *Tab) HelpGroups() [][]key.Binding {
	groups := t.table.KeyMap.FullHelp()
	k := t.keys
	var extra []key.Binding
	if t.slice != nil {
		extra = append(extra, Hint("click ‹ 3 ›", "change page"))
		extra = append(extra, Hint(k.Short(keymap.TablePageNext)+"  "+k.Short(keymap.TablePagePrev), "next / previous page"))
	}
	extra = append(extra,
		Hint(k.Short(keymap.TableFilter), "filter the rows in view"),
		Hint(k.Short(keymap.ToggleViewer), "JSON viewer ("+k.Short(keymap.ViewerToggleWrap)+" wraps), "+k.Short(keymap.ToggleSchema)+" structure"),
		Hint(k.Short(keymap.ViewerFoldAll), "fold all inside"),
		Hint(k.Short(keymap.ViewerUnfoldAll), "unfold all beneath"),
		Hint(k.Short(keymap.ViewerSearch)+" "+k.Short(keymap.ViewerNextMatch)+" "+k.Short(keymap.ViewerPrevMatch), "search viewer"),
		Hint(k.Short(keymap.ViewerYank)+" "+k.Short(keymap.ViewerYankValue)+"/"+k.Short(keymap.ViewerYankPath)+"/"+k.Short(keymap.ViewerYankKey), "copy in viewer"),
		Hint(k.Short(keymap.TableRetry), "retry a failed load"))
	return append(groups, extra)
}

// SetKeymap changes what the tab's keys do (the table's, the viewer's and the tab's
// own: filter, retry, paging) and what the help box says about them.
func (t *Tab) SetKeymap(km keymap.Map) {
	t.keys = km
	t.table.KeyMap = table.KeyMapFor(km)
	t.viewer.SetKeymap(km)
	t.schemaView.SetKeymap(km)
}

// Editing reports whether the filter box is capturing keys, in which case the
// shell must leave them alone (q and ? are letters there).
func (t *Tab) Editing() bool { return t.EditingBox() || t.EditorFocused() }

// EditingBox reports whether a one-line box (the filter, the viewer's search) is
// capturing keys. The query editor is not one: moving the pointer away from it moves
// the keyboard, as from anything else.
func (t *Tab) EditingBox() bool {
	return t.editing || (t.ViewerFocused() && t.viewer.Editing())
}

// FilterText is the standing filter ("" for none).
func (t *Tab) FilterText() string { return t.filterIn.Value() }

// setFilter changes the filter and puts the table back at the top of what is left.
func (t *Tab) setFilter(q string) {
	if t.filterIn.Value() != q {
		t.filterIn.Set(q)
	}
	t.filter.SetQuery(q)
	t.table.ToTop()
	t.layout()
	t.focusMatch = q != ""
	t.placeCursor()
	t.syncViewer() // the viewer follows the row the filter leaves the cursor on
}

// placeCursor puts the active cell on the first cell that matches the filter, in
// the first row, scrolling sideways if that column is out of view. It waits
// (focusMatch stays set) until the rows have loaded.
func (t *Tab) placeCursor() {
	if !t.focusMatch || !t.filter.Active() {
		t.focusMatch = false
		return
	}
	if n, _ := t.filter.Len(); n == 0 {
		return // nothing yet: rows still loading, or nothing matches
	}
	if col, ok := t.filter.MatchCol(0); ok {
		t.table.Goto(0, col)
	}
	t.focusMatch = false
}

// editFilter handles a key while the filter box has the keyboard: typing narrows
// the rows as you go, enter keeps the filter and leaves the box, esc clears it.
func (t *Tab) editFilter(msg tea.KeyPressMsg) tea.Cmd {
	switch t.filterIn.Key(msg) {
	case textedit.Accept:
		t.editing = false
		return nil
	case textedit.Cancel:
		t.editing = false
		t.filterIn.Set("")
		t.setFilter("")
		return t.Prefetch()
	case textedit.Leave:
		t.editing = false // hand the keyboard back to the table
		return nil
	case textedit.Edited:
		t.setFilter(t.filterIn.Value())
		return t.Prefetch()
	}
	return nil
}
