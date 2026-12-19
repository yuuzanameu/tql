package app

import (
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/config"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/querylist"
	"github.com/yuuzanameu/tql/internal/rail"
	"github.com/yuuzanameu/tql/internal/sidebar"
	"github.com/yuuzanameu/tql/internal/theme"
	"github.com/yuuzanameu/tql/internal/workspace"
)

// space is one workspace while the program runs: its saved connections and the
// workbenches open in it. Only one is on screen; the others keep everything and
// cannot be reached by any key until switched to.
type space struct {
	name      string
	info      os.FileInfo // its folder, to know it again after a rename; nil for default
	loaded    bool
	colour    string // "#rrggbb" or ""
	protected bool   // ask before a destructive query
	conns     []connection.Connection
	home      *workbench
	benches   []*workbench // the open workbenches, in the order of the rail
	cur       int          // the one shown when this workspace is, or rail.Home
	store     ConnectionStore
	storeNote string // where saved connections are kept, as the pop-up says it
}

// Workspaces is where the workspaces are kept.
type Workspaces interface {
	List() ([]workspace.Entry, error)
	Load(name string) (config.Config, error)
	Store(name string) config.Store
	Create(name string) error
	Delete(name string) error
}

func (m *Model) newSpace(name string) *space {
	home := &workbench{tree: sidebar.New(nil), queries: querylist.New(), bench: bench.New(nil), focus: FocusSidebar, opened: true}
	home.tree.SetKeymap(m.keys)
	home.bench.SetHint("Nothing open. Pick a connection in the sidebar.")
	return &space{name: name, home: home, cur: rail.Home}
}

// shown is the workbench this workspace has on screen.
func (s *space) shown() *workbench {
	if s.cur >= 0 && s.cur < len(s.benches) {
		return s.benches[s.cur]
	}
	return s.home
}

// Workspace and WorkspaceNames report the workspace on screen and all there are
// (tests, mostly).
func (m Model) Workspace() string { return m.name }
func (m Model) WorkspaceNames() []string {
	out := make([]string, len(m.spaces))
	for i, s := range m.spaces {
		out[i] = s.name
	}
	return out
}

// rescan looks at the folders again: new ones appear, deleted ones go (unless
// something is open in them) and a renamed one keeps what it has open.
func (m *Model) rescan() error {
	if m.workspaces == nil {
		return nil
	}
	entries, err := m.workspaces.List()
	if err != nil {
		return err
	}
	old := m.spaces[1:]
	taken := map[*space]bool{}
	next := []*space{m.spaces[0]}
	for _, e := range entries {
		var found *space
		for _, s := range old { // the same folder, or failing that the same name
			if !taken[s] && os.SameFile(s.info, e.Info) {
				found = s
				break
			}
		}
		if found == nil {
			for _, s := range old {
				if !taken[s] && s.name == e.Name {
					found = s
					break
				}
			}
		}
		if found == nil {
			found = m.newSpace(e.Name)
		}
		taken[found] = true
		found.name, found.info = e.Name, e.Info
		next = append(next, found)
	}
	for _, s := range old {
		if !taken[s] && (len(s.benches) > 0 || s == m.space) {
			next = append(next, s)
		}
	}
	m.spaces = next
	return nil
}

// load reads a workspace's file. With nothing open in it the connections are read
// afresh, so edits made by hand are picked up; with workbenches open they are left
// as they are and only its colour and protection are taken.
func (m *Model) load(s *space) error {
	if m.workspaces == nil || s.info == nil && s.name != workspace.Default {
		return nil
	}
	cfg, err := m.workspaces.Load(s.name)
	if err != nil {
		return err
	}
	colour, err := cfg.Tint()
	if err != nil {
		return err
	}
	store := m.workspaces.Store(s.name)
	s.colour, s.protected = colour, cfg.Protected
	s.store, s.storeNote = store, tilde(store.Path)
	var files []connection.Connection
	serverOpen := false
	for _, wb := range s.benches {
		if connection.OneOff(wb.root()) {
			files = append(files, wb.root())
		} else {
			serverOpen = true
		}
	}
	if !s.loaded || !serverOpen {
		s.conns = append(cfg.Connections(os.Getenv), files...)
		s.loaded = true
	}
	for _, wb := range s.benches {
		for _, x := range wb.members() {
			x.bench.SetProtected(s.protected)
		}
	}
	return nil
}

// follow finds this workspace's folder again before something is written to it,
// in case it was renamed by hand.
func (m *Model) follow() {
	if m.workspaces == nil || m.info == nil || m.rescan() != nil {
		return
	}
	store := m.workspaces.Store(m.name)
	m.store, m.storeNote = store, tilde(store.Path)
}

// switchSpace puts another workspace on screen, leaving this one as it is.
func (m *Model) switchSpace(s *space) tea.Cmd {
	if err := m.load(s); err != nil {
		m.flash(err.Error())
		return nil
	}
	return m.enter(s)
}

// enter shows a workspace that has been read.
func (m *Model) enter(s *space) tea.Cmd {
	m.cancelQuit()
	m.clearFlash()
	m.pending, m.heldKey = "", nil
	m.databases = nil
	m.bench.SetFocused(false)
	m.tree.SetFocused(false)
	m.list.SetFocused(false)
	m.queries.SetFocused(false)
	m.queriesFocused, m.prompt = false, nil
	m.space, m.workbench = s, s.shown()
	m.remember()
	m.candDirty = true
	m.relayout()
	return m.bench.Prefetch()
}

// remember passes on which workspace is on screen.
func (m Model) remember() {
	if m.onWorkspace != nil {
		m.onWorkspace(m.name)
	}
}

// spaceOf is the workspace a workbench is in.
func (m Model) spaceOf(wb *workbench) *space {
	for _, s := range m.spaces {
		if s.home == wb {
			return s
		}
		for _, slot := range s.benches {
			for _, x := range slot.members() {
				if x == wb {
					return s
				}
			}
		}
	}
	return m.space
}

// everyWorkbench is every workbench of every workspace, home included.
func (m Model) everyWorkbench() []*workbench {
	var out []*workbench
	for _, s := range m.spaces {
		out = append(out, s.home)
		for _, wb := range s.benches {
			out = append(out, wb.members()...)
		}
	}
	return out
}

// ---- the switcher -----------------------------------------------------------

const (
	switcherW    = 36
	switcherRows = 12
)

type switcher struct {
	cursor, offset int
	naming         bool // typing the name of a new one
	name           string
	problem        string
	doomed         *space // the one the user is being asked about deleting
	doomedConns    int
}

// openSwitcher shows the workspaces, read from disk anew.
func (m *Model) openSwitcher() tea.Cmd {
	if m.workspaces == nil {
		m.flash("workspaces are not available")
		return nil
	}
	p := &switcher{}
	if err := m.rescan(); err != nil {
		p.problem = err.Error()
	} else if err := m.load(m.space); err != nil {
		p.problem = err.Error()
	}
	m.remember()
	for i, s := range m.spaces {
		if s == m.space {
			p.move(i, len(m.spaces)+1)
		}
	}
	m.switcher = p
	m.relayout() // a rename or a first workspace may change the rail
	return nil
}

// move goes to row i of n: the workspaces, then "new workspace".
func (p *switcher) move(i, n int) {
	p.cursor = min(max(i, 0), n-1)
	p.offset = min(max(p.offset, p.cursor-switcherRows+1), p.cursor)
}

// pick switches to row i, or starts naming a new workspace.
func (m *Model) pick(i int) tea.Cmd {
	p := m.switcher
	if i == len(m.spaces) {
		p.naming, p.problem = true, ""
		return nil
	}
	if i < 0 || i >= len(m.spaces) {
		return nil
	}
	s := m.spaces[i]
	if err := m.load(s); err != nil {
		// Stay: the file needs fixing. Its path is named short, to fit the box.
		p.problem = strings.ReplaceAll(err.Error(), m.workspaces.Store(s.name).Path, s.name+"/"+workspace.File)
		return nil
	}
	m.switcher = nil
	if s == m.space {
		return nil
	}
	return m.switchSpace(s)
}

func (m *Model) createWorkspace() tea.Cmd {
	p := m.switcher
	name := p.name
	if err := m.workspaces.Create(name); err != nil {
		p.problem = err.Error()
		return nil
	}
	if err := m.rescan(); err != nil {
		p.problem = err.Error()
		return nil
	}
	for i, s := range m.spaces {
		if s.name == name {
			cmd := m.pick(i)
			m.shell.SetOpen(true)
			m.relayout()
			return cmd
		}
	}
	return nil
}

// askDelete puts the question before a workspace is deleted.
func (m *Model) askDelete(i int) {
	p := m.switcher
	if i <= 0 || i >= len(m.spaces) {
		return // not the default, and not "new workspace"
	}
	s := m.spaces[i]
	p.doomed, p.problem = s, ""
	p.doomedConns = len(s.conns)
	if cfg, err := m.workspaces.Load(s.name); err == nil {
		p.doomedConns = len(cfg.Entries)
	}
}

// deleteWorkspace removes the folder for good, closing what was open from it.
func (m *Model) deleteWorkspace() tea.Cmd {
	p := m.switcher
	s := p.doomed
	p.doomed = nil
	if err := m.workspaces.Delete(s.name); err != nil {
		p.problem = err.Error()
		return nil
	}
	var cmd tea.Cmd
	if s == m.space {
		def := m.spaces[0]
		_ = m.load(def) // if its file is broken it is shown as it was last read
		cmd = m.enter(def)
		m.switcher = p
	}
	for _, wb := range s.benches {
		shutWorkbench(wb)
	}
	s.benches = nil
	for i, x := range m.spaces {
		if x == s {
			m.spaces = append(m.spaces[:i:i], m.spaces[i+1:]...)
			break
		}
	}
	p.move(p.cursor, len(m.spaces)+1)
	m.relayout()
	return cmd
}

// The two buttons of the question, as cells from the left of the box's text.
const (
	deleteButton = "  Delete  "
	cancelButton = "  Cancel  "
	buttonGap    = 2
)

func (m *Model) switcherKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.switcher
	k := msg.String()
	if p.doomed != nil {
		// Only a click deletes; any key that means "no" answers it.
		if k == "esc" || k == "n" || m.keys.Is(keymap.Quit, msg) {
			p.doomed = nil
		}
		return nil
	}
	if p.naming {
		switch k {
		case "esc":
			p.naming, p.name, p.problem = false, "", ""
		case "enter":
			return m.createWorkspace()
		case "backspace":
			if r := []rune(p.name); len(r) > 0 {
				p.name = string(r[:len(r)-1])
			}
			p.problem = ""
		case "ctrl+u", "ctrl+w", "ctrl+backspace", "ctrl+h":
			p.name, p.problem = "", ""
		default:
			if msg.Text != "" {
				p.name += msg.Text
				p.problem = ""
			}
		}
		return nil
	}
	n := len(m.spaces) + 1
	switch {
	case k == "esc" || m.keys.Is(keymap.Workspaces, msg) || m.keys.Is(keymap.Quit, msg):
		m.switcher = nil
	case k == "enter":
		return m.pick(p.cursor)
	case k == "up" || k == "k":
		p.move(p.cursor-1, n)
	case k == "down" || k == "j":
		p.move(p.cursor+1, n)
	}
	return nil
}

func (m *Model) switcherMouse(msg tea.MouseMsg) tea.Cmd {
	p := m.switcher
	box, x, y := m.switcherBox()
	in := func(mx, my int) bool {
		return mx >= x && mx < x+lipgloss.Width(box) && my >= y && my < y+lipgloss.Height(box)
	}
	n := len(m.spaces) + 1
	// Rows start under the border, the title and a blank line.
	row := func(mx, my int) int {
		r := my - y - 3
		if !in(mx, my) || p.naming || p.doomed != nil || r < 0 || r >= switcherRows || p.offset+r >= n {
			return -1
		}
		return p.offset + r
	}
	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		left := x + 2 // past the border and the padding
		switch {
		case p.doomed != nil:
			// The buttons are on the last line inside the border.
			switch at := ev.X - left; {
			case !in(ev.X, ev.Y):
				p.doomed = nil
			case ev.Button != tea.MouseLeft || ev.Y != y+lipgloss.Height(box)-2:
			case at >= 0 && at < len(deleteButton):
				return m.deleteWorkspace()
			case at >= len(deleteButton)+buttonGap && at < len(deleteButton)+buttonGap+len(cancelButton):
				p.doomed = nil
			}
		case !in(ev.X, ev.Y):
			m.switcher = nil
		case ev.Button != tea.MouseLeft:
		case row(ev.X, ev.Y) >= 0:
			i := row(ev.X, ev.Y)
			// The × sits in the last column of every row but default's.
			if at := ev.X - left; i > 0 && i < len(m.spaces) && at >= m.switcherWidth()-2 {
				m.askDelete(i)
				return nil
			}
			return m.pick(i)
		}
	case tea.MouseMotionMsg:
		if i := row(ev.X, ev.Y); i >= 0 {
			p.cursor = i
		}
	case tea.MouseWheelMsg:
		switch ev.Button {
		case tea.MouseWheelUp:
			p.move(p.cursor-1, n)
		case tea.MouseWheelDown:
			p.move(p.cursor+1, n)
		}
	}
	return nil
}

func (m Model) switcherWidth() int { return min(switcherW, max(m.w-4, 24)) }

// switcherBox renders the switcher and says where it goes.
func (m Model) switcherBox() (box string, x, y int) {
	p := m.switcher
	w := m.switcherWidth()
	line := func(s string, style lipgloss.Style) string {
		s = ansi.Truncate(s, w, "…")
		return style.Render(s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
	}
	plain := lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0"))
	lines := []string{line("Workspaces", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFD479"))), ""}
	if p.doomed != nil {
		return m.frame(m.deleteQuestion(w))
	}
	if p.naming {
		lines = append(lines, line("name: "+p.name+theme.Caret(""), plain))
	} else {
		for i := p.offset; i <= len(m.spaces) && i < p.offset+switcherRows; i++ {
			bg := lipgloss.NewStyle()
			if i == p.cursor {
				bg = bg.Background(lipgloss.Color(theme.HexHighlight))
			}
			if i == len(m.spaces) {
				lines = append(lines, line("  + new workspace", plain.Inherit(bg)))
				continue
			}
			s := m.spaces[i]
			dot := plain.Inherit(bg)
			if s.colour != "" {
				dot = bg.Foreground(lipgloss.Color(s.colour))
			}
			mark, tail := "○ ", ""
			if s == m.space {
				mark = "● "
			}
			if n := len(s.benches); n > 0 {
				tail = strconv.Itoa(n) + " open"
			}
			cross := " " // default cannot be deleted
			if i > 0 {
				cross = "×"
			}
			name := ansi.Truncate(s.name, max(w-ansi.StringWidth(tail)-6, 1), "…")
			gap := strings.Repeat(" ", max(w-4-ansi.StringWidth(name)-ansi.StringWidth(tail), 0))
			red := lipgloss.NewStyle().Foreground(lipgloss.Color("#E5786D")).Inherit(bg)
			lines = append(lines, dot.Render(mark)+plain.Inherit(bg).Render(name+gap)+dim.Inherit(bg).Render(tail)+bg.Render(" ")+red.Render(cross))
		}
	}
	if p.problem != "" {
		red := lipgloss.NewStyle().Foreground(lipgloss.Color("#E5786D")).Width(w)
		lines = append(lines, "", red.Render(p.problem))
	}
	foot := "enter switches · esc"
	if p.naming {
		foot = "enter makes it · esc goes back"
	}
	lines = append(lines, "", line(foot, dim))
	return m.frame(lines)
}

// deleteQuestion is what stands between a click on × and the folder being gone.
func (m Model) deleteQuestion(w int) []string {
	p := m.switcher
	text := lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")).Width(w)
	what := strconv.Itoa(p.doomedConns) + " saved connections"
	if p.doomedConns == 1 {
		what = "1 saved connection"
	}
	if n := len(p.doomed.benches); n > 0 {
		what += ", and " + strconv.Itoa(n) + " open here will close"
	}
	body := text.Render("Its folder and everything in it is deleted: " + what + ". This cannot be undone.")
	button := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#002B36"))
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E5786D"))
	lines := []string{title.Render(ansi.Truncate("Delete “"+p.doomed.name+"”?", w, "…")), ""}
	lines = append(lines, strings.Split(body, "\n")...)
	return append(lines, "",
		button.Background(lipgloss.Color("#E5786D")).Render(deleteButton)+strings.Repeat(" ", buttonGap)+
			button.Background(lipgloss.Color("#93A1A1")).Render(cancelButton))
}

// frame puts the box around the switcher's lines and centres it.
func (m Model) frame(lines []string) (box string, x, y int) {
	box = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))
	box = theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome)
	return box, max((m.w-lipgloss.Width(box))/2, 0), max((m.h-lipgloss.Height(box))/2, 0)
}
