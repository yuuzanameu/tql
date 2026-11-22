package table

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// selMode is what v and V start. It is not a general mode system: it is one piece
// of the table's state (an anchor), left again by esc, by yanking, or by a click.
type selMode int

const (
	selNone  selMode = iota
	selCells         // v: a rectangle of cells between the anchor and the active cell
	selRows          // V: whole rows between the anchor and the active cell
)

// YankKind says what was asked to be copied.
type YankKind int

const (
	YankCell  YankKind = iota // y with no selection: the active cell's text
	YankRow                   // Y with no selection: the active cell's row, as one object
	YankRange                 // y or Y in a selection: the selected rows and columns, as an array
)

// YankMsg is sent when the user yanks. Rows and Cols are inclusive and refer to
// the table's own row and column indexes (rows are relative to the data it was
// given, which for a page of a larger set starts at RowBase). The table copies
// nothing itself: the host knows the real values.
type YankMsg struct {
	Kind       YankKind
	Rows, Cols [2]int
}

// Selecting reports whether a selection is in progress.
func (m Model) Selecting() bool { return m.sel != selNone }

// SelectingRows reports whether it is a row selection (V).
func (m Model) SelectingRows() bool { return m.sel == selRows }

// Selection returns the inclusive row and column range being selected. For a row
// selection the columns span the whole table.
func (m Model) Selection() (rows, cols [2]int, ok bool) {
	if m.sel == selNone || len(m.cols) == 0 {
		return rows, cols, false
	}
	rows = [2]int{min(m.anchor.Row, m.active.Row), max(m.anchor.Row, m.active.Row)}
	cols = [2]int{min(m.anchor.Col, m.active.Col), max(m.anchor.Col, m.active.Col)}
	if m.sel == selRows {
		cols = [2]int{0, len(m.cols) - 1}
	}
	return rows, cols, true
}

// inSelection reports whether cell (r, c) is inside the selection.
func (m Model) inSelection(r, c int) bool {
	if m.sel == selNone {
		return false // the common case, asked once per cell
	}
	rows, cols, ok := m.Selection()
	return ok && r >= rows[0] && r <= rows[1] && c >= cols[0] && c <= cols[1]
}

// rowSelected reports whether row r is part of the selection.
func (m Model) rowSelected(r int) bool {
	if m.sel == selNone {
		return false
	}
	rows, _, ok := m.Selection()
	return ok && r >= rows[0] && r <= rows[1]
}

// startSelection begins (or, pressed again in the same kind, ends) a selection
// anchored at the active cell. Switching between v and V keeps the anchor.
func (m *Model) startSelection(mode selMode) {
	if m.rowCount() == 0 || len(m.cols) == 0 {
		return
	}
	switch {
	case m.sel == mode:
		m.sel = selNone
	case m.sel != selNone:
		m.sel = mode
	default:
		m.sel, m.anchor = mode, m.active
	}
}

// yank handles y and Y.
func (m *Model) yank() tea.Cmd {
	if m.rowCount() == 0 || len(m.cols) == 0 {
		return nil
	}
	if rows, cols, ok := m.Selection(); ok {
		m.sel = selNone // yanking ends the selection, as in vim
		msg := YankMsg{Kind: YankRange, Rows: rows, Cols: cols}
		return func() tea.Msg { return msg }
	}
	return nil // set per key by the caller: y and Y differ without a selection
}

// handleSelectKey deals with v, V, y and Y. It reports whether it used the key.
func (m *Model) handleSelectKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.KeyMap.Select):
		m.startSelection(selCells)
		return nil, true
	case key.Matches(msg, m.KeyMap.SelectRows):
		m.startSelection(selRows)
		return nil, true
	case key.Matches(msg, m.KeyMap.Yank), key.Matches(msg, m.KeyMap.YankRow):
		if cmd := m.yank(); cmd != nil {
			return cmd, true
		}
		if m.rowCount() == 0 || len(m.cols) == 0 {
			return nil, true
		}
		a := m.active
		kind := YankCell
		if key.Matches(msg, m.KeyMap.YankRow) {
			kind = YankRow
		}
		out := YankMsg{Kind: kind, Rows: [2]int{a.Row, a.Row}, Cols: [2]int{a.Col, a.Col}}
		if kind == YankRow {
			out.Cols = [2]int{0, len(m.cols) - 1}
		}
		return func() tea.Msg { return out }, true
	}
	return nil, false
}

// cycleSort is what s and S do to the active column: not sorted becomes
// descending, descending becomes ascending, ascending leaves the sort. s makes
// the column the only sort key; S edits a multi-column sort instead.
func cycleSort(cur []SortKey, col int, add bool, limit int) (keys []SortKey, changed bool) {
	for _, k := range cur {
		if k.Col == col && !k.Desc {
			return withoutSort(cur, col)
		}
	}
	return nextSort(cur, col, add, limit)
}

// handleSortKey deals with s and S.
func (m *Model) handleSortKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	var add bool
	switch {
	case key.Matches(msg, m.KeyMap.Sort):
	case key.Matches(msg, m.KeyMap.SortAdd):
		add = true
	default:
		return nil, false
	}
	if m.rowCount() == 0 || len(m.cols) == 0 || m.maxSort == 0 || !m.cols[m.active.Col].Sortable {
		return nil, true
	}
	if keys, changed := cycleSort(m.sort, m.active.Col, add, m.maxSort); changed {
		return func() tea.Msg { return SortMsg{Keys: keys} }, true
	}
	return nil, true
}
