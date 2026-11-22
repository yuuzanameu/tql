package app

import "charm.land/bubbles/v2/key"

// Keys are the shell's own key bindings. They are plain data, built by
// DefaultKeys, so that a config file can replace any of them later (the table
// has its own KeyMap in the same spirit). Nothing reads a file yet: the defaults
// are the only source.
type Keys struct {
	ToSidebar     key.Binding // focus the sidebar, revealing it if collapsed
	ToBench       key.Binding // focus the bench
	CloseTab      key.Binding // close the active tab
	ToggleSidebar key.Binding // collapse or reveal the sidebar (full-screens the bench)
	NewConnection key.Binding // open the add-connection pop-up
	ToggleViewer  key.Binding // show or hide the JSON viewer beside the table

	// NextTab and PrevTab are two-key chords, as in Neovim's unimpaired: the
	// first key arms the chord and the second completes it.
	NextTab, PrevTab [2]string
}

// DefaultKeys is the shipped key map.
func DefaultKeys() Keys {
	return Keys{
		ToSidebar:     key.NewBinding(key.WithKeys("alt+left"), key.WithHelp("alt+←", "focus sidebar")),
		ToBench:       key.NewBinding(key.WithKeys("alt+right"), key.WithHelp("alt+→", "focus bench")),
		CloseTab:      key.NewBinding(key.WithKeys("ctrl+w"), key.WithHelp("ctrl+w", "close tab")),
		ToggleSidebar: key.NewBinding(key.WithKeys("ctrl+b", "ctrl+\\"), key.WithHelp("ctrl+b / ctrl+\\", "collapse sidebar")),
		NewConnection: key.NewBinding(key.WithKeys("ctrl+n"), key.WithHelp("ctrl+n", "new connection")),
		ToggleViewer:  key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "JSON viewer")),
		NextTab:       [2]string{"]", "b"},
		PrevTab:       [2]string{"[", "b"},
	}
}
