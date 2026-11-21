package table

import "charm.land/bubbles/v2/key"

// KeyMap defines the table's keybindings. It satisfies help.KeyMap, so the
// bubbles help component renders it directly.
type KeyMap struct {
	Up, Down, Left, Right key.Binding
	PageUp, PageDown      key.Binding
	RowStart, RowEnd      key.Binding
	Top, Bottom           key.Binding
	ToggleHelp            key.Binding
	ClearColumn           key.Binding

	// Display-only entries: they exist so mouse gestures show up in help.
	// Their key names never match a real key press.
	moveHint, wheelHint, shiftWheelHint, headerHint key.Binding
}

func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Left:       key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "left")),
		Right:      key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "right")),
		PageUp:     key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "page up")),
		PageDown:   key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdn", "page down")),
		RowStart:   key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "first column")),
		RowEnd:     key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "last column")),
		Top:        key.NewBinding(key.WithKeys("g", "ctrl+home"), key.WithHelp("g", "first row")),
		Bottom:     key.NewBinding(key.WithKeys("G", "ctrl+end"), key.WithHelp("G", "last row")),
		ToggleHelp: key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more")),

		ClearColumn: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "deselect column")),

		headerHint:     key.NewBinding(key.WithKeys("·header"), key.WithHelp("click header", "select column")),
		moveHint:       key.NewBinding(key.WithKeys("·move"), key.WithHelp("←↑↓→", "move")),
		wheelHint:      key.NewBinding(key.WithKeys("·wheel"), key.WithHelp("wheel", "scroll ↕")),
		shiftWheelHint: key.NewBinding(key.WithKeys("·shift+wheel"), key.WithHelp("shift+wheel", "scroll ↔")),
	}
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.moveHint, k.wheelHint, k.shiftWheelHint, k.ToggleHelp}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Left, k.Right},
		{k.PageUp, k.PageDown, k.Top, k.Bottom},
		{k.RowStart, k.RowEnd, k.wheelHint, k.shiftWheelHint},
		{k.headerHint, k.ClearColumn, k.ToggleHelp},
	}
}
