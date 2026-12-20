package app

import (
	"strings"

	"github.com/yuuzanameu/tql/internal/bench"
	"github.com/yuuzanameu/tql/internal/connection"
	"github.com/yuuzanameu/tql/internal/keymap"
)

// emptyShortcuts are the keys an empty bench lists, for home (c == nil) or a
// connection's workbench: the ones nothing on screen would tell you. The help box
// comes first, so that a short screen still shows it.
func (m *Model) emptyShortcuts(c connection.Connection) []bench.Shortcut {
	var rows []bench.Shortcut
	row := func(label string, keys ...string) {
		if len(keys) > 0 {
			rows = append(rows, bench.Shortcut{Label: label, Keys: keys})
		}
	}
	// first is each action's first key; an unbound one is left out.
	first := func(ids ...string) (keys []string) {
		for _, id := range ids {
			if len(m.keys.Keys(id)) > 0 {
				// a chord is typed without the space it is written with
				keys = append(keys, strings.ReplaceAll(m.keys.Short(id), " ", ""))
			}
		}
		return keys
	}

	row("All keys and mouse gestures", first(keymap.Help)...)
	if _, ok := c.(connection.Querier); ok {
		row("New query", first(keymap.NewQuery)...)
		row("Saved queries", first(keymap.Queries)...)
	}
	if _, ok := c.(connection.Databases); ok {
		row("Switch database", first(keymap.Databases)...)
	}
	row("New connection", first(keymap.NewConnection)...)
	row("Switch workspace", first(keymap.Workspaces)...)
	row("Previous / next workbench", first(keymap.PrevWorkbench, keymap.NextWorkbench)...)
	if c != nil {
		row("Close workbench", first(keymap.CloseWorkbench)...)
	}
	row("Go home", first(keymap.Home)...)
	row("Previous / next tab", first(keymap.PrevTab, keymap.NextTab)...)

	// The four ways of moving between panes read as one while they are all arrows.
	around := first(keymap.FocusSidebar, keymap.QueryEditor, keymap.QueryResults, keymap.FocusBench)
	if strings.Join(around, " ") == "alt+← alt+↑ alt+↓ alt+→" {
		around = []string{"alt+←↑↓→"}
	}
	row("Move around the app", around...)

	var sidebar []string
	if len(m.keys.Keys(keymap.ToggleSidebar)) > 0 {
		sidebar = strings.Split(m.keys.Display(keymap.ToggleSidebar), " / ")
	}
	row("Show or hide sidebar", sidebar...)
	row("Cancel or go back", "esc", "ctrl+c", "ctrl+[") // fixed: they cannot be rebound
	if q := first(keymap.Quit); len(q) > 0 {
		row("Quit", q[0]+" + "+q[0])
	}
	return rows
}
