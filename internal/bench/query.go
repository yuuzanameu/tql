package bench

import (
	"context"
	"errors"
	"fmt"
	"image"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/keymap"
	"tql/internal/source"
	"tql/internal/source/memory"
	"tql/internal/theme"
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
	conn     int    // the connection this tab queries (its index in the app's list)
	connName string // and its name, as the tab says it
	run      RunFunc
	id       int

	editor      textarea.Model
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
}

// NewQueryTab opens an editor on a connection. title is what the tab says.
func NewQueryTab(conn int, connName string, run RunFunc, pageSize int, km keymap.Map) *Tab {
	t := NewTab("query · "+connName, memory.New(source.Schema{KeyCol: -1}, nil), pageSize)
	q := &queryState{conn: conn, connName: connName, run: run, id: int(nextQueryID.Add(1)), editorFocus: true}
	q.editor = newEditor()
	q.editor.Focus()
	t.query = q
	t.SetKeymap(km)
	return t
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

func newEditor() textarea.Model {
	ta := textarea.New()
	ta.Prompt = ""
	ta.ShowLineNumbers = true
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.MaxWidth = 0
	bg := lipgloss.NewStyle().Background(theme.Content)
	st := textarea.StyleState{
		Base:             bg,
		Text:             bg.Foreground(lipgloss.Color("#B5C0C0")),
		LineNumber:       bg.Foreground(lipgloss.Color("#3F6671")),
		CursorLineNumber: bg.Foreground(lipgloss.Color("#93A1A1")),
		CursorLine:       bg,
		EndOfBuffer:      bg.Foreground(lipgloss.Color("#3F6671")),
		Placeholder:      bg.Foreground(lipgloss.Color("#3F6671")),
		Prompt:           bg,
		Selection:        lipgloss.NewStyle().Background(lipgloss.Color("#1E4951")).Foreground(lipgloss.Color("#EEE8D5")),
	}
	ta.SetStyles(textarea.Styles{
		Focused: st,
		Blurred: st,
		Cursor:  textarea.CursorStyle{Color: lipgloss.Color("#FFB454"), Shape: tea.CursorBlock, Blink: false},
	})
	ta.SetVirtualCursor(true)
	return ta
}

// setFocus chooses between the editor and the results for the keyboard.
func (q *queryState) setFocus(editor bool) {
	q.editorFocus = editor
	q.syncEditor(q.active)
}

// syncEditor shows the editor's cursor only while the editor really has the keyboard:
// it is the editor's pane of the tab, and the bench itself has the keyboard (not the
// sidebar, not a pop-up).
func (q *queryState) syncEditor(benchFocused bool) {
	q.active = benchFocused
	if benchFocused && q.editorFocus {
		q.editor.Focus()
	} else {
		q.editor.Blur()
	}
}

// EditorCursor reports whether the editor is drawing its cursor.
func (t *Tab) EditorCursor() bool { return t.query != nil && t.query.editor.Focused() }

// layoutQuery divides the content area: the editor on top, a rule, the results below.
func (t *Tab) layoutQuery() {
	q, a := t.query, t.area
	h := a.Dy()
	edH := max(min(h*45/100, h-2), 1)
	q.editorR = image.Rect(a.Min.X, a.Min.Y, a.Max.X, a.Min.Y+edH)
	q.ruleY = a.Min.Y + edH
	q.resultR = image.Rect(a.Min.X, min(q.ruleY+1, a.Max.Y), a.Max.X, a.Max.Y)
	q.editor.SetWidth(max(a.Dx(), 1))
	q.editor.SetHeight(max(edH, 1))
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
	switch {
	case t.keys.Is(keymap.QueryRun, msg):
		return t.runQuery(), true
	case t.keys.Is(keymap.QueryEditor, msg):
		q.setFocus(true)
		return nil, true
	case t.keys.Is(keymap.QueryResults, msg):
		if q.shown {
			q.setFocus(false)
		}
		return nil, true
	case msg.String() == "esc" && q.running:
		t.cancelQuery()
		return nil, true
	case q.editorFocus:
		var cmd tea.Cmd
		q.editor, cmd = q.editor.Update(msg)
		return cmd, true
	}
	return nil, false
}

// queryPaste puts pasted text into the editor.
func (t *Tab) queryPaste(msg tea.PasteMsg) tea.Cmd {
	if t.query == nil || !t.query.editorFocus {
		return nil
	}
	var cmd tea.Cmd
	t.query.editor, cmd = t.query.editor.Update(msg)
	return cmd
}

// queryClick moves the keyboard to the part of the tab that was clicked.
func (t *Tab) queryClick(x, y int) {
	q := t.query
	switch p := image.Pt(x, y); {
	case p.In(q.editorR):
		q.setFocus(true)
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
	chipStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")).Background(theme.Raised)
	hintLabel  = lipgloss.NewStyle().Foreground(lipgloss.Color("#657B83"))
	resultNote = lipgloss.NewStyle().Foreground(lipgloss.Color("#93A1A1"))
)

// editorBG is the editor's own background. Lines the editor draws a few cells short
// are filled with it, not with plain spaces (which would show the app's darker colour).
var editorBG = lipgloss.NewStyle().Background(theme.Content)

// plainTail matches spaces at the end of a line that follow a style reset: cells the
// editor widget left unstyled (it draws its rows past the text a few cells short, and
// the rest is plain), which the screen would fill with the app's darker default.
var plainTail = regexp.MustCompile("\x1b\\[m( +)((?:\x1b\\[m)*)$")

// paintTail repaints such cells in the editor's own colour.
func paintTail(line string) string {
	m := plainTail.FindStringSubmatchIndex(line)
	if m == nil {
		return line
	}
	n := m[3] - m[2]
	return line[:m[0]] + "\x1b[m" + editorBG.Render(strings.Repeat(" ", n)) + line[m[4]:m[5]]
}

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
		out = append(out, padStyled(paintTail(ansi.Truncate(l, w, "")), w, editorBG))
	}
	if len(out) < h {
		out = append(out, ruleStyle.Render(strings.Repeat("─", w)))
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
