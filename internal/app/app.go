// Package app is the shell: it arranges the rail, the sidebar and the bench,
// decides who has focus, routes keys and mouse events, and owns the help box.
package app

import (
	"context"
	"io"
	"os"

	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tql/internal/bench"
	"tql/internal/connection"
	"tql/internal/connform"
	"tql/internal/connlist"
	"tql/internal/editor"
	"tql/internal/keymap"
	"tql/internal/layout"
	"tql/internal/rail"
	"tql/internal/sidebar"
	"tql/internal/source"
	"tql/internal/theme"
)

// Focus says which pane gets the keyboard.
type Focus int

const (
	FocusBench Focus = iota
	FocusSidebar
)

const (
	minW, minH  = 40, 8                  // below this the screen is too small to use
	doubleClick = 400 * time.Millisecond // two divider clicks closer than this reset its width
)

var (
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
	divIdle  = lipgloss.NewStyle().Foreground(theme.Raised).Background(theme.Chrome)
	divHot   = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1")).Background(theme.Chrome)
	divDrag  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454")).Background(theme.Chrome)
	tooltips = lipgloss.NewStyle().Foreground(lipgloss.Color("#EEE8D5")).Background(theme.Raised)
)

// Model is the whole application.
type Model struct {
	shell     layout.Shell
	rail      rail.Model
	tree      sidebar.Model // the Tables view of the sidebar
	bench     bench.Model
	list      connlist.Model // the Connections view of the sidebar
	form      connform.Model // the add/edit pop-up, while formOpen
	draft     connform.Model // the add form as it was left, kept for the session
	hasDraft  bool
	formOpen  bool
	focus     Focus
	heldKey   *tea.KeyPressMsg // the chord's first key, to type if no chord follows (Insert mode)
	pending   string           // the first key of a two-key chord (next_tab, prev_tab), waiting for the second
	keys      keymap.Map       // what each key does
	store     ConnectionStore
	storeNote string // where saved connections are kept, as the pop-up says it
	lastTabs  int    // how many tabs there were at the last sync: closing the last one moves the focus
	modal     bool   // the keys & mouse help box is open
	w, h      int

	conns     []connection.Connection
	pageSize  int
	candDirty bool                  // the tables and columns the editor completes may have changed
	format    []string              // the query editor's formatter command
	openFirst bool                  // open the first connection that loads, once, when nothing is open
	opened    bool                  // that has happened (or the user opened something themselves)
	listed    []*sidebar.ObjectsMsg // each connection's listing once it has arrived, in connection order

	flashed    bool // a one-line notice is up (see flash); the next key or click takes it away
	quitAsked  bool // q was pressed once: the footer asks for it again
	byMouse    bool // the last thing the user did was click (so an object they clicked open does not pull the keyboard away from the pointer)
	dragging   bool // the divider is being dragged
	dividerHot bool // the pointer is over the divider
	lastClick  time.Time
	now        func() time.Time
}

// Options say what the app starts with.
type Options struct {
	// Connections are listed in the sidebar's Tables view.
	Connections []connection.Connection
	// PageSize is the rows per page for paginated sources (0: the default).
	PageSize int
	// OpenFirst opens the first object that loads, so `tql file` shows the file at
	// once instead of waiting for a click.
	OpenFirst bool
	// Store, if set, keeps saved connections (servers) in the settings file as they
	// are added, changed and removed. Without it they last for the session only.
	Store ConnectionStore
	// StorePath is where the store writes, for the pop-up to say so.
	StorePath string
	// Keymap says what each key does (the zero value is the default key map).
	Keymap keymap.Map
	// Format is the command that formats SQL in the query editor (nil: sqlfluff).
	Format []string
	// Tab is a tab that is open from the start (for tests and simple setups).
	Tab *bench.Tab
}

// New builds the shell.
func New(o Options) Model {
	if o.PageSize <= 0 {
		o.PageSize = bench.DefaultPageSize
	}
	km := o.Keymap
	if km.IsZero() {
		km = keymap.Default()
	}
	m := Model{
		keys:      km,
		shell:     layout.New(layout.DefaultConfig()),
		rail:      rail.New(),
		tree:      sidebar.New(o.Connections),
		list:      connlist.New(),
		bench:     bench.New(o.Tab),
		focus:     FocusSidebar, // the first thing to do is pick something to open
		now:       time.Now,
		conns:     o.Connections,
		pageSize:  o.PageSize,
		format:    o.Format,
		openFirst: o.OpenFirst,
		opened:    o.Tab != nil,
		listed:    make([]*sidebar.ObjectsMsg, len(o.Connections)),
	}
	m.store, m.storeNote = o.Store, tilde(o.StorePath)
	m.tree.SetKeymap(km)
	m.list.SetKeymap(km)
	if o.Tab != nil {
		o.Tab.SetKeymap(km)
	}
	m.syncList()
	return m
}

// syncList gives the Connections view the saved connections. Files (and the
// generated rows) are not among them: a file is something opened for a look, it
// lives in the Tables view, and there is nothing about it to edit or to keep.
func (m *Model) syncList() {
	var items []connlist.Item
	for i, c := range m.conns {
		if !connection.OneOff(c) {
			items = append(items, connlist.Item{Index: i, Name: c.Name(), Kind: c.Kind()})
		}
	}
	m.list.SetItems(items)
}

// SetClock replaces the clock used to detect double clicks (for tests).
func (m *Model) SetClock(now func() time.Time) { m.now = now }

// Read-only views, for tests.
func (m Model) Bench() bench.Model                   { return m.bench }
func (m Model) Tree() sidebar.Model                  { return m.tree }
func (m Model) Shell() layout.Shell                  { return m.shell }
func (m Model) Rail() rail.Model                     { return m.rail }
func (m Model) Focus() Focus                         { return m.focus }
func (m Model) HelpOpen() bool                       { return m.modal }
func (m Model) Form() connform.Model                 { return m.form }
func (m Model) FormOpen() bool                       { return m.formOpen }
func (m Model) List() connlist.Model                 { return m.list }
func (m Model) Connections() []connection.Connection { return m.conns }

func (m Model) Init() tea.Cmd { return tea.Batch(m.bench.Init(), m.tree.Init()) }

// relayout recomputes every pane's rectangle. It runs after anything that can
// change them: a resize, collapsing the sidebar, dragging the divider.
func (m *Model) relayout() {
	m.shell.Resize(m.w, m.h)
	r := m.shell.Rects()
	m.bench.SetRect(r.Bench)
	m.tree.SetRect(r.Sidebar) // empty when the sidebar is hidden
	m.list.SetRect(r.Sidebar)
	m.placeForm()
	if !r.SidebarVisible {
		m.focus = FocusBench // a hidden sidebar cannot hold the focus
		m.dragging, m.dividerHot = false, false
	}
	m.syncFocus()
}

func (m *Model) setFocus(f Focus) {
	m.focus = f
	m.syncFocus()
}

// syncFocus tells the panes whether they hold the keyboard. The tree only does
// while the Tables view is showing.
func (m *Model) syncFocus() {
	m.bench.SetFocused(m.focus == FocusBench)
	m.tree.SetFocused(m.focus == FocusSidebar && m.rail.Current == rail.Tables)
	m.list.SetFocused(m.focus == FocusSidebar && m.rail.Current == rail.Connections)
}

// connsShowing reports whether the sidebar shows the Connections view.
func (m Model) connsShowing() bool { return m.shell.Visible() && m.rail.Current == rail.Connections }

// placeForm centres the add/edit pop-up (and narrows it on a small terminal).
func (m *Model) placeForm() {
	if !m.formOpen {
		return
	}
	m.form.FitTo(m.w)
	w, h := m.form.Size()
	m.form.SetOrigin(max((m.w-w)/2, 0), max((m.h-h)/2, 0))
}

// ConnectionStore keeps saved connections in the settings file. Only servers are
// saved: a file is opened for a look, and a file can move at any time.
type ConnectionStore interface {
	Add(connection.Settings) error
	Replace(oldName string, s connection.Settings) error
	Remove(name string) error
}

// persist saves what a form asked for, if it concerns a saved connection, and
// returns the reason it could not (or "").
func (m *Model) persist(msg tea.Msg) string {
	switch msg := msg.(type) {
	case connform.SaveMsg:
		var old connection.Connection
		var oldSaved bool
		if msg.Index >= 0 && msg.Index < len(m.conns) {
			old = m.conns[msg.Index]
			_, oldSaved = connection.SettingsOf(old)
		}
		newSet, newSaved := connection.SettingsOf(msg.Conn)
		if newSaved {
			// Two saved connections cannot share a name: the file would not read back.
			for i, c := range m.conns {
				if _, saved := connection.SettingsOf(c); saved && i != msg.Index && c.Name() == msg.Conn.Name() {
					return "a saved connection called " + msg.Conn.Name() + " already exists: give this one another name"
				}
			}
		}
		if m.store == nil {
			return ""
		}
		var err error
		switch {
		case newSaved && oldSaved:
			err = m.store.Replace(old.Name(), newSet)
		case newSaved:
			err = m.store.Add(newSet)
		case oldSaved: // a saved server turned into a file: it is no longer a saved connection
			err = m.store.Remove(old.Name())
		}
		if err != nil {
			return "could not save the settings: " + err.Error()
		}
	case connform.RemoveMsg:
		if msg.Index >= 0 && msg.Index < len(m.conns) {
			old := m.conns[msg.Index]
			if _, ok := connection.SettingsOf(old); ok && m.store != nil {
				if err := m.store.Remove(old.Name()); err != nil {
					return "could not save the settings: " + err.Error()
				}
			}
		}
	}
	return ""
}

// openForm shows the add/edit pop-up.
func (m *Model) openForm(f connform.Model) {
	if m.store != nil {
		f.SetNote(m.storeNote)
	}
	m.form, m.formOpen = f, true
	m.placeForm()
}

// openAdd shows the add-connection form: empty the first time, and afterwards as
// it was left (the draft lasts as long as the app runs).
func (m *Model) openAdd() {
	if m.hasDraft {
		m.openForm(m.draft)
		return
	}
	m.openForm(connform.NewAdd())
}

// hideForm closes the pop-up without losing an add form's contents: esc, a click
// outside and the toggle key all come here. (An edit form is rebuilt from its
// connection each time, so there is nothing to keep.)
func (m *Model) hideForm() {
	if m.formOpen && m.form.Adding() {
		m.draft, m.hasDraft = m.form, true
	}
	m.formOpen = false
}

// applyForm carries out what the pop-up asked for. Connections live for the
// session only: nothing is written anywhere.
func (m *Model) applyForm(msg tea.Msg) tea.Cmd {
	// A saved connection goes to the settings file first. If that fails nothing else
	// happens: the form stays open with the reason, so what was typed is not lost.
	if problem := m.persist(msg); problem != "" {
		m.form = m.form.WithError(problem)
		return nil
	}
	m.formOpen = false
	m.hasDraft = false // saved or removed: the draft has been used
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case connform.SaveMsg:
		if connection.OneOff(msg.Conn) {
			// A file is listed in the Tables view, so go there: staying on the empty
			// Connections list would look as if nothing had been added.
			m.rail.Current = rail.Tables
			m.shell.SetOpen(true)
		}
		if msg.Index < 0 || msg.Index >= len(m.conns) {
			m.conns = append(m.conns, msg.Conn)
			m.listed = append(m.listed, nil)
			// Adding it is the user's own act, so it connects now (checking what was typed).
			cmd = tea.Batch(m.tree.Add(msg.Conn), m.tree.Expand(len(m.conns)-1))
		} else {
			// Whatever the old settings had open is no longer what is shown.
			m.bench.CloseConn(msg.Index)
			closeConn(m.conns[msg.Index])
			m.conns[msg.Index] = msg.Conn
			m.listed[msg.Index] = nil
			cmd = tea.Batch(m.tree.Replace(msg.Index, msg.Conn), m.tree.Expand(msg.Index))
		}
	case connform.RemoveMsg:
		if msg.Index >= 0 && msg.Index < len(m.conns) {
			m.bench.DropConn(msg.Index)
			closeConn(m.conns[msg.Index])
			m.conns = append(m.conns[:msg.Index:msg.Index], m.conns[msg.Index+1:]...)
			m.listed = append(m.listed[:msg.Index:msg.Index], m.listed[msg.Index+1:]...)
			m.tree.Remove(msg.Index)
		}
	}
	m.syncList()
	m.syncMarks()
	m.relayout()
	return tea.Batch(cmd, m.bench.Prefetch())
}

// treeShowing reports whether the sidebar shows the tree (the Tables view).
func (m Model) treeShowing() bool { return m.shell.Visible() && m.rail.Current == rail.Tables }

// openedMsg is the result of opening an object.
type openedMsg struct {
	uid  int // which sidebar entry asked; the answer is dropped if that entry changed
	conn int
	obj  connection.Object
	src  source.Source
	err  error
}

// openCmd opens an object off the UI thread.
func (m Model) openCmd(i int, o connection.Object) tea.Cmd {
	c, uid := m.conns[i], m.tree.UID(i)
	return func() tea.Msg {
		src, err := c.Open(context.Background(), o)
		return openedMsg{uid: uid, conn: i, obj: o, src: src, err: err}
	}
}

// syncMarks tells the sidebar which objects have tabs and which one is active.
func (m *Model) syncMarks() {
	// Closing the last tab leaves the bench with nothing to hold the keyboard for:
	// the focus moves to the sidebar, where the next thing to open is picked. A
	// collapsed sidebar stays collapsed (the user hid it on purpose).
	n := len(m.bench.Tabs())
	if m.lastTabs > 0 && n == 0 && m.focus == FocusBench && m.shell.Visible() {
		m.setFocus(FocusSidebar)
	}
	m.lastTabs = n
	var ms []sidebar.Mount
	for _, k := range m.bench.Mounted() {
		ms = append(ms, sidebar.Mount{Conn: k.Conn, Object: k.Object})
	}
	m.tree.SetMounted(ms)
	if t := m.bench.Tab(); t != nil {
		if k, ok := t.Key(); ok {
			m.tree.SetOpen(k.Conn, k.Object, true)
			return
		}
	}
	m.tree.SetOpen(0, "", false)
}

// show mounts an opened object as a new tab at the end of the strip, activates
// it and gives it the keyboard. An object that already has a tab just gets it
// activated (it can have lost the race with a second click while opening).
func (m *Model) show(msg openedMsg) tea.Cmd {
	key := bench.Key{Conn: msg.conn, Object: msg.obj.Name}
	m.opened = true
	m.takeKeyboardForOpen()
	if i := m.bench.Find(key); i >= 0 {
		m.bench.Activate(i)
		m.syncMarks()
		return m.bench.Prefetch()
	}
	tab := bench.NewTab(connection.Title(m.conns[msg.conn], msg.obj), msg.src, m.pageSize)
	tab.SetKeymap(m.keys)
	tab.SetOrigin(m.conns[msg.conn].Name())
	tab.SetKey(key)
	m.bench.AddTab(tab)
	m.syncMarks()
	m.relayout()
	return tea.Batch(tab.Init(), m.bench.Prefetch())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// ctrl+[ is escape for people who type vim (most terminals send the very same
	// byte for both; the ones that tell them apart get them treated alike), and
	// ctrl+c is escape too: a habitual ctrl+c means "cancel", never "quit". Done
	// here so every pane below sees an ordinary esc.
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		m.byMouse = false
		m.clearFlash()
		if m.quitAsked && !m.keys.Is(keymap.Quit, ev) {
			m.cancelQuit() // any other key answers "no"
		}
	case tea.MouseClickMsg:
		m.byMouse = true
		m.cancelQuit()
		m.clearFlash()
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if s := k.String(); s == "ctrl+[" || s == "ctrl+c" {
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg, tea.PasteMsg:
	default:
		m.candDirty = true // a listing, a schema or a tab arrived
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.relayout()
		return m, m.bench.Prefetch()

	case bench.OpenHelpMsg:
		m.modal = true
		return m, nil

	case sidebar.ObjectsMsg:
		if msg.UID != 0 && msg.UID != m.tree.UID(msg.Conn) {
			return m, nil // for a connection that was edited or removed meanwhile
		}
		m.tree, _ = m.tree.Update(msg)
		if msg.Conn >= 0 && msg.Conn < len(m.listed) {
			listing := msg
			m.listed[msg.Conn] = &listing
		}
		// `tql file` should show the file, not wait for a click. Only the files given
		// on the command line count (a saved connection never opens by itself), taken
		// in the order given: wait for earlier ones to finish, and open the first that
		// has something, so which file opens never depends on which one happened to
		// load fastest. Once only, and not if the user got there first.
		if m.openFirst && !m.opened {
			for i, l := range m.listed {
				if !connection.OneOff(m.conns[i]) {
					continue
				}
				switch {
				case l == nil:
					return m, nil // an earlier file is still loading
				case l.Err == nil && len(l.Objects) > 0:
					m.opened = true
					return m, m.openCmd(i, l.Objects[0])
				}
			}
		}
		return m, nil

	case sidebar.OpenMsg:
		if i := m.bench.Find(bench.Key{Conn: msg.Conn, Object: msg.Object.Name}); i >= 0 {
			m.opened = true
			m.bench.Activate(i) // already mounted: just go to its tab
			m.syncMarks()
			m.takeKeyboardForOpen()
			return m, m.bench.Prefetch()
		}
		m.opened = true // the user chose; no auto-open after this
		return m, m.openCmd(msg.Conn, msg.Object)

	case connlist.AddMsg:
		m.openAdd()
		return m, nil

	case connlist.EditMsg:
		if msg.Index >= 0 && msg.Index < len(m.conns) {
			m.openForm(connform.NewEdit(msg.Index, m.conns[msg.Index]))
		}
		return m, nil

	case connform.SaveMsg, connform.RemoveMsg:
		return m, m.applyForm(msg)

	case connform.CancelMsg:
		if m.form.Adding() {
			m.hasDraft = false // Cancel means it: the next + starts empty
		}
		m.formOpen = false
		return m, nil

	case connform.HideMsg:
		m.hideForm()
		return m, nil

	case openedMsg:
		if msg.uid != 0 && msg.uid != m.tree.UID(msg.conn) {
			return m, nil // the connection changed while the object was opening
		}
		if msg.err != nil {
			m.tree.Fail(msg.conn, msg.err)
			return m, nil
		}
		return m, m.show(msg)

	case tea.KeyPressMsg:
		// ctrl+z does not suspend (and ctrl+c, now escape, does not quit): only q
		// leaves, so a habit never loses the session.
		if msg.String() == "ctrl+z" {
			return m, nil
		}
		if m.formOpen {
			if m.keys.Is(keymap.NewConnection, msg) {
				m.hideForm() // the same key that opened it puts it away, contents kept
				return m, nil
			}
			var cmd tea.Cmd
			m.form, cmd = m.form.Update(msg)
			return m, cmd // everything else is typing: q and ? are letters here
		}
		if m.modal {
			// The box closes with esc, enter, or the keys that open it and quit.
			if s := msg.String(); s == "esc" || s == "enter" || m.keys.Is(keymap.Help, msg) || m.keys.Is(keymap.Quit, msg) {
				m.modal = false
			}
			return m, nil // nothing else sees keys while the box is open
		}
		if m.focus == FocusSidebar && m.treeShowing() && m.tree.Editing() {
			// The filter box is capturing keys: q, ? and r are letters here.
			var cmd tea.Cmd
			m.tree, cmd = m.tree.Update(msg)
			return m, cmd
		}
		if m.focus == FocusBench && m.bench.Editing() {
			// The table's filter box or a query editor is capturing keys: q, ? and the
			// plain shell keys are ordinary input here. A query editor still leaves the
			// shell keys that need ctrl or alt (close tab, new query, hop to the sidebar).
			// ctrl+w is not one of them while typing (Insert mode): many terminals send
			// ctrl+backspace as ctrl+w, and there it deletes a word, as in Neovim. In Normal
			// mode it is the shell's again (close the tab); alt+w closes it from either.
			if m.bench.EditorFocused() && !m.bench.EditingBox() {
				typing := m.bench.EditorInsert()
				// The tab chords ([b, ]b) belong to the bench, not the editor. In Normal and
				// Visual mode those keys are no commands of the editor's. In Insert mode they
				// are characters, so the chord only wins when there is another tab to go to,
				// and a first key that turns out not to be a chord is typed after all.
				if !typing || len(m.bench.Tabs()) > 1 {
					if m.pending != "" {
						held := m.heldKey
						m.heldKey = nil
						if cmd, handled := m.shellKey(msg); handled {
							if m.pending != "" && held != nil && typing { // "]]": the first was a character
								m.bench, _ = m.bench.Update(*held)
								k := msg
								m.heldKey = &k
							}
							return m, cmd
						}
						if held != nil && typing {
							m.bench, _ = m.bench.Update(*held) // not a chord: type the first key
						}
					} else if m.isChordStart(msg) {
						if cmd, handled := m.shellKey(msg); handled {
							k := msg
							m.heldKey = &k
							return m, cmd
						}
					}
				}
				if msg.Mod&(tea.ModCtrl|tea.ModAlt) != 0 && !(msg.String() == "ctrl+w" && typing) && !m.bench.EditorWantsKey(msg) {
					if cmd, handled := m.shellKey(msg); handled {
						return m, cmd
					}
				}
			}
			if m.candDirty && m.bench.EditorFocused() {
				m.pushCandidates()
			}
			var cmd tea.Cmd
			m.bench, cmd = m.bench.Update(msg)
			return m, tea.Batch(cmd, m.bench.Prefetch())
		}
		if cmd, handled := m.shellKey(msg); handled {
			return m, cmd
		}
		switch {
		case m.keys.Is(keymap.Quit, msg) && m.focus == FocusBench && m.bench.SchemaOpen():
			// The structure view has the keyboard: q takes it back to the data.
			return m, tea.Batch(m.bench.ToggleSchema(), m.bench.Prefetch())
		case m.keys.Is(keymap.Quit, msg) && m.focus == FocusBench && m.bench.ViewerFocused():
			// The pane that has the keyboard handles q: the JSON viewer closes itself.
			m.bench.CloseViewer()
			return m, m.bench.Prefetch()
		case m.keys.Is(keymap.Quit, msg):
			// One q is easy to press by accident: the first asks, the second quits.
			if m.quitAsked {
				return m, tea.Quit
			}
			m.quitAsked = true
			m.bench.SetNotice("press " + m.keys.Short(keymap.Quit) + " again to quit  (any other key cancels)")
			return m, nil
		case m.keys.Is(keymap.Help, msg):
			m.modal = true
			return m, nil
		}
		if m.focus == FocusSidebar {
			if m.treeShowing() {
				var cmd tea.Cmd
				m.tree, cmd = m.tree.Update(msg)
				return m, cmd
			}
			if m.connsShowing() {
				var cmd tea.Cmd
				m.list, cmd = m.list.Update(msg)
				return m, cmd
			}
			return m, nil
		}

	case tea.PasteMsg:
		if m.formOpen {
			m.form, _ = m.form.Update(msg)
			return m, nil
		}
		if m.modal {
			return m, nil
		}
		if m.focus == FocusSidebar && m.treeShowing() && m.tree.Editing() {
			m.tree = m.tree.Paste(msg.Content) // into the sidebar's filter box
			return m, nil
		}
		if m.focus == FocusBench {
			return m, m.bench.Paste(msg)
		}
		return m, nil

	case tea.MouseMsg:
		var done bool
		var cmd tea.Cmd
		if m, cmd, done = m.mouse(msg); done {
			return m, cmd
		}
	}

	var cmd tea.Cmd
	m.bench, cmd = m.bench.Update(msg)
	m.syncMarks() // a tab may have been selected or closed
	return m, tea.Batch(cmd, m.bench.Prefetch())
}

// shellKey handles the shell's own keys (see Keys). They work from any pane, and
// never while something is capturing the keyboard (the help box, the form, a
// filter box). It reports whether it used the key.
func (m *Model) shellKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	k := msg.String()
	nf, ns, nOK := m.keys.Chord(keymap.NextTab)
	pf, ps, pOK := m.keys.Chord(keymap.PrevTab)
	if p := m.pending; p != "" {
		m.pending = "" // whatever comes next, the first key of the chord has been spent
		switch {
		case nOK && p == nf && k == ns:
			m.bench.CycleTab(1)
		case pOK && p == pf && k == ps:
			m.bench.CycleTab(-1)
		default:
			// Not a chord after all: the key is judged on its own (it may start one).
			return m.shellKey(msg)
		}
		m.syncMarks()
		return m.bench.Prefetch(), true
	}
	if (nOK && k == nf) || (pOK && k == pf) {
		m.pending = k
		return nil, true
	}
	return m.shellKeyAlone(msg)
}

func (m *Model) shellKeyAlone(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case m.keys.Is(keymap.FocusSidebar, msg):
		if m.focus == FocusBench && m.bench.ViewerFocused() {
			m.bench.FocusTable() // one hop left from the viewer is the table
			return nil, true
		}
		if !m.shell.Visible() {
			m.shell.SetOpen(true)
		}
		m.setFocus(FocusSidebar)
		m.relayout()
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.FocusBench, msg):
		if m.focus == FocusBench && m.bench.ViewerOpen() && !m.bench.ViewerFocused() {
			m.bench.FocusViewer() // one hop right from the table is the viewer, but only if it is already open
			return m.bench.Prefetch(), true
		}
		fromSidebar := m.focus == FocusSidebar
		m.setFocus(FocusBench)
		if fromSidebar {
			// Coming into the bench from the sidebar lands on its first pane: in a query tab
			// that is the editor, wherever the keyboard was when it was last in the bench.
			m.bench.FocusEditor()
		}
		return nil, true
	case m.keys.Is(keymap.GrowPane, msg), m.keys.Is(keymap.ShrinkPane, msg), m.keys.Is(keymap.ResetPane, msg):
		m.resizeFocused(m.keys.Is(keymap.GrowPane, msg), m.keys.Is(keymap.ResetPane, msg))
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.NewQuery, msg):
		return m.newQuery(), true
	case m.keys.Is(keymap.ToggleSchema, msg):
		if m.focus == FocusSidebar {
			m.setFocus(FocusBench)
		}
		return tea.Batch(m.bench.ToggleSchema(), m.bench.Prefetch()), true
	case m.keys.Is(keymap.ToggleViewer, msg):
		if m.focus == FocusSidebar {
			m.setFocus(FocusBench)
		}
		m.bench.ToggleViewer()
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.NextView, msg), m.keys.Is(keymap.PrevView, msg):
		step := 1
		if m.keys.Is(keymap.PrevView, msg) {
			step = -1
		}
		n := rail.Count()
		m.rail.Current = rail.Item((int(m.rail.Current) + step + n) % n)
		m.shell.SetOpen(true)
		m.setFocus(FocusSidebar)
		m.relayout()
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.CloseTab, msg):
		m.bench.CloseTab()
		m.syncMarks()
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.ToggleSidebar, msg):
		m.shell.Toggle()
		m.relayout()
		return m.bench.Prefetch(), true
	case m.keys.Is(keymap.NewConnection, msg):
		m.openAdd()
		return nil, true
	}
	return nil, false
}

// mouse handles what belongs to the shell: the help box, the rail, the
// divider and focus. It returns done=true when the event needs no further
// routing; otherwise the bench gets it.
func (m Model) mouse(msg tea.MouseMsg) (Model, tea.Cmd, bool) {
	if m.formOpen {
		// The form is modal: a click outside it closes it, like the help box. Inside,
		// the form handles the click itself.
		if c, ok := msg.(tea.MouseClickMsg); ok && !m.inForm(c.X, c.Y) {
			m.hideForm()
			return m, nil, true
		}
		var cmd tea.Cmd
		m.form, cmd = m.form.Update(msg)
		return m, cmd, true
	}
	if m.modal {
		if c, ok := msg.(tea.MouseClickMsg); ok && !m.inModal(c.X, c.Y) {
			m.modal = false
		}
		return m, nil, true
	}
	r := m.shell.Rects()

	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		if ev.Button != tea.MouseLeft {
			// Other buttons only matter inside the bench (a right-click on a sort arrow).
			return m, nil, !layout.In(r.Bench, ev.X, ev.Y)
		}
		switch {
		case r.SidebarVisible && layout.In(r.Divider, ev.X, ev.Y):
			now := m.now()
			if now.Sub(m.lastClick) < doubleClick {
				m.shell.ResetSidebarWidth()
				m.lastClick = time.Time{}
				m.dragging = false
				m.relayout()
				return m, m.bench.Prefetch(), true
			}
			m.lastClick = now
			m.dragging = true
			return m, nil, true
		case layout.In(r.Rail, ev.X, ev.Y):
			m.clickRail(ev.X-r.Rail.Min.X, ev.Y)
			return m, m.bench.Prefetch(), true
		case r.SidebarVisible && layout.In(r.Sidebar, ev.X, ev.Y):
			m.setFocus(FocusSidebar)
			var cmd tea.Cmd
			switch {
			case m.treeShowing():
				m.tree, cmd = m.tree.Update(ev)
			case m.connsShowing():
				m.list, cmd = m.list.Update(ev)
			}
			return m, cmd, true
		case layout.In(r.Bench, ev.X, ev.Y):
			m.setFocus(FocusBench)
			return m, nil, false // the bench handles the click itself
		}
		return m, nil, true

	case tea.MouseMotionMsg:
		if m.dragging {
			if ev.Button != tea.MouseLeft { // released outside the window
				m.dragging = false
			} else {
				m.shell.DragTo(ev.X)
				m.relayout()
				return m, m.bench.Prefetch(), true
			}
		}
		m.followPointer(ev, r)
		m.dividerHot = r.SidebarVisible && layout.In(r.Divider, ev.X, ev.Y)
		inRail := layout.In(r.Rail, ev.X, ev.Y)
		item, ok := rail.ItemAt(ev.X-r.Rail.Min.X, ev.Y)
		m.rail.SetHover(item, ok && inRail)
		m.rail.SetHoverToggle(inRail && rail.ToggleAt(ev.X-r.Rail.Min.X, ev.Y, m.h))
		if m.treeShowing() {
			m.tree, _ = m.tree.Update(ev) // hover, and a scrollbar drag that wandered off
		}
		if m.connsShowing() {
			m.list, _ = m.list.Update(ev)
		}
		return m, nil, false // the bench also wants motion (hover, scrollbar drags)

	case tea.MouseReleaseMsg:
		m.dragging = false
		if m.treeShowing() {
			m.tree, _ = m.tree.Update(ev)
		}
		return m, nil, false

	case tea.MouseWheelMsg:
		if m.treeShowing() && layout.In(r.Sidebar, ev.X, ev.Y) {
			m.tree, _ = m.tree.Update(ev)
			return m, nil, true
		}
		if m.connsShowing() && layout.In(r.Sidebar, ev.X, ev.Y) {
			m.list, _ = m.list.Update(ev)
			return m, nil, true
		}
		return m, nil, !layout.In(r.Bench, ev.X, ev.Y)
	}
	return m, nil, false
}

// clickRail switches the sidebar view, or collapses it when the active item is
// clicked again. The toggle at the bottom of the rail collapses and reopens it.
func (m *Model) clickRail(x, y int) {
	if rail.ToggleAt(x, y, m.h) {
		m.shell.Toggle()
		m.relayout()
		return
	}
	item, ok := rail.ItemAt(x, y)
	if !ok {
		return
	}
	if m.shell.Visible() && item == m.rail.Current {
		m.shell.SetOpen(false)
	} else {
		m.rail.Current = item
		m.shell.SetOpen(true)
	}
	m.relayout()
}

func (m Model) View() tea.View {
	var out string
	if m.w < minW || m.h < minH {
		out = "terminal too small"
	} else {
		out = m.compose()
		if !m.modal && !m.formOpen {
			out = m.withTooltip(out)
		}
		if m.modal {
			box, x, y := m.modalBox()
			out = overlay(out, m.w, m.h, box, x, y)
		}
		if m.formOpen {
			out = overlay(out, m.w, m.h, m.form.View(), m.formX(), m.formY())
		}
	}
	// Whatever the widgets left unpainted gets the app background, cell by cell.
	// The terminal's own background is deliberately left alone: redefining it would
	// make the window translucent in terminals with opacity (see package theme).
	out = theme.Apply(out, m.w, m.h)
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover needs motion events
	// The query editor's cursor is the terminal's own: a bar while typing, a block
	// otherwise. Nothing else on screen has a text cursor; a pop-up hides it.
	if m.focus == FocusBench && !m.modal && !m.formOpen {
		if x, y, bar, ok := m.bench.EditorCursorCell(); ok {
			shape := tea.CursorBlock
			if bar {
				shape = tea.CursorBar
			}
			v.Cursor = &tea.Cursor{Position: tea.Position{X: x, Y: y}, Color: lipgloss.Color("#FFB454"), Shape: shape}
		}
	}
	return v
}

// compose draws the panes side by side, line by line.
func (m Model) compose() string {
	r := m.shell.Rects()
	lines := make([]string, m.h)
	rl := strings.Split(m.rail.View(m.h, r.SidebarVisible), "\n")
	bl := strings.Split(m.bench.View(), "\n")

	var sl []string
	var div string
	if r.SidebarVisible {
		if m.rail.Current == rail.Tables {
			sl = strings.Split(m.tree.View(), "\n")
		} else {
			sl = strings.Split(m.list.View(), "\n")
		}
		style := divIdle
		switch {
		case m.dragging:
			style = divDrag
		case m.dividerHot:
			style = divHot
		}
		div = style.Render("│")
	}
	for y := range lines {
		line := rl[y]
		if r.SidebarVisible {
			line += sl[y] + div
		}
		lines[y] = line + bl[y]
	}
	return strings.Join(lines, "\n")
}

// inForm reports whether a screen position is inside the pop-up.
func (m Model) inForm(x, y int) bool {
	w, h := m.form.Size()
	return x >= m.formX() && x < m.formX()+w && y >= m.formY() && y < m.formY()+h
}

func (m Model) formX() int { w, _ := m.form.Size(); return max((m.w-w)/2, 0) }
func (m Model) formY() int { _, h := m.form.Size(); return max((m.h-h)/2, 0) }

// withTooltip labels the hovered rail item, or the toggle, with a small box
// beside it.
func (m Model) withTooltip(base string) string {
	if text, x, y, ok := m.bench.TabTip(); ok {
		return overlay(base, m.w, m.h, tooltips.Render(" "+text+" "), x, y)
	}
	switch item, ok := m.rail.Hover(); {
	case m.rail.HoverToggle():
		label := tooltips.Render(" " + rail.ToggleLabel(m.shell.Visible()) + " ")
		return overlay(base, m.w, m.h, label, rail.Width, rail.ToggleGlyphY(m.h))
	case ok:
		label := tooltips.Render(" " + item.Label() + " ")
		return overlay(base, m.w, m.h, label, rail.Width, rail.GlyphY(item))
	}
	return base
}

// tilde writes a path with the home directory as ~ (it is going on screen).
func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}

// resizeStep is how many cells a grow or shrink key moves a divider.
const resizeStep = 2

// resizeFocused makes the focused pane wider (grow) or narrower, or puts its width
// back (reset). It moves the divider next to the pane: the sidebar's, or the
// viewer's. From the table the viewer gives way if it is open, else the sidebar.
func (m *Model) resizeFocused(grow, reset bool) {
	d := resizeStep
	if !grow {
		d = -resizeStep
	}
	if m.focus == FocusBench && m.bench.ResizeQuery(d, reset) {
		return // a query tab: the split between its editor and its results
	}
	viewer := m.focus == FocusBench && m.bench.ViewerOpen()
	switch {
	case viewer && m.bench.ViewerFocused(): // the viewer itself: wider means wider
	case viewer:
		d = -d // the table: wider means a narrower viewer
	case m.focus == FocusBench:
		d = -d // the table with no viewer: wider means a narrower sidebar
	}
	switch {
	case viewer:
		if reset {
			m.bench.ResetViewerWidth()
		} else {
			m.bench.ResizeViewer(d)
		}
	case m.shell.Visible():
		if reset {
			m.shell.ResetSidebarWidth()
		} else {
			m.shell.SetSidebarWidth(m.shell.SidebarWidth() + d)
		}
		m.relayout()
	}
}

// closeConn releases what a connection holds (a pool, an SSH login) when it is
// replaced or removed.
func closeConn(c connection.Connection) {
	if cl, ok := c.(io.Closer); ok {
		go cl.Close() // may wait on the network; the UI must not
	}
}

// takeKeyboardForOpen gives the bench the keyboard when an object is opened from the
// keyboard (enter in the sidebar). One opened with a click leaves it where the
// pointer is: the focus follows the pointer, and the pointer is in the sidebar.
func (m *Model) takeKeyboardForOpen() {
	if !m.byMouse {
		m.setFocus(FocusBench)
	}
}

// followPointer makes the keyboard follow the mouse: the pane under the pointer is
// the focused one, and inside the bench so is the table or the JSON viewer. The rail,
// the divider, the tab bar and the footer change nothing. It leaves things alone
// while a button is held (a drag), while a pane is capturing typing (a filter box
// or a search), and while a pop-up or the help box is up.
func (m *Model) followPointer(ev tea.MouseMotionMsg, r layout.Rects) {
	if ev.Button != tea.MouseNone || m.formOpen || m.modal || m.dragging {
		return
	}
	switch {
	case r.SidebarVisible && layout.In(r.Sidebar, ev.X, ev.Y):
		if m.focus != FocusSidebar && !m.bench.EditingBox() {
			m.setFocus(FocusSidebar)
		}
	case layout.In(r.Bench, ev.X, ev.Y):
		if m.focus == FocusSidebar && m.tree.Editing() {
			return
		}
		m.setFocus(FocusBench)
		m.bench.HoverPane(ev.X, ev.Y)
	}
}

// cancelQuit takes the "press q again" question back.
func (m *Model) cancelQuit() {
	if m.quitAsked {
		m.quitAsked = false
		m.bench.SetNotice("")
	}
}

// flash puts a one-line notice in the footer until the next key or click.
func (m *Model) flash(text string) {
	m.bench.SetNotice(text)
	m.flashed = true
}

func (m *Model) clearFlash() {
	if m.flashed {
		m.flashed = false
		if !m.quitAsked {
			m.bench.SetNotice("")
		}
	}
}

// queryConn is the connection a new query tab would use: the active tab's when the
// bench has the keyboard, the one under the sidebar's cursor when the sidebar has it.
func (m Model) queryConn() (int, bool) {
	if m.focus == FocusBench {
		if c, ok := m.bench.ActiveConn(); ok {
			return c, true
		}
	}
	switch {
	case m.treeShowing():
		if c, ok := m.tree.CursorConn(); ok {
			return c, true
		}
	case m.connsShowing():
		if c, ok := m.list.CursorConn(); ok {
			return c, true
		}
	}
	return m.bench.ActiveConn()
}

// newQuery opens a query editor on a connection that has a query language. One that has
// none (a Typesense server, a file) says so instead of doing nothing.
func (m *Model) newQuery() tea.Cmd {
	i, ok := m.queryConn()
	if !ok || i < 0 || i >= len(m.conns) {
		m.flash("no query editor here: select a connection or open one of its tables first")
		return nil
	}
	c := m.conns[i]
	q, ok := c.(connection.Querier)
	if !ok {
		m.flash(c.Name() + " has no query editor")
		return nil
	}
	t := bench.NewQueryTab(i, c.Name(), q.RunQuery, m.pageSize, m.keys)
	t.SetFormatter(m.format)
	m.candDirty = true
	if l, ok := c.(connection.QueryLanguage); ok {
		t.SetLanguage(l.QueryLanguage())
	}
	m.bench.AddTab(t)
	m.setFocus(FocusBench)
	m.syncMarks()
	m.relayout()
	return tea.Batch(t.Init(), m.bench.Prefetch())
}

// isChordStart reports whether a key is the first key of a tab chord ("]" of "] b").
func (m Model) isChordStart(msg tea.KeyPressMsg) bool {
	k := msg.String()
	if f, _, ok := m.keys.Chord(keymap.NextTab); ok && k == f {
		return true
	}
	if f, _, ok := m.keys.Chord(keymap.PrevTab); ok && k == f {
		return true
	}
	return false
}

// pushCandidates gives the active query tab's connection the words its editor completes:
// the tables listed in the sidebar and the columns of that connection's open tables.
func (m *Model) pushCandidates() {
	m.candDirty = false
	i, ok := m.bench.ActiveConn()
	if !ok {
		return
	}
	var c []editor.Candidate
	for _, o := range m.tree.Objects(i) {
		if o.Label != "" {
			c = append(c, editor.Candidate{Text: o.Label, Kind: "table"})
		}
		c = append(c, editor.Candidate{Text: o.Name, Kind: "table"})
	}
	for _, name := range m.bench.ColumnNames(i) {
		c = append(c, editor.Candidate{Text: name, Kind: "column"})
	}
	m.bench.SetCandidates(i, c)
}
