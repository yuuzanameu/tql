package app

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/queries"
	"github.com/yuuzanameu/tql/internal/textedit"
	"github.com/yuuzanameu/tql/internal/theme"
)

// Saved queries: the sidebar's second view, saving a query tab, and the pop-up
// that asks for names, pools and confirmations. Each workspace's file names the
// pool it uses; nothing about it is held here, so a hand edit counts at once.

// hasSwitch reports whether the sidebar offers saved queries: only where there is
// an editor to open them in.
func (m Model) hasSwitch() bool {
	if m.atHome() || m.saved.Path == "" || m.workspaces == nil {
		return false
	}
	_, ok := m.conn.(connection.Querier)
	return ok
}

// showQueries reports whether the sidebar's view is the saved queries.
func (m Model) showQueries() bool { return m.hasSwitch() && m.wantsQueries }

func (m Model) queriesShowing() bool { return m.shell.Visible() && m.showQueries() }

// poolOf is the pool a workspace's file names, "" for none yet.
func (m Model) poolOf(s *space) (string, error) {
	cfg, err := m.workspaces.Load(s.name)
	if err != nil {
		return "", err
	}
	return cfg.Queries, nil
}

// reloadQueries reads the pool of the workbench on screen again.
func (m *Model) reloadQueries() {
	if !m.showQueries() {
		return
	}
	pool, err := m.poolOf(m.space)
	var names []string
	if err == nil && pool != "" {
		names, err = m.saved.List(pool)
	}
	m.queries.Set(pool, names, err)
}

// setView shows the tables or the saved queries in the sidebar.
func (m *Model) setView(saved bool) {
	m.wantsQueries = saved
	m.queriesFocused = false // so that it is read again
	m.setFocus(FocusSidebar)
	m.relayout()
	m.reloadQueries()
}

// goToQueries is the key for the list; in the list it goes back to the tables.
func (m *Model) goToQueries() {
	if !m.hasSwitch() {
		m.flash("saved queries are for connections with a query editor")
		return
	}
	back := m.focus == FocusSidebar && m.queriesShowing()
	if !m.shell.Visible() {
		m.shell.SetOpen(true)
	}
	m.setView(!back)
}

// openSaved shows a saved query in a tab: the one it has, or a new one.
func (m *Model) openSaved(name string) tea.Cmd {
	pool, err := m.poolOf(m.space)
	if err != nil {
		m.flash(err.Error())
		return nil
	}
	if i := m.bench.FindSaved(pool, name); i >= 0 {
		m.bench.Activate(i)
		m.takeKeyboardForOpen()
		m.syncMarks()
		return m.bench.Prefetch()
	}
	text, err := m.saved.Read(pool, name)
	if err != nil {
		m.flash(err.Error())
		m.reloadQueries()
		return nil
	}
	sidebar := m.byMouse
	cmd := m.addQueryTab(func(t *bench.Tab) {
		t.OpenText(strings.TrimRight(text, "\n"))
		t.MarkSaved(bench.Saved{Pool: pool, Name: name, Disk: text})
	})
	if sidebar {
		m.setFocus(FocusSidebar) // as when a table is clicked: the pointer is there
	}
	return cmd
}

// contents is what a query's file holds for the text in an editor.
func contents(text string) string {
	if text = strings.TrimRight(text, "\n"); text == "" {
		return ""
	}
	return text + "\n"
}

// tabOf finds a query tab, wherever it is.
func (m Model) tabOf(id int) (*bench.Tab, *workbench) {
	for _, wb := range m.everyWorkbench() {
		if t := wb.bench.QueryTab(id); t != nil {
			return t, wb
		}
	}
	return nil, nil
}

// save answers a tab's request to be saved.
func (m *Model) save(msg bench.SaveMsg) {
	t, wb := m.tabOf(msg.ID)
	if t == nil {
		return // closed meanwhile
	}
	as := t.SavedAs()
	if as.Name == "" {
		// Only the tab in front of the user is asked about.
		if !msg.Quiet && wb == m.workbench && m.bench.Tab() == t && m.prompt == nil {
			m.startSave(t)
		}
		return
	}
	text := contents(t.Text())
	disk, err := m.saved.Read(as.Pool, as.Name)
	switch {
	case errors.Is(err, fs.ErrNotExist): // deleted or renamed by hand: write it again
	case err != nil:
		t.SetStatus("not saved: " + err.Error())
		return
	case disk != as.Disk && disk != text:
		if !msg.Quiet && m.prompt == nil {
			m.prompt = &queryPrompt{stage: askOverwrite, tab: t, name: as.Name, pool: as.Pool}
		}
		return
	}
	m.write(t, as.Pool, as.Name, msg.Quiet)
}

// write puts a tab's text in its file.
func (m *Model) write(t *bench.Tab, pool, name string, quiet bool) {
	text := contents(t.Text())
	if err := m.saved.Write(pool, name, text); err != nil {
		t.SetStatus("not saved: " + err.Error())
		return
	}
	t.MarkSaved(bench.Saved{Pool: pool, Name: name, Disk: text})
	if !quiet {
		t.SetStatus("saved " + name)
	}
	m.reloadQueries()
}

// ---- the pop-up ------------------------------------------------------------------------

type promptStage int

const (
	askName promptStage = iota
	askPool
	askNewPool
	askOverwrite
	askDelete
	askRename
)

type queryPrompt struct {
	stage   promptStage
	tab     *bench.Tab // the one being saved (nil when only a pool is being chosen)
	input   textedit.Input
	name    string // the query
	pool    string
	pools   []string
	cursor  int
	problem string
}

// typing reports whether the pop-up has a box to type in.
func (p *queryPrompt) typing() bool {
	return p.stage == askName || p.stage == askNewPool || p.stage == askRename
}

func (m *Model) startSave(t *bench.Tab) {
	if strings.TrimSpace(t.Text()) == "" {
		t.SetStatus("nothing to save")
		return
	}
	if m.saved.Path == "" || m.workspaces == nil {
		t.SetStatus("there is nowhere to keep queries")
		return
	}
	m.prompt = &queryPrompt{stage: askName, tab: t}
}

// showPools asks which pool the workspace uses.
func (m *Model) showPools(p *queryPrompt) {
	pools, err := m.saved.Pools()
	if err != nil {
		p.problem = err.Error()
	}
	pools = slices.DeleteFunc(pools, func(s string) bool { return s == queries.Default })
	p.stage, p.pools = askPool, append([]string{queries.Default}, pools...)
	now, _ := m.poolOf(m.space)
	p.cursor = max(slices.Index(p.pools, now), 0)
}

// changePool is a click on the pool's name.
func (m *Model) changePool() {
	p := &queryPrompt{}
	m.prompt = p
	m.showPools(p)
}

// usePool writes the choice into the workspace's file and finishes a waiting save.
func (m *Model) usePool(pool string) {
	p := m.prompt
	if err := queries.CheckName(pool); err != nil {
		p.problem = err.Error()
		return
	}
	if err := m.workspaces.Store(m.name).SetQueries(pool); err != nil {
		p.problem = err.Error()
		return
	}
	if p.tab != nil {
		m.create(pool)
		return
	}
	m.prompt = nil
	m.reloadQueries()
}

// create saves the pop-up's tab as a new query.
func (m *Model) create(pool string) {
	p := m.prompt
	text := contents(p.tab.Text())
	name, err := m.saved.Create(pool, p.name, text)
	if err != nil {
		p.problem = err.Error()
		return
	}
	p.tab.MarkSaved(bench.Saved{Pool: pool, Name: name, Disk: text})
	p.tab.SetStatus("saved " + name)
	m.prompt = nil
	m.syncMarks()
	m.reloadQueries()
}

func (m *Model) enterPrompt() {
	p := m.prompt
	p.problem = ""
	switch p.stage {
	case askName:
		name := strings.TrimSpace(p.input.Value())
		if err := queries.CheckNew(name); err != nil {
			p.problem = err.Error()
			return
		}
		p.name = name
		pool, err := m.poolOf(m.space)
		switch {
		case err != nil:
			p.problem = err.Error()
		case pool == "":
			m.showPools(p)
		default:
			m.create(pool)
		}
	case askPool:
		if p.cursor == len(p.pools) { // "+ new pool"
			p.stage, p.input = askNewPool, textedit.Input{}
			return
		}
		m.usePool(p.pools[p.cursor])
	case askNewPool:
		pool := strings.TrimSpace(p.input.Value())
		if err := queries.CheckNew(pool); err != nil {
			p.problem = err.Error()
			return
		}
		m.usePool(pool)
	case askRename:
		m.rename()
	}
}

// confirm answers yes to the question the pop-up is asking.
func (m *Model) confirm() {
	p := m.prompt
	m.prompt = nil
	switch p.stage {
	case askOverwrite:
		m.write(p.tab, p.pool, p.name, false)
	case askDelete:
		if err := m.saved.Delete(p.pool, p.name); err != nil {
			m.flash(err.Error())
		} else {
			// A tab on it keeps its text, as an unsaved query.
			for _, wb := range m.everyWorkbench() {
				for _, t := range wb.bench.Tabs() {
					if s := t.SavedAs(); s.Pool == p.pool && s.Name == p.name {
						t.Unname()
					}
				}
			}
		}
		m.reloadQueries()
	}
}

func (m *Model) askRenameQuery(name string) {
	pool, err := m.poolOf(m.space)
	if err != nil || pool == "" {
		return
	}
	m.prompt = &queryPrompt{stage: askRename, name: name, pool: pool}
	m.prompt.input.Set(name)
}

// rename gives the pop-up's query the name typed, and the tabs on it follow.
func (m *Model) rename() {
	p := m.prompt
	got, err := m.saved.Rename(p.pool, p.name, strings.TrimSpace(p.input.Value()))
	if err != nil {
		p.problem = err.Error()
		return
	}
	for _, wb := range m.everyWorkbench() {
		for _, t := range wb.bench.Tabs() {
			if s := t.SavedAs(); s.Pool == p.pool && s.Name == p.name {
				t.Renamed(got)
			}
		}
	}
	m.prompt = nil
	m.reloadQueries()
}

// deleteQuery deletes a saved query, at once or after asking.
func (m *Model) deleteQuery(name string, now bool) {
	pool, err := m.poolOf(m.space)
	if err != nil || pool == "" {
		return
	}
	m.prompt = &queryPrompt{stage: askDelete, name: name, pool: pool}
	if now {
		m.confirm()
	}
}

func (m *Model) promptKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.prompt
	k := msg.String()
	switch {
	case k == "esc":
		m.prompt = nil
	case p.stage == askOverwrite || p.stage == askDelete:
		switch {
		case k == "n" || m.keys.Is(keymap.Quit, msg):
			m.prompt = nil
		case k == "y":
			m.confirm()
		}
	case k == "enter":
		m.enterPrompt()
	case p.stage == askPool:
		switch {
		case k == "up" || k == "k":
			p.cursor = max(p.cursor-1, 0)
		case k == "down" || k == "j":
			p.cursor = min(p.cursor+1, len(p.pools))
		case m.keys.Is(keymap.Quit, msg):
			m.prompt = nil
		}
	default:
		p.problem = ""
		switch p.input.Key(msg) {
		case textedit.Cancel:
			m.prompt = nil
		}
	}
	return nil
}

func (m *Model) promptPaste(text string) {
	if p := m.prompt; p.typing() {
		p.input.Insert(text)
	}
}

const (
	promptW    = 44
	poolRows   = 8
	overButton = "  Overwrite  "
)

// firstPool is the first pool row shown, so that the cursor's is among them.
func (p *queryPrompt) firstPool() int { return max(p.cursor-poolRows+1, 0) }

func (p *queryPrompt) yes() string {
	if p.stage == askDelete {
		return deleteButton
	}
	return overButton
}

func (m *Model) promptMouse(msg tea.MouseMsg) tea.Cmd {
	p := m.prompt
	box, x, y := m.promptBox()
	ev, ok := msg.(tea.MouseClickMsg)
	if !ok || ev.Button != tea.MouseLeft {
		return nil
	}
	if ev.X < x || ev.X >= x+lipgloss.Width(box) || ev.Y < y || ev.Y >= y+lipgloss.Height(box) {
		m.prompt = nil
		return nil
	}
	switch p.stage {
	case askPool:
		// Rows start under the border, the title and a blank line.
		if i := ev.Y - y - 3 + p.firstPool(); ev.Y >= y+3 && i <= len(p.pools) && ev.Y-y-3 < poolRows {
			p.cursor = i
			m.enterPrompt()
		}
	case askOverwrite, askDelete:
		// The buttons are on the last line inside the border.
		switch at := ev.X - x - 2; {
		case ev.Y != y+lipgloss.Height(box)-2 || at < 0:
		case at < len(p.yes()):
			m.confirm()
		case at >= len(p.yes())+buttonGap && at < len(p.yes())+buttonGap+len(cancelButton):
			m.prompt = nil
		}
	}
	return nil
}

func (m Model) promptBox() (box string, x, y int) {
	p := m.prompt
	w := min(promptW, max(m.w-4, 28))
	plain := lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFD479"))
	line := func(s string, st lipgloss.Style) string {
		s = ansi.Truncate(s, w, "…")
		return st.Render(s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
	}
	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("#E5786D"))
	var lines []string
	foot := "enter saves · esc"
	switch p.stage {
	case askName, askNewPool, askRename:
		head := "Save query"
		switch p.stage {
		case askNewPool:
			head = "New pool"
		case askRename:
			head, foot = "Rename query", "enter renames · esc"
		}
		lines = []string{line(head, title), "", line("name: "+p.input.Render(), plain)}
	case askPool:
		lines = []string{line("Which pool for this workspace?", title), ""}
		rows := append(append([]string(nil), p.pools...), "+ new pool")
		for i := p.firstPool(); i < len(rows) && i < p.firstPool()+poolRows; i++ {
			st := plain
			if i == p.cursor {
				st = st.Background(lipgloss.Color(theme.HexHighlight))
			}
			lines = append(lines, line("  "+rows[i], st))
		}
		foot = "enter chooses · esc"
	case askOverwrite, askDelete:
		head, body := "Overwrite “"+p.name+"”?", "The file has changed since this tab read it. Overwriting loses that change."
		if p.stage == askDelete {
			head, body = "Delete “"+p.name+"”?", "Its file is deleted from the pool “"+p.pool+"”. This cannot be undone."
		}
		button := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#002B36"))
		lines = []string{line(head, title.Foreground(lipgloss.Color("#E5786D"))), ""}
		lines = append(lines, strings.Split(plain.Width(w).Render(body), "\n")...)
		lines = append(lines, "", button.Background(lipgloss.Color("#E5786D")).Render(p.yes())+strings.Repeat(" ", buttonGap)+
			button.Background(lipgloss.Color("#93A1A1")).Render(cancelButton))
		return m.frame(lines)
	}
	if p.problem != "" {
		lines = append(lines, "", line(p.problem, warn))
	}
	lines = append(lines, "", line(foot, dim))
	return m.frame(lines)
}
