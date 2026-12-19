package bench

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// A query tab can be saved under a name in a pool of saved queries. The tab only
// remembers what it was saved as; reading and writing the files is the program's.

// SaveMsg asks for a query tab to be saved. Quiet: only if it has a name already,
// with nothing to ask or say.
type SaveMsg struct {
	ID    int
	Quiet bool
}

func saveRequest(id int, quiet bool) tea.Cmd {
	return func() tea.Msg { return SaveMsg{ID: id, Quiet: quiet} }
}

// Saved is what a tab's query is saved as.
type Saved struct {
	Pool, Name string
	Disk       string // the file's text when the tab last read or wrote it
}

// QueryID identifies a query tab (0 for any other).
func (t *Tab) QueryID() int {
	if t.query == nil {
		return 0
	}
	return t.query.id
}

// SavedAs is what the tab is saved as; the name is "" for one that is not.
func (t *Tab) SavedAs() Saved {
	if t.query == nil {
		return Saved{}
	}
	return t.query.saved
}

// MarkSaved records that the editor's text and the file agree. The tab is called
// by the query's name from here on.
func (t *Tab) MarkSaved(s Saved) {
	if t.query == nil {
		return
	}
	t.query.saved, t.query.clean = s, t.query.editor.Value()
	t.title, t.origin = s.Name, t.query.connName
}

// OpenText fills the editor with a saved query, ready to be read: Normal mode.
func (t *Tab) OpenText(s string) {
	if t.query != nil {
		t.query.editor.Open(s)
	}
}

// Unname makes the tab an unsaved query again (its file was deleted).
func (t *Tab) Unname() {
	if t.query == nil {
		return
	}
	t.query.saved, t.query.clean = Saved{}, ""
	t.title, t.origin = "query · "+t.query.connName, ""
}

// Unsaved reports text that closing the tab would lose.
func (t *Tab) Unsaved() bool {
	if t.query == nil {
		return false
	}
	text := t.query.editor.Value()
	if t.query.saved.Name == "" {
		return strings.TrimSpace(text) != ""
	}
	return text != t.query.clean
}

// SetStatus puts a note in the tab's footer until the next key.
func (t *Tab) SetStatus(s string) { t.status = s }

// Find the query tab with this id, or nil.
func (m Model) QueryTab(id int) *Tab {
	for _, t := range m.tabs {
		if id != 0 && t.QueryID() == id {
			return t
		}
	}
	return nil
}

// FindSaved is the position of the tab editing a saved query, or -1.
func (m Model) FindSaved(pool, name string) int {
	for i, t := range m.tabs {
		if s := t.SavedAs(); s.Pool == pool && s.Name == name && name != "" {
			return i
		}
	}
	return -1
}

// Renamed follows the tab's file to its new name; what was unsaved still is.
func (t *Tab) Renamed(name string) {
	if t.query != nil && t.query.saved.Name != "" {
		t.query.saved.Name, t.title = name, name
	}
}
