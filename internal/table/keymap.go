package table

import (
	"strings"

	"charm.land/bubbles/v2/key"

	"github.com/yuuzanameu/tql/internal/keymap"
)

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

// DefaultKeyMap is the table's keys as shipped.
func DefaultKeyMap() KeyMap { return KeyMapFor(keymap.Default()) }

// KeyMapFor builds the table's bindings from the program's key map, so that
// rebinding an action in the settings changes both what the table obeys and what
// the help box says.
func KeyMapFor(km keymap.Map) KeyMap {
	bind := func(id, desc string) key.Binding {
		keys := km.Keys(id)
		if len(keys) == 0 {
			return key.NewBinding(key.WithKeys("·unbound"), key.WithHelp(km.Display(id), desc))
		}
		return key.NewBinding(key.WithKeys(keys...), key.WithHelp(strings.ReplaceAll(km.Display(id), " / ", "/"), desc))
	}
	return KeyMap{
		Up:       bind(keymap.TableUp, "up"),
		Down:     bind(keymap.TableDown, "down"),
		Left:     bind(keymap.TableLeft, "left"),
		Right:    bind(keymap.TableRight, "right"),
		JumpUp:   bind(keymap.TableJumpUp, "half page up"),
		JumpDown: bind(keymap.TableJumpDown, "half page down"),
		RowStart: bind(keymap.TableRowStart, "first column"),
		RowEnd:   bind(keymap.TableRowEnd, "last column"),
		Top:      bind(keymap.TableTop, "first row"),
		Bottom:   bind(keymap.TableBottom, "last row"),

		ClearColumn: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "deselect")),
		Select:      bind(keymap.TableSelect, "select cells"),
		SelectRows:  bind(keymap.TableSelectRows, "select rows"),
		Yank:        bind(keymap.TableYank, "copy cell / selection"),
		YankRow:     bind(keymap.TableYankRow, "copy row / selection"),
		Sort:        bind(keymap.TableSort, "sort column"),
		SortAdd:     bind(keymap.TableSortAdd, "add sort column"),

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
