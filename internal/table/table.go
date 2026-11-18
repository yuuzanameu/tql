package table

import (
	// "strings"

	lipgloss "charm.land/lipgloss/v2"
)

type Data struct {
	rows    [][]string
	columns int
}

type (
	CellStyle func(row, col int) lipgloss.Style
	Table     struct {
		baseStyle lipgloss.Style
		cellStyle CellStyle
		border    lipgloss.Border

		headers []string
		data    *Data

		width   int
		height  int
		yOffset int

		// of the columns
		widths  []int
		heights []int

		firstVisibleRowIndex int
		lastVisibleRowIndex  int
		overflowHeight       int
	}
)

// // DefaultStyles is a TableStyleFunc that returns a new Style with no attributes.
// func DefaultStyles(_, _ int) lipgloss.Style {
// 	return lipgloss.NewStyle()
// }
//
// // NewStringData creates a new StringData with the given number of columns.
// func NewData(rows ...[]string) *Data {
// 	m := Data{columns: 0}
//
// 	for _, row := range rows {
// 		m.columns = max(m.columns, len(row))
// 		m.rows = append(m.rows, row)
// 	}
//
// 	return &m
// }
//
// // New returns a new Table that can be modified through different
// // attributes.
// //
// // By default, a table has normal border, no styling, and no rows.
// func New() *Table {
// 	return &Table{
// 		cellStyle: DefaultStyles,
// 		border:    lipgloss.NormalBorder(),
// 		data:      NewData(),
// 	}
// }
//
// // String returns the table as a string.
// func (t *Table) String() string {
// 	hasRows := t.data != nil && t.data.Rows() > 0
//
// 	if !hasRows {
// 		return ""
// 	}
//
// 	// Do all the sizing calculations for width and height.
// 	// t.resize()
//
// 	var sb strings.Builder
//
// 	if t.borderTop {
// 		sb.WriteString(t.constructTopBorder())
// 		sb.WriteString("\n")
// 	}
//
// 	sb.WriteString(t.constructHeaders())
//
// 	var bottom string
// 	if t.borderBottom {
// 		bottom = t.constructBottomBorder()
// 	}
//
// 	// If there are no data rows render nothing.
// 	if t.data.Rows() > 0 {
// 		for r := t.firstVisibleRowIndex; r < t.data.Rows(); r++ {
// 			if t.lastVisibleRowIndex != -2 && r > t.lastVisibleRowIndex {
// 				break
// 			}
// 			sb.WriteString(t.constructRow(r, false))
// 		}
//
// 		// Add an overflow row to show that there are more rows not being rendered.
// 		if t.lastVisibleRowIndex != -2 {
// 			sb.WriteString(t.constructRow(t.lastVisibleRowIndex+1, true))
// 		}
// 	}
//
// 	sb.WriteString(bottom)
//
// 	return lipgloss.NewStyle().
// 		MaxHeight(min(t.height, t.computeHeight())).
// 		MaxWidth(t.width).
// 		Render(strings.TrimSuffix(sb.String(), "\n"))
// }
//
// func (t *Table) constructBorders() string {
// 	var s strings.Builder
// 	s.WriteString(t.borderStyle.Render(t.border.TopLeft))
//
// 	for i := range t.widths {
// 		s.WriteString(t.borderStyle.Render(strings.Repeat(t.border.Top, t.widths[i])))
// 		if i < len(t.widths)-1 && t.borderColumn {
// 			s.WriteString(t.borderStyle.Render(t.border.MiddleTop))
// 		}
// 	}
// 	if t.borderRight {
// 		s.WriteString(t.borderStyle.Render(t.border.TopRight))
// 	}
// 	return s.String()
// }
