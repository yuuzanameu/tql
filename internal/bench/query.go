package bench

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/clipboard"
	"github.com/yuuzanameu/tql/internal/editor"
	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/source/memory"
	"github.com/yuuzanameu/tql/internal/theme"
)

// A query tab is a tab like the others (it is laid out, closed and moved between the
// same way), with an editor on top and, below it, the table of the last result. The
// table is the ordinary data table over the rows that came back, so sorting what was
// returned, filtering it, copying it and the JSON viewer all work on it. The query runs
// over its connection (see connection.Querier), not over the read-only one the
// interface uses.

// RunFunc runs query text and returns what came back.
type RunFunc func(ctx context.Context, text string) (source.QueryResult, error)

var nextQueryID atomic.Int64

// queryDone is the answer to a run.
type queryDone struct {
	id  int
	res source.QueryResult
	err error
}

type queryState struct {
	protected bool   // ask before running what changes or removes data
	confirm   string // the text waiting for a second run
	conn      int    // the connection this tab queries (its index in the app's list)
	connName  string // and its name, as the tab says it
	run       RunFunc
	format    []string // the formatter command (nil: the default)
	lang      string   // the dialect's lexer name
	id        int
	saved     Saved  // what it is saved as
	clean     string // the editor's text when it was

	editor      editor.Model
	editorFocus bool // the editor has the keyboard (the results do otherwise)
	active      bool // the bench has the keyboard at all

	running bool
	cancel  context.CancelFunc
	shown   bool // the table below shows the last result
	ran     bool // something has been run
	err     error
	res     source.QueryResult // the last result: its tag, time and whether it was cut

	editorR image.Rectangle // where the editor, the rule under it and the results are
	ruleY   int
	resultR image.Rectangle

	relayout     func()    // lays the tab out again (an enlarged pane follows the keyboard)
	edRows       int       // the editor's height the user chose (0: the default share)
	maxed        int       // maxEditor or maxResults while one pane is enlarged, else 0
	dragDiv      bool      // the divider is being dragged
	divHot       bool      // the pointer is over it
	lastDivClick time.Time // for a double click, which puts the split back
}

const (
	maxEditor  = 1
	maxResults = 2

	minPaneRows = 3  // neither pane is made smaller than this when there is room
	resizeStep  = 2  // rows per alt+= / alt+-
	maxedShare  = 85 // the enlarged pane's share, in percent: the other one stays in view
)

// NewQueryTab opens an editor on a connection. title is what the tab says.
func NewQueryTab(conn int, connName string, run RunFunc, pageSize int, km keymap.Map) *Tab {
	t := NewTab("query · "+connName, memory.New(source.Schema{KeyCol: -1}, nil), pageSize)
	q := &queryState{conn: conn, connName: connName, run: run, id: int(nextQueryID.Add(1)), editorFocus: true}
	q.editor = editor.New()
	q.editor.SetFocused(true)
	q.editor.SetCompletion(true)
	if !testing.Testing() { // tests must not touch the user's clipboard
		q.editor.SetClipboard(clipboard.Read, clipboard.Write)
	}
	q.relayout = t.layout
	t.query = q
	t.SetKeymap(km)
	return t
}

// SetLanguage tells the editor which dialect to colour (a Chroma lexer name).
func (t *Tab) SetLanguage(name string) {
	if t.query != nil && name != "" {
		t.query.editor.SetLanguage(name)
		t.query.lang = name
	}
}

// IsQuery reports whether the tab is a query tab.
func (t *Tab) IsQuery() bool { return t.query != nil }

// ConnIndex is the connection the tab belongs to (ok false when it has none).
func (t *Tab) ConnIndex() (int, bool) {
	switch {
	case t.query != nil:
		return t.query.conn, true
	case t.hasKey:
		return t.key.Conn, true
	}
	return 0, false
}

// FocusEditor gives the keyboard to the editor of a query tab (a data tab has none).
func (t *Tab) FocusEditor() {
	if t.query != nil {
		t.query.setFocus(true)
	}
}

// EditorFocused reports whether the tab's editor has the keyboard.
func (t *Tab) EditorFocused() bool { return t.query != nil && t.query.editorFocus }

// Text is what is typed in the editor.
func (t *Tab) Text() string {
	if t.query == nil {
		return ""
	}
	return t.query.editor.Value()
}

// SetText replaces what is in the editor.
func (t *Tab) SetText(s string) {
	if t.query != nil {
		t.query.editor.SetValue(s)
	}
}

// Running reports whether a query is on its way.
func (t *Tab) Running() bool { return t.query != nil && t.query.running }

// setFocus chooses between the editor and the results for the keyboard.
func (q *queryState) setFocus(editor bool) {
	if editor != q.editorFocus && q.maxed != 0 {
		// The enlarged pane follows the keyboard, so the one you are in stays big.
		q.maxed = maxResults
		if editor {
			q.maxed = maxEditor
		}
		if q.relayout != nil {
			defer q.relayout()
		}
	}
	q.editorFocus = editor
	q.syncEditor(q.active)
}

// syncEditor shows the editor's cursor only while the editor really has the keyboard:
// it is the editor's pane of the tab, and the bench itself has the keyboard (not the
// sidebar, not a pop-up).
func (q *queryState) syncEditor(benchFocused bool) {
	q.active = benchFocused
	q.editor.SetFocused(benchFocused && q.editorFocus)
}

// EditorCursor reports whether the editor is drawing its cursor.
func (t *Tab) EditorCursor() bool { return t.query != nil && t.query.editor.Focused() }

// EditorCursorCell is where the editor's cursor is on screen, and whether it is a bar
// (Insert mode) or a block. ok is false when the editor is not showing a cursor.
func (t *Tab) EditorCursorCell() (x, y int, bar, ok bool) {
	q := t.query
	if q == nil || !q.editor.Focused() {
		return 0, 0, false, false
	}
	cx, cy, vis := q.editor.CursorCell()
	if !vis || cy >= q.editorR.Dy() {
		return 0, 0, false, false
	}
	return q.editorR.Min.X + cx, q.editorR.Min.Y + cy, q.editor.BarCursor(), true
}

// EditorInsert reports whether the editor has the keyboard and is in Insert mode. In
// Normal mode ctrl+w is the shell's (close the tab), as in Neovim it is the window
// command; in Insert mode it deletes a word.
func (t *Tab) EditorInsert() bool {
	return t.EditorFocused() && t.query.editor.Typing()
}

// ResultRows is how many rows the results pane has (0 for a tab with no editor).
func (t *Tab) ResultRows() int {
	if t.query == nil {
		return 0
	}
	return t.query.resultR.Dy()
}

// EditorRect is where the editor is on screen.
func (t *Tab) EditorRect() image.Rectangle {
	if t.query == nil {
		return image.Rectangle{}
	}
	return t.query.editorR
}

// EditorPos is the editor's cursor: its line and the rune index in it.
func (t *Tab) EditorPos() (row, col int) {
	if t.query == nil {
		return 0, 0
	}
	c := t.query.editor.Cursor()
	return c.Row, c.Col
}

// EditorMode is "NORMAL" or "INSERT" (empty for a tab with no editor).
func (t *Tab) EditorMode() string {
	if t.query == nil {
		return ""
	}
	return t.query.editor.Mode().Name()
}

// layoutQuery divides the content area: the editor on top, a rule, the results below.
func (t *Tab) layoutQuery() {
	q, a := t.query, t.area
	h := a.Dy()
	edH := q.editorRows(h)
	q.editorR = image.Rect(a.Min.X, a.Min.Y, a.Max.X, a.Min.Y+edH)
	q.ruleY = a.Min.Y + edH
	q.resultR = image.Rect(a.Min.X, min(q.ruleY+1, a.Max.Y), a.Max.X, a.Max.Y)
	q.editor.SetSize(a.Dx(), edH)
}

// editorRows is how tall the editor is in a tab h rows high (the rule takes one row).
func (q *queryState) editorRows(h int) int {
	total := h - 1
	edH := max(min(h*45/100, h-2), 1) // the default share
	if q.edRows > 0 {
		edH = q.edRows
	}
	if q.maxed != 0 {
		other := max(minPaneRows, total*(100-maxedShare)/100)
		if q.maxed == maxEditor {
			edH = total - other
		} else {
			edH = other
		}
	}
	if total >= 2*minPaneRows {
		return min(max(edH, minPaneRows), total-minPaneRows)
	}
	return min(max(edH, 1), max(total-1, 1))
}

// setEditorRows puts the divider so that the editor is n rows tall, leaving a maximized
// state (the user is choosing a size now).
func (t *Tab) setEditorRows(n int) {
	t.query.edRows, t.query.maxed = n, 0
	t.layout()
}

// ResizeQuery makes the focused pane of a query tab bigger (d > 0) or smaller by d rows,
// or puts the split back (reset). It reports whether it was a query tab that this applies
// to: with the JSON viewer open and the results focused, the keys are the viewer's width.
func (t *Tab) ResizeQuery(d int, reset bool) bool {
	q := t.query
	if q == nil || (!q.editorFocus && t.viewerShown()) {
		return false
	}
	if reset {
		q.edRows, q.maxed = 0, 0
		t.layout()
		return true
	}
	cur := q.editorR.Dy()
	if q.editorFocus {
		t.setEditorRows(cur + d)
	} else {
		t.setEditorRows(cur - d)
	}
	return true
}

// ToggleMaximize makes the focused pane take most of the tab (the other stays in view,
// small, so it is clear it is still there), or gives the space back.
func (t *Tab) ToggleMaximize() {
	q := t.query
	if q == nil {
		return
	}
	want := maxResults
	if q.editorFocus {
		want = maxEditor
	}
	if q.maxed == want {
		q.maxed = 0
	} else {
		q.maxed = want
	}
	t.layout()
}

// dataArea is where the table (and the JSON viewer beside it) goes: all the content
// area for an ordinary tab, the part below the editor for a query tab.
func (t *Tab) dataArea() image.Rectangle {
	if t.query != nil {
		return t.query.resultR
	}
	return t.area
}

// ---- running ---------------------------------------------------------------------------

// runQuery sends the editor's text to the connection.
func (t *Tab) runQuery() tea.Cmd {
	q := t.query
	text := strings.TrimSpace(q.editor.Value())
	switch {
	case q.running:
		return nil
	case text == "":
		t.status = "nothing to run: type a query first"
		return nil
	}
	if verb := destructive(text); q.protected && verb != "" && q.confirm != text {
		q.confirm = text
		t.status = "protected workspace: this has " + verb + " in it · " + t.keys.Short(keymap.QueryRun) + " again to run it"
		return nil
	}
	q.confirm = ""
	ctx, cancel := context.WithCancel(context.Background())
	q.cancel, q.running, q.err = cancel, true, nil
	id, run := q.id, q.run
	return func() tea.Msg {
		start := time.Now()
		res, err := run(ctx, text)
		if res.Elapsed == 0 {
			res.Elapsed = time.Since(start)
		}
		return queryDone{id: id, res: res, err: err}
	}
}

// noSort is a result that was cut: sorting the part that was kept would not be the
// sort of the result, so no sort arrows are offered.
type noSort struct{ source.Source }

func (n noSort) Caps() source.Caps {
	c := n.Source.Caps()
	c.MaxSortKeys = 0
	return c
}

// gotQuery takes the answer of a run.
func (t *Tab) gotQuery(m queryDone) tea.Cmd {
	q := t.query
	if m.id != q.id {
		return nil // another query tab's
	}
	if q.cancel != nil {
		q.cancel()
	}
	q.running, q.ran, q.cancel = false, true, nil
	if m.err != nil {
		q.shown, q.res = false, source.QueryResult{}
		if errors.Is(m.err, context.Canceled) {
			q.err = errors.New("cancelled")
		} else {
			q.err = m.err
		}
		return nil
	}
	q.err, q.res = nil, m.res
	if !m.res.HasRows() {
		q.shown = false
		return nil
	}
	var src source.Source = memory.New(source.Schema{Columns: m.res.Columns, KeyCol: -1}, m.res.Rows)
	if m.res.Truncated {
		src = noSort{src}
	}
	t.attach(src)
	q.shown = true
	t.layout()
	return t.win.Init()
}

// cancelQuery stops a query that is running.
func (t *Tab) cancelQuery() {
	if q := t.query; q != nil && q.cancel != nil {
		q.cancel()
	}
}

// queryKey handles a key in a query tab. It reports whether it used it.
func (t *Tab) queryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	q := t.query
	if !t.keys.Is(keymap.QueryRun, msg) {
		q.confirm = "" // any other key answers "no"
	}
	switch {
	case t.keys.Is(keymap.QueryRun, msg):
		return t.runQuery(), true
	case t.keys.Is(keymap.QueryFormat, msg):
		// Saved as it is at once, so that nothing waits on the formatter.
		return tea.Batch(saveRequest(q.id, false), t.formatQuery(true)), true
	case t.keys.Is(keymap.QueryEditor, msg):
		q.setFocus(true)
		return nil, true
	case t.keys.Is(keymap.QueryResults, msg):
		if q.shown {
			q.setFocus(false)
		}
		return nil, true
	case t.keys.Is(keymap.QueryMaximize, msg):
		t.ToggleMaximize()
		return nil, true
	case msg.String() == "esc" && q.running:
		t.cancelQuery()
		return nil, true
	case q.editorFocus:
		cmd := q.editor.Update(msg)
		if q.editor.TakeFormat() {
			cmd = tea.Batch(cmd, t.formatQuery(false))
		}
		return cmd, true
	}
	return nil, false
}

// queryPaste puts pasted text into the editor.
func (t *Tab) queryPaste(msg tea.PasteMsg) tea.Cmd {
	if t.query == nil || !t.query.editorFocus {
		return nil
	}
	return t.query.editor.Update(msg)
}

// paste puts pasted text where the tab is taking text: its query editor, the filter box
// under the table (a data tab's or a query result's) or the JSON viewer's search box.
func (t *Tab) paste(msg tea.PasteMsg) tea.Cmd {
	text := msg.Content
	switch {
	case t.query != nil && t.query.editorFocus:
		return t.query.editor.Update(msg)
	case t.editing:
		t.filterIn.Insert(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text))
		t.setFilter(t.filterIn.Value())
		return t.Prefetch()
	case t.ViewerFocused() && t.viewer.Editing():
		t.viewer = t.viewer.Paste(text)
	}
	return nil
}

// queryMouse handles the mouse on the divider between the editor and the results: a
// click starts a drag (a double click puts the split back), motion with the button
// held moves it, release ends it. It reports whether it consumed the event.
func (t *Tab) queryMouse(msg tea.MouseMsg) bool {
	q := t.query
	m := msg.Mouse()
	onRule := m.Y == q.ruleY && m.X >= t.area.Min.X && m.X < t.area.Max.X
	switch ev := msg.(type) {
	case tea.MouseClickMsg:
		if ev.Button != tea.MouseLeft || !onRule {
			return false
		}
		now := t.now()
		if now.Sub(q.lastDivClick) < doubleClick {
			q.edRows, q.maxed, q.dragDiv, q.lastDivClick = 0, 0, false, time.Time{}
			t.layout()
			return true
		}
		q.lastDivClick, q.dragDiv = now, true
		return true
	case tea.MouseMotionMsg:
		if q.dragDiv {
			if ev.Button != tea.MouseLeft { // released outside the window
				q.dragDiv = false
				return false
			}
			t.setEditorRows(ev.Y - t.area.Min.Y)
			return true
		}
		q.divHot = onRule
	case tea.MouseReleaseMsg:
		if q.dragDiv {
			q.dragDiv = false
			return true
		}
	}
	return false
}

// queryClick moves the keyboard to the part of the tab that was clicked.
func (t *Tab) queryClick(x, y int) {
	q := t.query
	q.confirm = ""
	switch p := image.Pt(x, y); {
	case p.In(q.editorR):
		q.setFocus(true)
		q.editor.Click(x-q.editorR.Min.X, y-q.editorR.Min.Y)
	case p.In(q.resultR) && q.shown:
		q.setFocus(false)
	}
}

// ---- the label --------------------------------------------------------------------------

// queryLabel is what the footer says in a query tab, when it has something of its own
// to say (ok false: the usual row count is right).
func (t *Tab) queryLabel() (text string, style lipgloss.Style, ok bool) {
	q := t.query
	switch {
	case q.running:
		return "running…  (esc cancels)", warn, true
	case q.err != nil:
		return "error: " + q.err.Error(), warn, true
	case q.ran && !q.shown:
		return fmt.Sprintf("%s  ·  %s", orOK(q.res.Tag), elapsed(q.res.Elapsed)), keyStyle, true
	case !q.ran:
		return "", dim, true
	}
	return "", dim, false
}

// querySuffix is added to the row count of a result: how long it took, and whether
// the rows were cut.
func (t *Tab) querySuffix() string {
	q := t.query
	if q == nil || !q.shown {
		return ""
	}
	s := "  ·  " + elapsed(q.res.Elapsed)
	if q.res.Truncated {
		s += fmt.Sprintf("  ·  only the first %s rows are kept", commas(len(q.res.Rows)))
	}
	return s
}

func orOK(tag string) string {
	if tag == "" {
		return "OK"
	}
	return tag
}

func elapsed(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return "<1 ms"
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// ---- drawing ------------------------------------------------------------------------------

var (
	ruleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#1E4951"))
	ruleHot    = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1"))
	ruleDrag   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB454"))
	chipStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")).Background(theme.Raised)
	hintLabel  = lipgloss.NewStyle().Foreground(lipgloss.Color("#657B83"))
	resultNote = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1"))
)

// editorBG is the editor's own background. Lines the editor draws a few cells short
// are filled with it, not with plain spaces (which would show the app's darker colour).
var editorBG = lipgloss.NewStyle().Background(theme.Content)

// padStyled pads a line with spaces in the given style up to width.
func padStyled(line string, width int, st lipgloss.Style) string {
	if d := width - ansi.StringWidth(line); d > 0 {
		return line + st.Render(strings.Repeat(" ", d))
	}
	return line
}

// queryLines draws the content of a query tab: exactly h lines of w cells.
func (t *Tab) queryLines(w, h int) []string {
	q := t.query
	out := make([]string, 0, h)
	edH := min(q.editorR.Dy(), h)
	ed := strings.Split(q.editor.View(), "\n")
	for i := 0; i < edH; i++ {
		l := ""
		if i < len(ed) {
			l = ed[i]
		}
		out = append(out, padStyled(ansi.Truncate(l, w, ""), w, editorBG))
	}
	if len(out) < h {
		rule := ruleStyle
		switch {
		case q.dragDiv:
			rule = ruleDrag
		case q.divHot:
			rule = ruleHot
		}
		out = append(out, rule.Render(strings.Repeat("─", w)))
	}
	rest := h - len(out)
	if rest <= 0 {
		return out[:h]
	}
	var below []string
	switch {
	case q.err != nil:
		below = t.messageLines(w, rest, q.err.Error(), warn)
	case q.shown:
		below = t.dataLines(w, rest)
	case q.ran:
		below = t.messageLines(w, rest, orOK(q.res.Tag), resultNote)
	default:
		below = t.commandList(w, rest)
	}
	return append(out, below...)
}

// messageLines centres a message (wrapped to fit) in a block of h lines.
func (t *Tab) messageLines(w, h int, msg string, st lipgloss.Style) []string {
	lines := make([]string, h)
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	inner := max(w-4, 8)
	wrapped := strings.Split(ansi.Wrap(msg, inner, ""), "\n")
	if len(wrapped) > h {
		wrapped = wrapped[:h]
	}
	top := max((h-len(wrapped))/2, 0)
	for i, l := range wrapped {
		l = ansi.Truncate(l, w, "…")
		pad := max((w-ansi.StringWidth(l))/2, 0)
		lines[top+i] = padTo(strings.Repeat(" ", pad)+st.Render(l), w)
	}
	return lines
}

// commandList is what the results area says before anything has been run: the few
// keys that matter, one to a line, in the middle.
func (t *Tab) commandList(w, h int) []string {
	type row struct{ label, id string }
	rows := []row{{"Run query", keymap.QueryRun}, {"New query tab", keymap.NewQuery}, {"Close tab", keymap.CloseTab}}
	const labelW = 14
	keysOf := func(id string) string {
		var chips []string
		for _, k := range t.keys.Keys(id) {
			if id == keymap.CloseTab && k == "ctrl+w" {
				continue // in the editor ctrl+w deletes a word; the list is read there
			}
			chips = append(chips, chipStyle.Render(" "+k+" "))
		}
		return strings.Join(chips, " ")
	}
	blockW := 0
	var cells [][2]string
	for _, r := range rows {
		k := keysOf(r.id)
		cells = append(cells, [2]string{r.label, k})
		blockW = max(blockW, labelW+2+ansi.StringWidth(k))
	}
	lines := make([]string, h)
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	top := max((h-len(cells))/2, 0)
	left := max((w-blockW)/2, 0)
	for i, c := range cells {
		if top+i >= h {
			break
		}
		label := strings.Repeat(" ", max(labelW-ansi.StringWidth(c[0]), 0)) + hintLabel.Render(c[0])
		line := strings.Repeat(" ", left) + label + "  " + c[1]
		lines[top+i] = padTo(ansi.Truncate(line, w, ""), w)
	}
	return lines
}

// SetCandidates gives a query tab's editor the table and column names to complete.
func (t *Tab) SetCandidates(c []editor.Candidate) {
	if t.query != nil {
		t.query.editor.SetCandidates(c)
	}
}

// columnNames are the columns of a data tab's source (nil for a query tab).
func (t *Tab) columnNames() []string {
	if t.query != nil {
		return nil
	}
	var out []string
	for _, c := range t.schema.Columns {
		out = append(out, c.Name)
	}
	return out
}

// EditorWantsKey reports whether the active tab's editor takes this ctrl key itself
// (ctrl+n and ctrl+p while its completion popup is open).
func (t *Tab) EditorWantsKey(msg tea.KeyPressMsg) bool {
	return t.query != nil && t.query.editorFocus && t.query.editor.WantsKey(msg)
}
