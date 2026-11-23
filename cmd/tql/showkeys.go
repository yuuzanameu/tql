package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// keyShow is a tiny program that prints what the terminal sends for every key, as
// tql sees it (tql -show-keys). It is for finding out why a key does not do what it
// should: what arrives depends on the terminal and on anything in front of it.
type keyShow struct{ lines []string }

func (keyShow) Init() tea.Cmd { return nil }

func (m keyShow) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if k.String() == "esc" {
			return m, tea.Quit
		}
		m.lines = append(m.lines, fmt.Sprintf("String=%-12q Code=%-6q Text=%-6q Shifted=%-6q Mod=%v", k.String(), k.Code, k.Text, k.ShiftedCode, k.Mod))
		if len(m.lines) > 20 {
			m.lines = m.lines[1:]
		}
	}
	return m, nil
}

func (m keyShow) View() tea.View {
	return tea.NewView("Press keys to see what arrives (esc quits):\n\n" + strings.Join(m.lines, "\n") + "\n")
}

func runKeyShow() error {
	_, err := tea.NewProgram(keyShow{}).Run()
	return err
}
