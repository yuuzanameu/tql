package app

import (
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/table"
	"github.com/yuuzanameu/tql/internal/theme"
)

// helpGroups is everything the box lists: the bench's keys and gestures first,
// then the shell's own.
func (m Model) helpGroups() [][]key.Binding {
	k := m.keys
	groups := m.bench.HelpGroups()
	groups = append(groups, []key.Binding{
		bench.Hint("click a name", "open it, or expand"),
		bench.Hint(k.Short(keymap.SidebarFilter), "filter the tree"),
		bench.Hint(k.Short(keymap.SidebarUp)+" "+k.Short(keymap.SidebarDown)+" "+k.Short(keymap.SidebarCollapse)+" "+k.Short(keymap.SidebarExpand)+" "+k.Short(keymap.SidebarOpen), "move in the tree"),
		bench.Hint("home: +", "add a connection"),
		bench.Hint("home: click, "+k.Short(keymap.ConnectionsOpen), "open its workbench"),
		bench.Hint("home: ✎, "+k.Short(keymap.ConnectionsChange), "edit it"),
	})
	groups = append(groups, []key.Binding{
		bench.Hint(k.Short(keymap.FocusSidebar)+"  "+k.Short(keymap.FocusBench), "hop: sidebar, table, open viewer"),
		bench.Hint(k.Short(keymap.NextTab)+"  "+k.Short(keymap.PrevTab), "next / previous tab"),
		bench.Hint(k.Short(keymap.PrevWorkbench)+"  "+k.Short(keymap.NextWorkbench), "previous / next workbench"),
		bench.Hint("alt+1 … 9  "+k.Short(keymap.Home), "jump to a workbench / home"),
		bench.Hint(k.Short(keymap.CloseWorkbench)+", middle-click", "close a workbench"),
		bench.Hint(k.Short(keymap.Databases), "another database"),
		bench.Hint(k.Short(keymap.Queries), "saved queries ("+k.Short(keymap.SavedRename)+", "+k.Short(keymap.SavedDelete)+k.Short(keymap.SavedDelete)+")"),
		bench.Hint(k.Short(keymap.Workspaces), "workspaces: switch, new, ×"),
		bench.Hint(k.Display(keymap.ToggleSidebar), "collapse sidebar"),
		bench.Hint(k.Short(keymap.CloseTab)+"  "+k.Short(keymap.NewConnection), "close tab / new connection"),
	})
	return append(groups, []key.Binding{
		bench.Hint("rail", "switch workbench, collapse"),
		bench.Hint("drag divider", "resize ("+k.Short(keymap.GrowPane)+" "+k.Short(keymap.ShrinkPane)+" "+k.Short(keymap.ResetPane)+")"),
		bench.Hint(k.Short(keymap.Quit)+" "+k.Short(keymap.Quit)+"  "+k.Short(keymap.Help), "quit (twice) / help"),
		bench.Hint("tql -write-keys", "put the keys in the config to edit"),
	})
}

// modalBox renders the help box and returns where it sits on screen.
func (m Model) modalBox() (box string, x, y int) {
	h := help.New()
	h.Styles = table.DefaultStyles().Help
	h.SetWidth(0) // no limit: the layout below decides what fits

	// One column per group, packed side by side as far as the width allows and
	// wrapped onto further rows, so no group is ever dropped on a narrow terminal
	// and a wide one does not make the box taller than it needs to be.
	var cols []string
	for _, g := range m.helpGroups() {
		cols = append(cols, h.FullHelpView([][]key.Binding{g}))
	}
	pad := []int{1, 2}
	if m.w < 50 {
		pad = []int{0, 1} // squeeze on small terminals
	}
	limit := max(m.w-2-2*pad[1], 10) // inside border and padding
	body := packColumns(cols, limit)

	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFD479")).Render("Keys & mouse")
	foot := dim.Render("esc, ? or a click outside closes this")
	box = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(pad...).
		MaxWidth(max(m.w-2, 4)).
		Render(title + "\n\n" + body + "\n\n" + foot)

	box = theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome) // a panel, like the sidebar
	x = max((m.w-lipgloss.Width(box))/2, 0)
	y = max((m.h-lipgloss.Height(box))/2, 0)
	return box, x, y
}

// packColumns lays the blocks out left to right, starting a new row whenever the
// next block would not fit in limit cells. A narrow limit gives one column.
func packColumns(blocks []string, limit int) string {
	const gap = "    "
	var rows []string
	var cur []string
	curW := 0
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, interleave(cur, gap)...))
			cur, curW = nil, 0
		}
	}
	for _, b := range blocks {
		w := lipgloss.Width(b)
		if len(cur) > 0 && curW+len(gap)+w > limit {
			flush()
		}
		if len(cur) > 0 {
			curW += len(gap)
		}
		cur = append(cur, b)
		curW += w
	}
	flush()
	return lipgloss.JoinVertical(lipgloss.Left, interleave(rows, "")...)
}

// interleave puts sep between the items.
func interleave(items []string, sep string) []string {
	out := make([]string, 0, 2*len(items))
	for i, it := range items {
		if i > 0 {
			out = append(out, sep)
		}
		out = append(out, it)
	}
	return out
}

// inModal reports whether a screen position is inside the modal box.
func (m Model) inModal(sx, sy int) bool {
	box, x, y := m.modalBox()
	return sx >= x && sx < x+lipgloss.Width(box) && sy >= y && sy < y+lipgloss.Height(box)
}

// overlay draws box over base at (x, y) using lipgloss layers.
func overlay(base string, w, h int, box string, x, y int) string {
	comp := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(box).X(x).Y(y).Z(1),
	)
	return lipgloss.NewCanvas(w, h).Compose(comp).Render()
}
