package main

import (
	"context"
	"log"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"tql/source"
	"tql/source/memory"
	"tql/table"
)

const (
	padX        = 4  // blank columns on the left/right of the table
	padY        = 2  // blank lines above/below
	maxColWidth = 28 // cap for auto-sized columns
)

type model struct {
	table table.Model
	w, h  int

	// Screen positions computed in relayout().
	tableX, helpX, topY int
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	m.relayout() // help may have grown/shrunk, size may have changed
	return m, cmd
}

// relayout fits the table into the padded terminal area and centres the
// block (table + help). It runs after every message, so resizing the
// terminal, zooming with ctrl+/- or toggling full help all reflow instantly.
func (m *model) relayout() {
	if m.w <= 0 || m.h <= 0 {
		return
	}
	availW := max(m.w-2*padX, 1)
	availH := max(m.h-2*padY, 1)

	m.table.Help.SetWidth(availW)
	helpH := lipgloss.Height(m.table.HelpView())
	m.table.SetSize(availW, availH-helpH-1) // 1 blank line between table and help

	blockH := m.table.Height() + 1 + helpH
	m.topY = max((m.h-blockH)/2, 0)
	m.tableX = max((m.w-m.table.Width())/2, 0)
	m.helpX = max((m.w-lipgloss.Width(m.table.HelpView()))/2, 0)
	m.table.SetOrigin(m.tableX, m.topY)
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m model) View() tea.View {
	var out string
	if m.w < 20 || m.h < 6 {
		out = "terminal too small"
	} else {
		out = strings.Repeat("\n", m.topY) +
			indent(m.table.View(), m.tableX) + "\n\n" +
			indent(m.table.HelpView(), m.helpX)
	}
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion // hover needs motion events
	return v
}

// loadAll pulls the whole source into plain strings for the (currently
// in-memory) table. Phase 1 replaces this with windowed access.
func loadAll(ctx context.Context, src source.Source) (headers []string, rows [][]string, err error) {
	schema, err := src.Schema(ctx)
	if err != nil {
		return nil, nil, err
	}
	page, err := src.Fetch(ctx, source.Query{})
	if err != nil {
		return nil, nil, err
	}
	for _, c := range schema.Columns {
		headers = append(headers, c.Name)
	}
	rows = make([][]string, len(page.Rows))
	for i, r := range page.Rows {
		rows[i] = make([]string, len(r))
		for j, v := range r {
			if !v.Null {
				rows[i][j] = v.Text
			}
		}
	}
	return headers, rows, nil
}

func main() {
	path := "clubs.csv"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	file, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()

	src, err := memory.FromCSV(file)
	if err != nil {
		log.Fatal(err)
	}
	headers, data, err := loadAll(context.Background(), src)
	if err != nil {
		log.Fatal(err)
	}

	t := table.New(
		table.WithColumns(table.FitColumns(headers, data, 6, maxColWidth)),
		table.WithRows(data),
	)

	if _, err := tea.NewProgram(model{table: t}).Run(); err != nil {
		log.Fatal(err)
	}
}
