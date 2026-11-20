package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"os"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/ansi"
)

const colWidth = 18

var (
	rowEven  = lipgloss.Color("#042E38")
	rowOdd   = lipgloss.Color("#002B36")
	highlite = lipgloss.Color("#0C353E") // selected row (unused in static render)
	fg       = lipgloss.Color("#E6EDF0")
)

func main() {
	file, err := os.Open("clubs.csv")
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()

	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		log.Fatal(err)
	}
	headers, data := records[0], records[1:]

	// Truncate every cell to a single line with an ellipsis.
	for _, rec := range data {
		for i, v := range rec {
			rec[i] = ansi.Truncate(v, colWidth, "…")
		}
	}

	t := table.New().
		Headers(headers...).
		Rows(data...).
		Border(lipgloss.HiddenBorder()).
		BorderColumn(false).
		BorderHeader(false).
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().
				Foreground(fg).
				Padding(0, 1).
				Width(colWidth + 2).
				MaxWidth(colWidth + 2)
			if row == table.HeaderRow {
				return base.Bold(true).Background(highlite)
			}
			if row%2 == 0 {
				return base.Background(rowEven)
			}
			return base.Background(rowOdd)
		})

	fmt.Println(t)
}
