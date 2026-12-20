package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/keymap"
)

func TestAnEmptyBenchListsTheKeys(t *testing.T) {
	h := &harness{t: t, m: New(Options{})}
	h.deliver(tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, want := range []string{"All keys and mouse gestures", "ctrl+n", "ctrl+k", "ctrl+pgup", "ctrl+g", "[b  ]b", "alt+←↑↓→", "ctrl+b  ctrl+\\", "esc  ctrl+c  ctrl+[", "q + q"} {
		h.wantText(want)
	}
	h.wantNoText("New query") // home has no connection to query
	km, err := keymap.Default().With(keymap.Overrides{"shell": {"workspaces": []any{}}})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, r := range (&Model{keys: km}).emptyShortcuts(nil) {
		labels = append(labels, r.Label)
	}
	if got := strings.Join(labels, ","); strings.Contains(got, "workspace") || !strings.HasPrefix(got, "All keys") {
		t.Errorf("an unbound action is left out: %s", got)
	}
}
