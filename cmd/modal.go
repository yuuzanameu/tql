package main

import (
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
)

// hint is a display-only binding: it never matches a key, it only documents a
// gesture or key handled elsewhere.
func hint(keys, desc string) key.Binding {
	return key.NewBinding(key.WithKeys("·"+keys), key.WithHelp(keys, desc))
}

// helpGroups is everything the modal lists: the table's own keys and mouse
// gestures, then pagination and app-level keys.
func (m model) helpGroups() [][]key.Binding {
	groups := m.table.KeyMap.FullHelp()
	var app []key.Binding
	if m.slice != nil {
		app = append(app, hint("click ‹ 3 ›", "change page"))
	}
	app = append(app,
		hint("?", "this help"),
		hint("r", "retry a failed load"),
		hint("q", "quit"),
	)
	return append(groups, app)
}

// modalBox renders the help box and returns where it sits on screen.
func (m model) modalBox() (box string, x, y int) {
	h := m.table.Help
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
func (m model) inModal(sx, sy int) bool {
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
