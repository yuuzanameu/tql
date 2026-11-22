// Package connform is the pop-up for adding, editing and removing a connection.
// It only collects settings: it validates a file path and format, builds the
// connection and tells the shell what was asked for (SaveMsg, RemoveMsg,
// CancelMsg). Nothing is written to disk: connections last for the session.
package connform

import (
	"errors"
	"image"
	"io/fs"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"tql/internal/connection"
	"tql/internal/source/memory"
	"tql/internal/theme"
)

// SaveMsg asks the shell to add a connection (Index -1) or replace one.
type SaveMsg struct {
	Index int
	Conn  connection.Connection
}

// RemoveMsg asks the shell to remove a connection.
type RemoveMsg struct{ Index int }

// CancelMsg closes the form and throws away what was typed (the Cancel button).
type CancelMsg struct{}

// HideMsg closes the form but keeps what was typed, to come back to (esc).
type HideMsg struct{}

const (
	maxBoxW  = 60
	padX     = 2
	padY     = 1
	labelW   = 9 // "Format   "
	maxInput = 400
)

var formats = []struct{ label, value string }{{"auto", ""}, {"csv", "csv"}, {"json", "json"}}

var (
	panel    = lipgloss.NewStyle().Background(theme.Chrome)
	titleSty = panel.Bold(true).Foreground(lipgloss.Color("#FFD479"))
	label    = panel.Foreground(lipgloss.Color("#657B83"))
	valueSty = panel.Foreground(lipgloss.Color("#B5C0C0"))
	errSty   = panel.Foreground(lipgloss.Color("#E5A15B"))
	hintSty  = panel.Foreground(lipgloss.Color("#3F6671"))
	buttonSt = lipgloss.NewStyle().Foreground(lipgloss.Color("#B5C0C0")).Background(theme.Raised)
	primary  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFE08A")).Background(theme.Raised)
	danger   = lipgloss.NewStyle().Foreground(lipgloss.Color("#E5A15B")).Background(theme.Raised)
	hotSt    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#002B36")).Background(lipgloss.Color("#FFB454"))
)

type action int

const (
	none action = iota
	save
	remove
	cancel
	fmtAuto // fmtAuto + i selects formats[i]
)

type hit struct {
	rect image.Rectangle // in screen coordinates
	act  action
}

// Model is the form.
type Model struct {
	index    int // the connection being edited, or -1 when adding
	readOnly bool
	path     textinput.Model
	format   int // index into formats
	err      string
	origin   image.Point // the box's top-left corner on screen
	hover    action
	width    int // the box's width: the standard one, or less on a narrow terminal
}

// NewAdd returns an empty form.
func NewAdd() Model { return newModel(-1, "", "", false) }

// NewEdit returns the form for connection i, filled in with its settings. A
// connection without editable settings (the generated rows) gets a read-only form
// that can still remove it.
func NewEdit(i int, c connection.Connection) Model {
	if e, ok := c.(connection.Editable); ok {
		path, format := e.Settings()
		return newModel(i, path, format, false)
	}
	m := newModel(i, "", "", true)
	m.err = c.Name() + " has no settings to edit"
	return m
}

func newModel(index int, path, format string, readOnly bool) Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "path to a .csv or .json file"
	in.CharLimit = maxInput
	st := in.Styles()
	st.Focused.Text = valueSty
	st.Focused.Placeholder = hintSty
	st.Blurred = st.Focused
	in.SetStyles(st)
	in.SetValue(path)
	in.CursorEnd()
	in.Focus()
	m := Model{index: index, readOnly: readOnly, path: in, width: maxBoxW}
	for i, f := range formats {
		if f.value == format {
			m.format = i
		}
	}
	return m
}

// Adding reports whether the form is for a new connection.
func (m Model) Adding() bool { return m.index < 0 }

// Path and Format are the current field values (for tests).
func (m Model) Path() string   { return m.path.Value() }
func (m Model) Format() string { return formats[m.format].value }

// Err is the problem currently shown, if any.
func (m Model) Err() string { return m.err }

// SetOrigin places the box's top-left corner on screen, which is how mouse
// positions are mapped onto its buttons.
func (m *Model) SetOrigin(x, y int) { m.origin = image.Pt(x, y) }

// Size is the box's width and height in cells.
func (m Model) Size() (w, h int) { return m.width, len(m.body()) + 2 + 2*padY }

func (m Model) contentWidth() int { return max(m.width-2-2*padX, 8) }

// FitTo narrows the box to a terminal that is less than a standard box wide.
func (m *Model) FitTo(termWidth int) { m.width = min(maxBoxW, max(termWidth-2, 14)) }

// ---- the content ------------------------------------------------------------

type line struct {
	text string
	hits []hit // x relative to the content's left edge, y filled in by body
}

// button is a label with a space either side.
func button(s string, st lipgloss.Style) string { return st.Render(" " + s + " ") }

func (m Model) buttons() (string, []hit) {
	var out strings.Builder
	var hits []hit
	x := 0
	add := func(text string, act action, st lipgloss.Style) {
		if out.Len() > 0 {
			out.WriteString(panel.Render("  "))
			x += 2
		}
		if m.hover == act {
			st = hotSt
		}
		out.WriteString(button(text, st))
		w := ansi.StringWidth(text) + 2
		hits = append(hits, hit{rect: image.Rect(x, 0, x+w, 1), act: act})
		x += w
	}
	if !m.readOnly {
		add("Save", save, primary)
	}
	if !m.Adding() {
		add("Remove", remove, danger)
	}
	add("Cancel", cancel, buttonSt)
	return out.String(), hits
}

func (m Model) body() []line {
	cw := m.contentWidth()
	title := "Add connection"
	if !m.Adding() {
		title = "Edit connection"
	}
	ls := []line{{text: titleSty.Render(title)}, {}}
	ls = append(ls, line{text: label.Render(pad("Kind", labelW)) + valueSty.Render("file")})
	if m.readOnly {
		ls = append(ls, line{})
	} else {
		in := m.path
		in.SetWidth(max(cw-labelW-1, 4))
		ls = append(ls, line{text: label.Render(pad("Path", labelW)) + in.View()})

		var f strings.Builder
		var hits []hit
		x := labelW
		for i, o := range formats {
			g := "○ "
			if i == m.format {
				g = "◉ "
			}
			t := g + o.label
			st := valueSty
			if i == m.format {
				st = panel.Bold(true).Foreground(lipgloss.Color("#EEE8D5"))
			}
			if m.hover == fmtAuto+action(i) {
				st = panel.Bold(true).Foreground(lipgloss.Color("#FFB454"))
			}
			f.WriteString(st.Render(t) + panel.Render("  "))
			hits = append(hits, hit{rect: image.Rect(x, 0, x+ansi.StringWidth(t), 1), act: fmtAuto + action(i)})
			x += ansi.StringWidth(t) + 2
		}
		ls = append(ls, line{text: label.Render(pad("Format", labelW)) + f.String(), hits: hits})
	}
	ls = append(ls, line{})
	switch {
	case m.err != "":
		ls = append(ls, line{text: errSty.Render(ansi.Truncate(m.err, cw, "…"))})
	case m.readOnly:
		ls = append(ls, line{})
	default:
		ls = append(ls, line{text: hintSty.Render("enter saves, esc cancels")})
	}
	ls = append(ls, line{})
	b, hits := m.buttons()
	ls = append(ls, line{text: b, hits: hits})
	return ls
}

func pad(s string, w int) string { return s + strings.Repeat(" ", max(w-len(s), 0)) }

// hits returns every clickable area in screen coordinates.
func (m Model) hits() []hit {
	var out []hit
	for y, l := range m.body() {
		for _, h := range l.hits {
			r := h.rect.Add(image.Pt(m.origin.X+1+padX, m.origin.Y+1+padY+y))
			out = append(out, hit{rect: r, act: h.act})
		}
	}
	return out
}

func (m Model) hitAt(x, y int) action {
	for _, h := range m.hits() {
		if image.Pt(x, y).In(h.rect) {
			return h.act
		}
	}
	return none
}

// View draws the box (border and all).
func (m Model) View() string {
	cw := m.contentWidth()
	var rows []string
	for _, l := range m.body() {
		t := ansi.Truncate(l.text, cw, "")
		rows = append(rows, t+panel.Render(strings.Repeat(" ", max(cw-ansi.StringWidth(t), 0))))
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2F6F7E")).
		Padding(padY, padX).
		Render(strings.Join(rows, "\n"))
	return theme.Paint(box, lipgloss.Width(box), lipgloss.Height(box), theme.Chrome)
}

// ---- behaviour ----------------------------------------------------------------

// build validates the fields and makes the connection.
func (m Model) build() (connection.Connection, string) {
	path := strings.TrimSpace(m.path.Value())
	if path == "" {
		return nil, "enter the path of a file"
	}
	if err := memory.Check(path, formats[m.format].value); err != nil {
		return nil, plain(err, path)
	}
	return connection.File(path, formats[m.format].value), ""
}

// plain is a problem in words, without the path the user just typed in front.
func plain(err error, path string) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error() // "no such file or directory"
	}
	return strings.TrimPrefix(err.Error(), path+": ")
}

func (m Model) do(a action) (Model, tea.Cmd) {
	switch {
	case a == cancel:
		return m, func() tea.Msg { return CancelMsg{} }
	case a == remove && !m.Adding():
		i := m.index
		return m, func() tea.Msg { return RemoveMsg{Index: i} }
	case a == save && !m.readOnly:
		c, problem := m.build()
		if problem != "" {
			m.err = problem
			return m, nil
		}
		i := m.index
		return m, func() tea.Msg { return SaveMsg{Index: i, Conn: c} }
	case a >= fmtAuto && !m.readOnly:
		m.format = int(a - fmtAuto)
		m.err = ""
	}
	return m, nil
}

// Update handles keys (typing, enter, esc) and the mouse (buttons, formats).
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.KeyPressMsg:
		switch ev.String() {
		case "esc":
			return m, func() tea.Msg { return HideMsg{} }
		case "enter":
			return m.do(save)
		case "tab", "shift+tab", "down", "up":
			if !m.readOnly { // the only choice besides the path is the format: cycle it
				d := 1
				if ev.String() == "shift+tab" || ev.String() == "up" {
					d = len(formats) - 1
				}
				m.format = (m.format + d) % len(formats)
				m.err = ""
			}
			return m, nil
		}
		if m.readOnly {
			return m, nil
		}
		before := m.path.Value()
		// The input's commands (cursor blinking) are dropped on purpose: the cursor
		// stays solid, and nothing keeps ticking while the form is open.
		m.path, _ = m.path.Update(ev)
		if m.path.Value() != before {
			m.err = ""
		}
		return m, nil
	case tea.PasteMsg:
		if !m.readOnly {
			m.path, _ = m.path.Update(ev)
			m.err = ""
		}
		return m, nil
	case tea.MouseMotionMsg:
		m.hover = m.hitAt(ev.X, ev.Y)
	case tea.MouseClickMsg:
		if ev.Button == tea.MouseLeft {
			return m.do(m.hitAt(ev.X, ev.Y))
		}
	}
	return m, nil
}
