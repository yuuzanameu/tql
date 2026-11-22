package table

import "charm.land/bubbles/v2/key"

// KeyMap defines the table's keybindings. It satisfies help.KeyMap, so the
// bubbles help component renders it directly.
type KeyMap struct {
	Up, Down, Left, Right key.Binding
	JumpUp, JumpDown      key.Binding
	RowStart, RowEnd      key.Binding
	Top, Bottom           key.Binding
	ClearColumn           key.Binding
	Select, SelectRows    key.Binding // v, V: start a selection
	Yank, YankRow         key.Binding // y, Y: copy as JSON
	Sort, SortAdd         key.Binding // s, S: cycle the active column's sort

	// Display-only entries: they exist so mouse gestures show up in help.
	// Their key names never match a real key press.
	moveHint, wheelHint, shiftWheelHint, headerHint, clickHint, dragHint, sortHint, multiSortHint, unsortHint key.Binding
}

func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Left:     key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "left")),
		Right:    key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "right")),
		JumpUp:   key.NewBinding(key.WithKeys("shift+up", "K"), key.WithHelp("shift+↑/K", "half page up")),
		JumpDown: key.NewBinding(key.WithKeys("shift+down", "J"), key.WithHelp("shift+↓/J", "half page down")),
		RowStart: key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "first column")),
		RowEnd:   key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "last column")),
		Top:      key.NewBinding(key.WithKeys("g", "ctrl+home"), key.WithHelp("g", "first row")),
		Bottom:   key.NewBinding(key.WithKeys("G", "ctrl+end"), key.WithHelp("G", "last row")),

		ClearColumn: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "deselect")),
		Select:      key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "select cells")),
		SelectRows:  key.NewBinding(key.WithKeys("V"), key.WithHelp("V", "select rows")),
		Yank:        key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy cell / selection")),
		YankRow:     key.NewBinding(key.WithKeys("Y"), key.WithHelp("Y", "copy row / selection")),
		Sort:        key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sort column")),
		SortAdd:     key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "add sort column")),

		clickHint:      key.NewBinding(key.WithKeys("·click"), key.WithHelp("click", "select cell")),
		dragHint:       key.NewBinding(key.WithKeys("·drag"), key.WithHelp("drag bar", "scroll")),
		sortHint:       key.NewBinding(key.WithKeys("·sort"), key.WithHelp("click ▲▼", "sort")),
		unsortHint:     key.NewBinding(key.WithKeys("·unsort"), key.WithHelp("right-click", "clear sort")),
		multiSortHint:  key.NewBinding(key.WithKeys("·msort"), key.WithHelp("shift+click", "add sort key")),
		headerHint:     key.NewBinding(key.WithKeys("·header"), key.WithHelp("click header", "pick column")),
		moveHint:       key.NewBinding(key.WithKeys("·move"), key.WithHelp("←↑↓→", "move")),
		wheelHint:      key.NewBinding(key.WithKeys("·wheel"), key.WithHelp("wheel", "scroll ↕")),
		shiftWheelHint: key.NewBinding(key.WithKeys("·shift+wheel"), key.WithHelp("shift+wheel", "scroll ↔")),
	}
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.moveHint, k.wheelHint, k.shiftWheelHint}
}

// FullHelp groups every key and mouse gesture the table understands.
func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Left, k.Right},
		{k.JumpUp, k.JumpDown, k.Top, k.Bottom, k.RowStart, k.RowEnd},
		{k.Select, k.SelectRows, k.Yank, k.YankRow, k.Sort, k.SortAdd},
		{k.clickHint, k.headerHint, k.sortHint, k.multiSortHint, k.unsortHint, k.wheelHint, k.shiftWheelHint, k.dragHint, k.ClearColumn},
	}
}
