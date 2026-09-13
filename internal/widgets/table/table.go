package table

import (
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
		data    Data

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
