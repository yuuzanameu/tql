// Package schemaview shows what a source says about the shape of one object: a strip
// of sub-tabs (Columns, later Indexes, Relations, Triggers) over a read-only grid.
// The strip and the grid are the same for every kind of source; what a section's
// headings and rows are comes from the source (see source.Describer).
package schemaview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/keymap"
	"github.com/yuuzanameu/tql/internal/source"
	"github.com/yuuzanameu/tql/internal/table"
	"github.com/yuuzanameu/tql/internal/theme"
)

// State says whether there is anything to show yet.
type State int

const (
	Loading State = iota
	Ready
	Failed
)

const (
	headerRows = 2 // the strip and the rule under it
	maxColW    = 48
	minColW    = 6
)

var (
	base     = lipgloss.NewStyle().Background(theme.Content)
	tabIdle  = base.Foreground(lipgloss.Color("#657B83"))
	tabHover = base.Foreground(lipgloss.Color("#B5C0C0"))
	tabOn    = base.Bold(true).Underline(true).Foreground(lipgloss.Color("#FFD479"))
	rule     = base.Foreground(lipgloss.Color("#1E4951"))
	note     = base.Foreground(lipgloss.Color("#657B83"))
	warn     = base.Foreground(lipgloss.Color("#E5A15B"))
)

// data is a section's rows as the table reads them.
type data struct{ rows [][]table.Cell }

func (d *data) Len() (int, bool)      { return len(d.rows), true }
func (d *data) Want(int, int) tea.Cmd { return nil }
func (d *data) Row(i int) ([]table.Cell, bool) {
	if i < 0 || i >= len(d.rows) {
		return nil, false
	}
	return d.rows[i], true
}

// Model is the schema view.
type Model struct {
	rect  image.Rectangle
	state State
	err   error

	sections []source.Section
	tables   []table.Model
	active   int
	hover    int // the sub-tab under the pointer, or -1
	keys     keymap.Map
}

// New returns a view that is waiting for its structure.
func New(km keymap.Map) Model { return Model{hover: -1, keys: km} }

// SetKeymap changes what the table's keys do.
func (m *Model) SetKeymap(km keymap.Map) {
	m.keys = km
	for i := range m.tables {
		m.tables[i].KeyMap = table.KeyMapFor(km)
	}
}

// SetRect places the view on screen.
func (m *Model) SetRect(r image.Rectangle) {
	m.rect = r
	m.place()
}

func (m *Model) place() {
	body := image.Rect(m.rect.Min.X, m.rect.Min.Y+headerRows, m.rect.Max.X, m.rect.Max.Y)
	for i := range m.tables {
		m.tables[i].SetSize(body.Dx(), body.Dy())
		m.tables[i].SetOrigin(body.Min.X, body.Min.Y)
	}
}

// SetLoading says the structure is on its way.
func (m *Model) SetLoading() { m.state, m.err = Loading, nil }

// SetError says it could not be read.
func (m *Model) SetError(err error) { m.state, m.err = Failed, err }

// State is where the view is.
func (m Model) State() State { return m.state }

// Err is why the structure could not be read.
func (m Model) Err() error { return m.err }

// SetStructure shows what the source said. The sub-tab the user was on stays when
// it is still there.
func (m *Model) SetStructure(st source.Structure) {
	keep := ""
	if m.active < len(m.sections) {
		keep = m.sections[m.active].Name
	}
	m.sections, m.tables, m.active = st.Sections, make([]table.Model, len(st.Sections)), 0
	for i, sec := range st.Sections {
		m.tables[i] = build(sec, m.keys)
		if sec.Name == keep {
			m.active = i
		}
	}
	m.state, m.err = Ready, nil
	m.place()
}

func build(sec source.Section, km keymap.Map) table.Model {
	d := &data{rows: make([][]table.Cell, len(sec.Rows))}
	plain := make([][]string, len(sec.Rows))
	for i, r := range sec.Rows {
		d.rows[i] = make([]table.Cell, len(r))
		plain[i] = make([]string, len(r))
		for j, v := range r {
			d.rows[i][j] = table.Cell{Text: v.Text, Null: v.Null}
			if v.Null {
				plain[i][j] = "(NULL)"
			} else {
				plain[i][j] = v.Text
			}
		}
	}
	cols := make([]table.Column, len(sec.Columns))
	for i, name := range sec.Columns {
		cols[i] = table.Column{Title: name}
	}
	t := table.New(table.WithData(d))
	t.KeyMap = table.KeyMapFor(km)
	t.SetColumns(table.FitColumns(cols, plain, minColW, maxColW))
	return t
}

// Summary is the footer's text: how many columns there are.
func (m Model) Summary() string {
	switch m.state {
	case Loading:
		return "loading the structure…"
	case Failed:
		return "error: " + m.err.Error() + "  (r: retry)"
	}
	if m.active >= len(m.sections) {
		return ""
	}
	sec := m.sections[m.active]
	plural := strings.ToLower(sec.Name)
	if n := len(sec.Rows); n != 1 {
		return fmt.Sprintf("%d %s", n, plural)
	}
	return "1 " + singular(plural)
}

// singular turns a section's name ("columns", "indexes", "relations") into the noun
// for one of them.
func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies"):
		return strings.TrimSuffix(s, "ies") + "y"
	case strings.HasSuffix(s, "xes"), strings.HasSuffix(s, "ches"), strings.HasSuffix(s, "sses"):
		return strings.TrimSuffix(s, "es")
	}
	return strings.TrimSuffix(s, "s")
}

// Selecting reports whether the grid has a selection that esc should end first.
func (m Model) Selecting() bool {
	if m.state != Ready || m.active >= len(m.tables) {
		return false
	}
	_, col := m.tables[m.active].SelectedColumn()
	return m.tables[m.active].Selecting() || col
}

// ---- the strip ---------------------------------------------------------------------

func (m Model) stripSpans() []image.Rectangle {
	var out []image.Rectangle
	x := m.rect.Min.X + 2
	for _, s := range m.sections {
		w := ansi.StringWidth(s.Name)
		out = append(out, image.Rect(x, m.rect.Min.Y, x+w, m.rect.Min.Y+1))
		x += w + 3
	}
	return out
}

func (m Model) tabAt(x, y int) int {
	for i, r := range m.stripSpans() {
		if image.Pt(x, y).In(r.Inset(-1)) {
			return i
		}
	}
	return -1
}

func (m *Model) step(d int) {
	if n := len(m.sections); n > 1 {
		m.active = (m.active + d + n) % n
	}
}

// ---- updates -----------------------------------------------------------------------

// Update handles keys and the mouse. Keys that are not the view's own go to the grid.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if m.state != Ready || m.active >= len(m.tables) {
		return m, nil
	}
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		switch {
		case m.keys.Is(keymap.SchemaNext, ev):
			m.step(1)
			return m, nil
		case m.keys.Is(keymap.SchemaPrev, ev):
			m.step(-1)
			return m, nil
		}
	case tea.MouseMotionMsg:
		m.hover = m.tabAt(ev.X, ev.Y)
	case tea.MouseClickMsg:
		if ev.Button == tea.MouseLeft {
			if i := m.tabAt(ev.X, ev.Y); i >= 0 {
				m.active = i
				return m, nil
			}
		}
	}
	var cmd tea.Cmd
	m.tables[m.active], cmd = m.tables[m.active].Update(msg)
	return m, cmd
}

// ---- copying ------------------------------------------------------------------------

// Yank turns a copy request from the grid into text: a cell's text, or rows as JSON
// objects keyed by the headings.
func (m Model) Yank(msg table.YankMsg) (text, what string, ok bool) {
	if m.state != Ready || m.active >= len(m.sections) {
		return "", "", false
	}
	sec := m.sections[m.active]
	cell := func(r, c int) string {
		if r < 0 || r >= len(sec.Rows) || c < 0 || c >= len(sec.Rows[r]) || sec.Rows[r][c].Null {
			return ""
		}
		return sec.Rows[r][c].Text
	}
	if msg.Kind == table.YankCell {
		return cell(msg.Rows[0], msg.Cols[0]), "cell", true
	}
	var objs []string
	for r := msg.Rows[0]; r <= msg.Rows[1] && r < len(sec.Rows); r++ {
		objs = append(objs, "  "+object(sec, r, msg.Cols))
	}
	if len(objs) == 0 {
		return "", "", false
	}
	if msg.Kind == table.YankRow {
		return object(sec, msg.Rows[0], msg.Cols), "row", true
	}
	return "[\n" + strings.Join(objs, ",\n") + "\n]", fmt.Sprintf("%d rows", len(objs)), true
}

// object writes row r's columns as one JSON object, in column order; NULL is null.
func object(sec source.Section, r int, cols [2]int) string {
	var b strings.Builder
	b.WriteString("{")
	first := true
	for c := cols[0]; c <= cols[1] && c < len(sec.Columns); c++ {
		if !first {
			b.WriteString(", ")
		}
		first = false
		b.WriteString(jsonString(sec.Columns[c]) + ": ")
		switch v := sec.Rows[r][c]; {
		case v.Null:
			b.WriteString("null")
		default:
			b.WriteString(jsonString(v.Text))
		}
	}
	b.WriteString("}")
	return b.String()
}

func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimRight(buf.String(), "\n")
}

// ---- drawing -----------------------------------------------------------------------------

func fill(s string, w int) string {
	if d := w - ansi.StringWidth(s); d > 0 {
		return s + base.Render(strings.Repeat(" ", d))
	}
	return ansi.Truncate(s, w, "")
}

// View draws exactly the view's rectangle.
func (m Model) View() string {
	w, h := m.rect.Dx(), m.rect.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	lines := make([]string, h)
	blank := base.Render(strings.Repeat(" ", w))
	for i := range lines {
		lines[i] = blank
	}
	message := func(text string, st lipgloss.Style) {
		row := min(headerRows+(h-headerRows)/2, h-1)
		text = ansi.Truncate(text, max(w-2, 1), "…")
		pad := max((w-ansi.StringWidth(text))/2, 0)
		lines[row] = fill(base.Render(strings.Repeat(" ", pad))+st.Render(text), w)
	}
	// The strip.
	var strip strings.Builder
	strip.WriteString(base.Render("  "))
	for i, s := range m.sections {
		st := tabIdle
		switch {
		case i == m.active:
			st = tabOn
		case i == m.hover:
			st = tabHover
		}
		strip.WriteString(st.Render(s.Name) + base.Render("   "))
	}
	lines[0] = fill(strip.String(), w)
	if h > 1 {
		lines[1] = rule.Render(strings.Repeat("─", w))
	}
	switch m.state {
	case Loading:
		message("loading the structure…", note)
	case Failed:
		message("error: "+m.err.Error()+"  (r: retry)", warn)
	default:
		if m.active < len(m.tables) {
			for i, l := range strings.Split(m.tables[m.active].View(), "\n") {
				if headerRows+i >= h {
					break
				}
				lines[headerRows+i] = fill(l, w)
			}
		}
	}
	return strings.Join(lines, "\n")
}
