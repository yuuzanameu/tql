package bench

import (
	"context"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/schemaview"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
)

// The structure view replaces the data in the same tab (it is a way of looking at
// the same object, not another object), and the same key or button goes back.

var nextSchemaID atomic.Int64

// schemaMsg is the answer to a request for the structure.
type schemaMsg struct {
	id  int
	st  source.Structure
	err error
}

// SchemaOpen reports whether the tab shows its structure.
func (t *Tab) SchemaOpen() bool { return t.schemaOpen }

// ToggleSchema shows the structure (reading it the first time) or goes back to the
// data.
func (t *Tab) ToggleSchema() tea.Cmd {
	if t.query != nil {
		return nil // a query tab has no object to describe
	}
	if t.schemaOpen {
		t.schemaOpen = false
		t.layout()
		return t.Prefetch()
	}
	t.schemaOpen, t.focusView = true, false
	t.applyFocus()
	t.layout()
	if t.schemaLoaded {
		return nil
	}
	return t.describe()
}

// describe asks the source for its structure, off the UI thread.
func (t *Tab) describe() tea.Cmd {
	t.schemaView.SetLoading()
	id, src := t.schemaID, t.src
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := source.Describe(ctx, src)
		return schemaMsg{id: id, st: st, err: err}
	}
}

// gotSchema takes an answer for this tab; it reports whether it was a good one.
func (t *Tab) gotSchema(m schemaMsg) bool {
	if m.id != t.schemaID {
		return t.schemaLoaded // another tab's
	}
	if m.err != nil {
		t.schemaView.SetError(m.err)
		return false
	}
	t.schemaView.SetStructure(m.st)
	t.layout()
	return true
}

// schemaKey handles a key while the structure is showing.
func (t *Tab) schemaKey(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case msg.String() == "esc":
		if t.schemaView.Selecting() { // the grid ends its own selection first
			var cmd tea.Cmd
			t.schemaView, cmd = t.schemaView.Update(msg)
			return cmd
		}
		return t.ToggleSchema()
	case t.keys.Is(keymap.TableRetry, msg):
		if t.schemaView.State() == schemaview.Failed {
			return t.describe()
		}
		t.schemaLoaded = false // read it again, as the refresh button of other clients does
		return t.describe()
	}
	var cmd tea.Cmd
	t.schemaView, cmd = t.schemaView.Update(msg)
	return cmd
}

// schemaYank copies from the structure grid.
func (t *Tab) schemaYank(msg table.YankMsg) tea.Cmd {
	text, what, ok := t.schemaView.Yank(msg)
	if !ok {
		t.status = "nothing to copy"
		return nil
	}
	t.status = "copied " + what
	return tea.SetClipboard(text)
}
