// Package editor is the query editor: a small text buffer with Vim's modal editing.
// It is deliberately a subset (the commands that matter for a few lines of SQL),
// written for this program instead of embedding Neovim, so that the buffer, the
// colours and, later, completion all belong to us.
//
// What is here: Normal and Insert modes; the motions h j k l w W b B e E 0 ^ $ gg G
// { } % f F t T ; , with counts; the operators d c y > < over any of them; x X D C s S
// Y J r ~ p P u ctrl+r i a I A o O; hybrid line numbers and a cursor line (as the
// author's Neovim has); soft wrapping; autoindent; and persistent-in-session undo.
// Not yet: Visual mode, text objects, search, dot repeat and the colon commands.
package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/theme"
)

// Mode is what the keys mean.
type Mode int

const (
	Normal Mode = iota
	Insert
	Visual     // v: characters from the anchor to the cursor
	VisualLine // V: whole lines
)

// Name is how the mode is shown ("NORMAL").
func (m Mode) Name() string {
	switch m {
	case Insert:
		return "INSERT"
	case Visual:
		return "VISUAL"
	case VisualLine:
		return "V-LINE"
	}
	return "NORMAL"
}

const (
	tabStop    = 4 // Tab inserts spaces up to the next multiple of this
	shiftWidth = 2 // > and < move a line by this many spaces
	maxUndo    = 500
)

// Pos is a place in the buffer: a line and a rune index in it.
type Pos struct{ Row, Col int }

type snapshot struct {
	lines    [][]rune
	row, col int
}

type register struct {
	lines    [][]rune // the text; one entry per line
	linewise bool
}

// Model is the editor.
type Model struct {
	lines    [][]rune
	row, col int
	want     int // the column j and k try to keep, in cells
	mode     Mode
	focused  bool
	width    int
	height   int
	top      int // the first display row shown

	// A command in progress: counts and the keys typed so far.
	count1  int      // the count typed before the operator (or the command)
	count2  int      // the count typed after the operator
	pending []string // keys typed so far that wait for more (d, then g, then g)

	lastFind struct {
		kind string // "f", "F", "t" or "T"
		ch   rune
	}
	lang      string   // the Chroma lexer used for colours ("" or unknown: generic SQL)
	hl        *hlCache // the colours of the text, worked out when it last changed
	repeating bool     // a ; or , is running (t and T must not stay put)

	anchor Pos      // where Visual mode started
	cmd    *cmdline // the / or ? prompt, while it is open
	srch   search   // the last search and what is highlighted
	msg    string   // a one-line message ("Pattern not found"), until the next key

	// . repeats the last change: the keys of a change command are recorded as it is typed.
	rec        []tea.KeyPressMsg
	recording  bool
	mutated    bool // the command being recorded changed the text
	lastChange []tea.KeyPressMsg
	replaying  bool
	comp       completion
	clipboard  func() (string, bool) // reads the system clipboard (nil: the register only)
	copyOut    func(string)          // sets it on a yank, besides the terminal's way
	wantFormat bool                  // space f was typed: the owner should format the text
	reg        register
	undo       []snapshot
	redo       []snapshot
	wasCmd     bool // the last key started a change that insert mode continues (one undo unit)
}

// New returns an empty editor, in Insert mode: a new query is typed into at once.
func New() Model {
	return Model{lines: [][]rune{{}}, mode: Insert, width: 40, height: 5, lang: "sql", hl: &hlCache{}}
}

// ---- the buffer as text -------------------------------------------------------------

// Value is the text.
func (m Model) Value() string {
	parts := make([]string, len(m.lines))
	for i, l := range m.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// SetValue replaces the text, clears the undo history and puts the cursor at the end.
func (m *Model) SetValue(s string) {
	m.lines = splitLines(s)
	m.undo, m.redo = nil, nil
	m.row = len(m.lines) - 1
	m.col = len(m.lines[m.row])
	m.clamp()
	m.setWant()
}

// Open shows a text that is already written, as Vim opens a file: in Normal mode,
// at its start.
func (m *Model) Open(s string) {
	m.SetValue(s)
	m.mode, m.row, m.col, m.want = Normal, 0, 0, 0
}

func splitLines(s string) [][]rune {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabStop))
	parts := strings.Split(s, "\n")
	out := make([][]rune, len(parts))
	for i, p := range parts {
		out[i] = []rune(p)
	}
	return out
}

// Mode is the current mode.
func (m Model) Mode() Mode { return m.mode }

// Cursor is the cursor's line and rune index.
func (m Model) Cursor() Pos { return Pos{m.row, m.col} }

// Lines is how many lines there are.
func (m Model) Lines() int { return len(m.lines) }

// SetSize sets the size of the view in cells.
func (m *Model) SetSize(w, h int) {
	m.width, m.height = max(w, 1), max(h, 1)
	m.scroll()
}

// SetFocused says whether the editor has the keyboard (it draws no cursor otherwise).
func (m *Model) SetFocused(f bool) { m.focused = f }

// Focused reports it.
func (m Model) Focused() bool { return m.focused }

// ---- small helpers -----------------------------------------------------------------------

func (m *Model) line() []rune { return m.lines[m.row] }

func (m *Model) clamp() {
	m.row = min(max(m.row, 0), len(m.lines)-1)
	n := len(m.lines[m.row])
	limit := n
	if m.mode != Insert {
		limit = max(n-1, 0)
	}
	m.col = min(max(m.col, 0), limit)
}

func (m *Model) setWant() { m.want = m.cellCol(m.row, m.col) }

func rw(r rune) int {
	if r < 0x7f {
		return 1
	}
	return ansi.StringWidth(string(r))
}

// cellCol is the display column of rune index col in line row.
func (m Model) cellCol(row, col int) int {
	w := 0
	for i := 0; i < col && i < len(m.lines[row]); i++ {
		w += rw(m.lines[row][i])
	}
	return w
}

// colAtCell is the rune index of the character covering display column cell.
func (m Model) colAtCell(row, cell int) int {
	w := 0
	for i, r := range m.lines[row] {
		if w+rw(r) > cell {
			return i
		}
		w += rw(r)
	}
	return len(m.lines[row])
}

func copyLines(ls [][]rune) [][]rune {
	out := make([][]rune, len(ls))
	for i, l := range ls {
		out[i] = append([]rune(nil), l...)
	}
	return out
}

func (m *Model) checkpoint() {
	m.mutated = true
	m.undo = append(m.undo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	if len(m.undo) > maxUndo {
		m.undo = m.undo[1:]
	}
	m.redo = nil
}

func (m *Model) restore(s snapshot) {
	m.lines, m.row, m.col = copyLines(s.lines), s.row, s.col
	m.clamp()
	m.setWant()
}

func (m *Model) undoOne() {
	if len(m.undo) == 0 {
		return
	}
	m.redo = append(m.redo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	s := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.restore(s)
}

func (m *Model) redoOne() {
	if len(m.redo) == 0 {
		return
	}
	m.undo = append(m.undo, snapshot{lines: copyLines(m.lines), row: m.row, col: m.col})
	s := m.redo[len(m.redo)-1]
	m.redo = m.redo[:len(m.redo)-1]
	m.restore(s)
}

func firstNonBlank(l []rune) int {
	for i, r := range l {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return max(len(l)-1, 0)
}

func indentOf(l []rune) []rune {
	i := 0
	for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	return append([]rune(nil), l[:i]...)
}

// ---- viewing --------------------------------------------------------------------------------

var (
	bg        = lipgloss.NewStyle().Background(theme.Content)
	textSty   = bg.Foreground(lipgloss.Color("#B5C0C0"))
	lineNumSt = bg.Foreground(lipgloss.Color("#3F6671"))
	curNumSt  = bg.Bold(true).Foreground(lipgloss.Color("#93A1A1"))
	cursorLn  = lipgloss.Color("#053541") // the cursor line, a shade lighter than the pane
)

// TakeFormat reports whether the user asked for the text to be formatted since the last
// call (space f in Normal mode), and forgets it.
func (m *Model) TakeFormat() bool {
	w := m.wantFormat
	m.wantFormat = false
	return w
}

// Replace swaps the whole text for a formatted version as one undoable change, keeping
// the cursor on the same line and column (or the nearest place that exists).
func (m *Model) Replace(text string) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == m.Value() {
		return
	}
	m.checkpoint()
	m.lines = splitLines(text)
	m.clamp()
	m.setWant()
}

// SetClipboard sets how p and P read the system clipboard, and how a yank sets it
// besides the terminal's own way.
func (m *Model) SetClipboard(read func() (string, bool), write func(string)) {
	m.clipboard, m.copyOut = read, write
}

// pullClipboard puts what is on the system clipboard into the register before a paste,
// as clipboard=unnamedplus does. Text that is what was last yanked keeps its shape
// (lines or characters); other text is whole lines when it ends with a newline. With no
// way to read the clipboard the register is used as it is.
func (m *Model) pullClipboard() {
	if m.clipboard == nil {
		return
	}
	text, ok := m.clipboard()
	if !ok || text == "" {
		return
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if len(m.reg.lines) > 0 && strings.TrimSuffix(text, "\n") == registerText(m.reg.lines) {
		return
	}
	linewise := strings.HasSuffix(text, "\n")
	m.reg = register{lines: splitLines(strings.TrimSuffix(text, "\n")), linewise: linewise}
}

func registerText(lines [][]rune) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}
