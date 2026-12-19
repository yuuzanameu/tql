// Package app is the shell: it arranges the rail, the sidebar and the bench,
// decides who has focus, routes keys and mouse events, and owns the help box.
package app

import (
	"context"
	"image"
	"io"
	"os"

	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/connform"
	"github.com/yuuzanameu/tql/internal/connlist"
	"github.com/yuuzanameu/tql/internal/editor"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/layout"
	"github.com/yuuzanameu/tql/internal/queries"
	"github.com/yuuzanameu/tql/internal/querylist"
	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/sidebar"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
	"github.com/yuuzanameu/tql/internal/theme"
	"github.com/yuuzanameu/tql/internal/viewer"
	"github.com/yuuzanameu/tql/internal/workspace"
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

// Model is the whole application. The embedded space is the workspace on screen,
// and the embedded workbench the one of its workbenches that is shown: an open
// connection's, or home.
type Model struct {
	*space
	*workbench
	spaces      []*space // the default one first
	workspaces  Workspaces
	onWorkspace func(string)
	switcher    *switcher // the list of workspaces, while it is up

	shell          layout.Shell
	rail           rail.Model
	list           connlist.Model // home's sidebar: the saved connections
	form           connform.Model // the add/edit pop-up, while formOpen
	draft          connform.Model // the add form as it was left, kept for the session
	hasDraft       bool
	formOpen       bool
	databases      *databasePicker  // the list of a server's databases, while it is up
	heldKey        *tea.KeyPressMsg // the chord's first key, to type if no chord follows (Insert mode)
	pending        string           // the first key of a two-key chord (next_tab, prev_tab), waiting for the second
	keys           keymap.Map       // what each key does
	modal          bool             // the keys & mouse help box is open
	w, h           int
	sideHover      int // which of the sidebar's fixed lines the pointer is on
	saved          queries.Dir
	prompt         *queryPrompt
	queriesFocused bool

	pageSize  int
	candDirty bool     // the tables and columns the editor completes may have changed
	format    []string // the query editor's formatter command
	openFirst bool     // a file given at the start shows its table at once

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
	// Connections: the saved ones are listed at home; each file (and the generated
	// rows) gets a workbench of its own from the start.
	Connections []connection.Connection
	// PageSize is the rows per page for paginated sources (0: the default).
	PageSize int
	// OpenFirst opens a file's table as soon as it has loaded, so `tql file` shows
	// the file at once instead of waiting for a click.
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
	// Colour ("#rrggbb") and Protected are the default workspace's.
	Colour    string
	Protected bool
	// Remember, if set, is told the name of the workspace on screen, for next time.
	Remember func(workspace string)
	// Notice is said once at the start, until the first key or click.
	Notice string
	// Workspaces, if set, holds the other workspaces.
	Workspaces Workspaces
	// Queries is where saved queries are kept (the zero value: nowhere).
	Queries queries.Dir
	// Workspace is the one to start in (default: the default one). Files given to
	// open are opened there.
	Workspace string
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
		keys:       km,
		shell:      layout.New(layout.DefaultConfig()),
		rail:       rail.New(),
		list:       connlist.New(),
		now:        time.Now,
		pageSize:   o.PageSize,
		format:     o.Format,
		openFirst:  o.OpenFirst,
		workspaces: o.Workspaces,
	}
	def := m.newSpace(workspace.Default)
	def.loaded, def.conns, def.colour, def.protected = true, o.Connections, o.Colour, o.Protected
	def.store, def.storeNote = o.Store, tilde(o.StorePath)
	if o.Tab != nil {
		def.home.bench = bench.New(o.Tab)
		o.Tab.SetKeymap(km)
	}
	m.spaces = []*space{def}
	m.space, m.workbench = def, def.home
	m.list.SetKeymap(km)

	problem := m.rescan()
	if o.Workspace != "" && o.Workspace != workspace.Default {
		for _, s := range m.spaces[1:] {
			if s.name != o.Workspace {
				continue
			}
			if problem = m.load(s); problem == nil {
				m.space, m.workbench = s, s.home
			}
		}
	}
	// Not if the one asked for could not be read: it is still the one to come back to.
	m.onWorkspace = o.Remember
	m.saved = o.Queries
	if problem == nil {
		m.remember()
	}
	// Files (among the default's connections) are opened in the workspace started in.
	var files []connection.Connection
	def.conns = nil
	for _, c := range o.Connections {
		if connection.OneOff(c) {
			files = append(files, c)
		} else {
			def.conns = append(def.conns, c)
		}
	}
	for _, c := range files {
		m.conns = append(m.conns, c)
		wb := m.newWorkbench(c)
		wb.opened = !o.OpenFirst
		m.benches = append(m.benches, wb)
	}
	if len(m.benches) > 0 {
		m.cur, m.workbench = 0, m.benches[0]
	}
	m.syncRail()
	switch {
	case problem != nil:
		m.flash(problem.Error())
	case o.Notice != "":
		m.flash(o.Notice)
	}
	return m
}

// syncList gives home the saved connections. Files (and the generated rows) are
// not among them: a file is something opened for a look, it has a workbench while
// it is open and there is nothing about it to edit or to keep.
func (m *Model) syncList() {
	var items []connlist.Item
	for i, c := range m.conns {
		if !connection.OneOff(c) {
			items = append(items, connlist.Item{Index: i, Name: c.Name(), Kind: c.Kind(), Open: m.benchOf(c) >= 0})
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

// Init lists the files that were given and starts loading anything already open.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spaces[0].home.bench.Init()}
	for _, wb := range m.benches {
		cmds = append(cmds, wb.bench.Init(), wb.tree.Init())
	}
	return tea.Batch(cmds...)
}

// relayout recomputes every pane's rectangle. It runs after anything that can
// change them: a resize, collapsing the sidebar, dragging the divider.
func (m *Model) relayout() {
	m.shell.Resize(m.w, m.h)
	r := m.shell.Rects()
	m.bench.SetRect(r.Bench)
	inner := m.innerSidebar(r.Sidebar) // empty when the sidebar is hidden
	m.tree.SetRect(inner)
	m.queries.SetRect(inner)
	m.list.SetRect(inner)
	m.placeForm()
	if !r.SidebarVisible {
		m.focus = FocusBench // a hidden sidebar cannot hold the focus
		m.dragging, m.dividerHot = false, false
	}
	m.syncRail()
	m.syncFocus()
}

func (m *Model) setFocus(f Focus) {
	m.focus = f
	m.syncFocus()
}

// syncFocus tells the panes whether they hold the keyboard. Home's sidebar is the
// list of connections, a workbench's is its tree.
func (m *Model) syncFocus() {
	m.bench.SetFocused(m.focus == FocusBench)
	m.tree.SetFocused(m.focus == FocusSidebar && !m.atHome() && !m.showQueries())
	// Coming to the list reads the folder again: files may have changed by hand.
	focused := m.focus == FocusSidebar && m.showQueries()
	if focused && !m.queriesFocused {
		m.reloadQueries()
	}
	m.queriesFocused = focused
	m.queries.SetFocused(focused)
	m.list.SetFocused(m.focus == FocusSidebar && m.atHome())
}

// connsShowing reports whether the sidebar shows home's list of connections.
func (m Model) connsShowing() bool { return m.shell.Visible() && m.atHome() }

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
	m.follow()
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
		// Adding or changing one is the user's own act, so its workbench opens at once
		// (checking what was typed). Whatever the old settings had open goes.
		i, at := msg.Index, -1
		if i < 0 || i >= len(m.conns) {
			i = len(m.conns)
			m.conns = append(m.conns, msg.Conn)
		} else {
			if at = m.benchOf(m.conns[i]); at >= 0 {
				m.dropWorkbench(at)
			} else {
				closeConn(m.conns[i])
			}
			m.conns[i] = msg.Conn
		}
		cmd = m.openWorkbench(i, at)
		m.shell.SetOpen(true)
	case connform.RemoveMsg:
		if msg.Index >= 0 && msg.Index < len(m.conns) {
			if at := m.benchOf(m.conns[msg.Index]); at >= 0 {
				m.dropWorkbench(at)
			} else {
				closeConn(m.conns[msg.Index])
			}
			m.conns = append(m.conns[:msg.Index:msg.Index], m.conns[msg.Index+1:]...)
		}
	}
	m.relayout()
	return tea.Batch(cmd, m.bench.Prefetch())
}

// treeShowing reports whether the sidebar shows a workbench's tree.
func (m Model) treeShowing() bool { return m.shell.Visible() && !m.atHome() && !m.showQueries() }

// openedMsg is the result of opening an object.
type openedMsg struct {
	uid int // which workbench asked; the answer is dropped if it has gone
	obj connection.Object
	src source.Source
	err error
}

// openCmd opens one of a workbench's objects off the UI thread.
func openCmd(wb *workbench, o connection.Object) tea.Cmd {
	c, uid := wb.conn, wb.tree.UID(0)
	return func() tea.Msg {
		src, err := c.Open(context.Background(), o)
		return openedMsg{uid: uid, obj: o, src: src, err: err}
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
	key := bench.Key{Object: msg.obj.Name}
	m.opened = true
	m.takeKeyboardForOpen()
	if i := m.bench.Find(key); i >= 0 {
		m.bench.Activate(i)
		m.syncMarks()
		return m.bench.Prefetch()
	}
	tab := bench.NewTab(connection.Title(m.conn, msg.obj), msg.src, m.pageSize)
	tab.SetKeymap(m.keys)
	tab.SetOrigin(m.conn.Name())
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
		wb := m.benchByUID(msg.UID)
		if wb == nil {
			return m, nil // for a workbench that has been closed meanwhile
		}
		msg.Conn = 0
		wb.tree, _ = wb.tree.Update(msg)
		// `tql file` should show the file, not wait for a click. A saved connection
		// never opens anything by itself.
		if !wb.opened && connection.OneOff(wb.conn) && msg.Err == nil && len(msg.Objects) > 0 {
			wb.opened = true
			return m, openCmd(wb, msg.Objects[0])
		}
		return m, nil

	case sidebar.OpenMsg:
		if m.conn == nil {
			return m, nil
		}
		m.opened = true // the user chose; no auto-open after this
		if i := m.bench.Find(bench.Key{Object: msg.Object.Name}); i >= 0 {
			m.bench.Activate(i) // already mounted: just go to its tab
			m.syncMarks()
			m.takeKeyboardForOpen()
			return m, m.bench.Prefetch()
		}
		return m, openCmd(m.workbench, msg.Object)

	case connlist.OpenMsg:
		return m, m.openWorkbench(msg.Index, -1)

	case bench.SaveMsg:
		m.save(msg)
		return m, nil

	case querylist.OpenMsg:
		return m, m.openSaved(msg.Name)

	case querylist.RenameMsg:
		m.askRenameQuery(msg.Name)
		return m, nil

	case querylist.DeleteMsg:
		m.deleteQuery(msg.Name, msg.Now)
		return m, nil

	case querylist.PoolMsg:
		m.changePool()
		return m, nil

	case databasesMsg:
		m.gotDatabases(msg)
		return m, nil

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
		wb := m.benchByUID(msg.uid)
		if wb == nil {
			return m, nil // closed while the object was opening
		}
		if msg.err != nil {
			wb.tree.Fail(0, msg.err)
			return m, nil
		}
		var cmd tea.Cmd
		m.within(wb, func() { cmd = m.show(msg) })
		return m, cmd

	case tea.KeyPressMsg:
		// ctrl+z does not suspend (and ctrl+c, now escape, does not quit): only q
		// leaves, so a habit never loses the session.
		if msg.String() == "ctrl+z" {
			return m, nil
		}
		if m.prompt != nil {
			return m, m.promptKey(msg)
		}
		if m.switcher != nil {
			return m, m.switcherKey(msg)
		}
		if m.databases != nil {
			return m, m.databaseKey(msg)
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
		if m.focus == FocusSidebar && m.queriesShowing() && m.queries.Editing() {
			var cmd tea.Cmd
			m.queries, cmd = m.queries.Update(msg)
			return m, cmd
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
			if m.queriesShowing() {
				var cmd tea.Cmd
				m.queries, cmd = m.queries.Update(msg)
				return m, cmd
			}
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
		if m.prompt != nil {
			m.promptPaste(msg.Content)
			return m, nil
		}
		if m.switcher != nil || m.databases != nil {
			return m, nil
		}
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
		if m.focus == FocusSidebar && m.queriesShowing() {
			m.queries = m.queries.Paste(msg.Content)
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
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg, table.SortMsg, table.YankMsg, viewer.BlurMsg, viewer.CloseMsg, viewer.YankMsg:
		m.bench, cmd = m.bench.Update(msg) // input is for the workbench on screen
	default:
		// Anything else (a page of rows, a query's answer) may be for a workbench in
		// the background: each tab takes only what is its own.
		var cmds []tea.Cmd
		for _, wb := range m.everyWorkbench() {
			var c tea.Cmd
			wb.bench, c = wb.bench.Update(msg)
			cmds = append(cmds, c)
		}
		cmd = tea.Batch(cmds...)
	}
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

// scrollsWith reports a key that scrolls half a page where the keyboard is, which
// the database list leaves alone: in the JSON viewer, and in the query editor
// outside Insert mode.
func (m Model) scrollsWith(msg tea.KeyPressMsg) bool {
	switch {
	case m.focus != FocusBench:
		return false
	case m.bench.ViewerFocused():
		return m.keys.Is(keymap.ViewerPageDown, msg) || m.keys.Is(keymap.ViewerPageUp, msg)
	case m.bench.EditorFocused() && !m.bench.EditorInsert():
		k := msg.String()
		return k == "ctrl+d" || k == "ctrl+u"
	}
	return false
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
	case m.keys.Is(keymap.Home, msg):
		cmd := m.switchTo(rail.Home)
		m.shell.SetOpen(true)
		m.setFocus(FocusSidebar)
		m.relayout()
		return cmd, true
	case m.keys.Is(keymap.NextWorkbench, msg):
		return m.cycleWorkbench(1), true
	case m.keys.Is(keymap.PrevWorkbench, msg):
		return m.cycleWorkbench(-1), true
	case m.keys.Index(keymap.JumpWorkbench, msg) >= 0:
		if i := m.keys.Index(keymap.JumpWorkbench, msg); i < len(m.benches) {
			return m.switchTo(i), true
		}
		return nil, true
	case m.keys.Is(keymap.CloseWorkbench, msg):
		return m.closeWorkbench(m.cur), true
	case m.keys.Is(keymap.Workspaces, msg):
		return m.openSwitcher(), true
	case m.keys.Is(keymap.Queries, msg):
		m.goToQueries()
		return nil, true
	case m.keys.Is(keymap.Databases, msg) && !m.scrollsWith(msg):
		return m.openDatabases(), true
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
	if m.prompt != nil {
		return m, m.promptMouse(msg), true
	}
	if m.switcher != nil {
		return m, m.switcherMouse(msg), true
	}
	if m.databases != nil {
		return m, m.databaseMouse(msg), true
	}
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
		if ev.Button == tea.MouseMiddle && layout.In(r.Rail, ev.X, ev.Y) {
			// As on a tab, the middle button closes a workbench.
			if i, ok := m.rail.ItemAt(ev.X-r.Rail.Min.X, ev.Y); ok && i >= 0 {
				return m, m.closeWorkbench(i), true
			}
			return m, nil, true
		}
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
			cmd := m.clickRail(ev.X-r.Rail.Min.X, ev.Y)
			return m, tea.Batch(cmd, m.bench.Prefetch()), true
		case m.sideAt(ev.X, ev.Y) == sideDatabase:
			return m, m.openDatabases(), true
		case m.sideAt(ev.X, ev.Y) == sideWorkspace:
			return m, m.openSwitcher(), true
		case m.sideAt(ev.X, ev.Y) == sideTables:
			m.setView(false)
			return m, nil, true
		case m.sideAt(ev.X, ev.Y) == sideQueries:
			m.setView(true)
			return m, nil, true
		case r.SidebarVisible && layout.In(r.Sidebar, ev.X, ev.Y):
			m.setFocus(FocusSidebar)
			var cmd tea.Cmd
			switch {
			case m.queriesShowing():
				m.queries, cmd = m.queries.Update(ev)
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
		m.sideHover = m.sideAt(ev.X, ev.Y)
		m.dividerHot = r.SidebarVisible && layout.In(r.Divider, ev.X, ev.Y)
		inRail := layout.In(r.Rail, ev.X, ev.Y)
		item, ok := m.rail.ItemAt(ev.X-r.Rail.Min.X, ev.Y)
		m.rail.SetHover(item, ok && inRail)
		m.rail.SetHoverToggle(inRail && rail.ToggleAt(ev.X-r.Rail.Min.X, ev.Y, m.h))
		if m.treeShowing() {
			m.tree, _ = m.tree.Update(ev) // hover, and a scrollbar drag that wandered off
		}
		if m.queriesShowing() {
			m.queries, _ = m.queries.Update(ev)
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
		if layout.In(r.Rail, ev.X, ev.Y) {
			switch ev.Button {
			case tea.MouseWheelUp:
				m.rail.Scroll(-1)
			case tea.MouseWheelDown:
				m.rail.Scroll(1)
			}
			return m, nil, true
		}
		if m.queriesShowing() && layout.In(r.Sidebar, ev.X, ev.Y) {
			m.queries, _ = m.queries.Update(ev)
			return m, nil, true
		}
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

// clickRail goes home or to a workbench, or collapses the sidebar when the one
// already shown is clicked again. The toggle at the bottom collapses and reopens it.
func (m *Model) clickRail(x, y int) tea.Cmd {
	if rail.ToggleAt(x, y, m.h) {
		m.shell.Toggle()
		m.relayout()
		return nil
	}
	item, ok := m.rail.ItemAt(x, y)
	if !ok {
		return nil
	}
	var cmd tea.Cmd
	if m.shell.Visible() && item == m.cur {
		m.shell.SetOpen(false)
	} else {
		cmd = m.switchTo(item)
		m.shell.SetOpen(true)
	}
	m.relayout()
	return cmd
}

func (m Model) View() tea.View {
	var out string
	if m.w < minW || m.h < minH {
		out = "terminal too small"
	} else {
		out = m.compose()
		if !m.modal && !m.formOpen && m.databases == nil && m.switcher == nil && m.prompt == nil {
			out = m.withTooltip(out)
		}
		if m.switcher != nil {
			box, x, y := m.switcherBox()
			out = overlay(out, m.w, m.h, box, x, y)
		}
		if m.prompt != nil {
			box, x, y := m.promptBox()
			out = overlay(out, m.w, m.h, box, x, y)
		}
		if m.databases != nil {
			box, x, y := m.databaseBox()
			out = overlay(out, m.w, m.h, box, x, y)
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
	out, caret, typing := theme.Apply(out, m.w, m.h)
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover needs motion events
	// The text cursor is the terminal's own. In a one-line box it is a bar where the
	// box marked it; in the query editor a bar while typing and a block otherwise,
	// hidden under a pop-up.
	switch { // a box left behind a pop-up does not get to show its cursor
	case m.prompt != nil:
		typing = typing && m.prompt.typing()
	case m.modal || m.databases != nil || m.switcher != nil && !m.switcher.naming:
		typing = false
	case m.formOpen:
		w, h := m.form.Size()
		typing = typing && caret.In(image.Rect(m.formX(), m.formY(), m.formX()+w, m.formY()+h))
	}
	if typing {
		v.Cursor = &tea.Cursor{Position: tea.Position{X: caret.X, Y: caret.Y}, Color: lipgloss.Color("#FFB454"), Shape: tea.CursorBar}
	}
	if m.focus == FocusBench && !m.modal && !m.formOpen && m.databases == nil && m.switcher == nil && m.prompt == nil {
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
		if m.atHome() {
			sl = strings.Split(m.list.View(), "\n")
		} else if m.showQueries() {
			sl = strings.Split(m.queries.View(), "\n")
		} else {
			sl = strings.Split(m.tree.View(), "\n")
		}
		sl = m.sidebarLines(r.Sidebar, sl)
		style := divIdle
		if m.colour != "" {
			style = style.Foreground(lipgloss.Color(m.colour))
		}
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
	case ok && m.rail.GlyphY(item) >= 0:
		label := tooltips.Render(" " + m.rail.Label(item) + " ")
		return overlay(base, m.w, m.h, label, rail.Width, m.rail.GlyphY(item))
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
	if ev.Button != tea.MouseNone || m.formOpen || m.modal || m.databases != nil || m.switcher != nil || m.prompt != nil || m.dragging {
		return
	}
	switch {
	case r.SidebarVisible && layout.In(r.Sidebar, ev.X, ev.Y):
		if m.focus != FocusSidebar && !m.bench.EditingBox() {
			m.setFocus(FocusSidebar)
		}
	case layout.In(r.Bench, ev.X, ev.Y):
		if m.focus == FocusSidebar && (m.tree.Editing() || m.queries.Editing()) {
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

// newQuery opens a query editor on the workbench's connection; from home, on the
// connection under the cursor, opening its workbench first. A connection with no
// query language (a Typesense server, a file) says so instead of doing nothing.
func (m *Model) newQuery() tea.Cmd {
	var open tea.Cmd
	if m.atHome() {
		i, ok := m.list.CursorConn()
		if !ok || i < 0 || i >= len(m.conns) {
			m.flash("no query editor here: add or select a connection first")
			return nil
		}
		if _, ok := m.conns[i].(connection.Querier); !ok {
			m.flash(m.conns[i].Name() + " has no query editor")
			return nil
		}
		open = m.openWorkbench(i, -1)
	}
	cmd := m.addQueryTab(nil)
	if cmd == nil {
		return nil
	}
	return tea.Batch(open, cmd)
}

// addQueryTab opens a query tab on the workbench's connection and gives it the
// keyboard. prepare, if set, fills it in first. nil: the connection has no editor.
func (m *Model) addQueryTab(prepare func(*bench.Tab)) tea.Cmd {
	c := m.conn
	q, ok := c.(connection.Querier)
	if !ok {
		m.flash(c.Name() + " has no query editor")
		return nil
	}
	t := bench.NewQueryTab(0, c.Name(), q.RunQuery, m.pageSize, m.keys)
	t.SetFormatter(m.format)
	t.SetProtected(m.protected)
	m.candDirty = true
	if l, ok := c.(connection.QueryLanguage); ok {
		t.SetLanguage(l.QueryLanguage())
	}
	if prepare != nil {
		prepare(t)
	}
	m.bench.AddTab(t)
	m.opened = true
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
