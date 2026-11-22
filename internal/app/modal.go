package app

import (
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"

	"tql/internal/bench"
	"tql/internal/table"
	"tql/internal/theme"
)

// helpGroups is everything the box lists: the bench's keys and gestures first,
// then the shell's own.
func (m Model) helpGroups() [][]key.Binding {
	groups := m.bench.HelpGroups()
	return append(groups, []key.Binding{
		bench.Hint("?", "this help"),
		bench.Hint("rail", "switch sidebar, collapse"),
		bench.Hint("drag divider", "resize sidebar"),
		bench.Hint("q", "quit"),
	})
}

// modalBox renders the help box and returns where it sits on screen.
func (m Model) modalBox() (box string, x, y int) {
	h := help.New()
	h.Styles = table.DefaultStyles().Help
	h.SetWidth(0) // no limit: the layout below decides what fits

	// One column per group; side by side if they fit, stacked if not, so no
	// group is ever silently dropped on a narrow terminal.
	var cols []string
	for _, g := range m.helpGroups() {
		cols = append(cols, h.FullHelpView([][]key.Binding{g}))
	}
	pad := []int{1, 2}
	if m.w < 50 {
		pad = []int{0, 1} // squeeze on small terminals
	}
	limit := max(m.w-2-2*pad[1], 10) // inside border and padding
	body := lipgloss.JoinHorizontal(lipgloss.Top, interleave(cols, "    ")...)
	if lipgloss.Width(body) > limit {
		body = lipgloss.JoinVertical(lipgloss.Left, interleave(cols, "")...)
	}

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
