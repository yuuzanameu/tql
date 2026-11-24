package editor

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var special = map[string]tea.KeyPressMsg{
	"esc":     {Code: tea.KeyEscape},
	"enter":   {Code: tea.KeyEnter},
	"bs":      {Code: tea.KeyBackspace},
	"del":     {Code: tea.KeyDelete},
	"tab":     {Code: tea.KeyTab},
	"left":    {Code: tea.KeyLeft},
	"right":   {Code: tea.KeyRight},
	"up":      {Code: tea.KeyUp},
	"down":    {Code: tea.KeyDown},
	"home":    {Code: tea.KeyHome},
	"end":     {Code: tea.KeyEnd},
	"lt":      {Code: '<', Text: "<"},
	"c-left":  {Code: tea.KeyLeft, Mod: tea.ModCtrl},
	"c-right": {Code: tea.KeyRight, Mod: tea.ModCtrl},
	"s-left":  {Code: tea.KeyLeft, Mod: tea.ModShift},
	"s-right": {Code: tea.KeyRight, Mod: tea.ModShift},
	"sp":      {Code: ' ', Text: " "},
	"c-r":     {Code: 'r', Mod: tea.ModCtrl},
	"c-w":     {Code: 'w', Mod: tea.ModCtrl},
	"c-u":     {Code: 'u', Mod: tea.ModCtrl},
	"c-d":     {Code: 'd', Mod: tea.ModCtrl},
	"c-bs":    {Code: tea.KeyBackspace, Mod: tea.ModCtrl},
	"c-up":    {Code: tea.KeyUp, Mod: tea.ModCtrl},
	"c-n":     {Code: 'n', Mod: tea.ModCtrl},
	"c-p":     {Code: 'p', Mod: tea.ModCtrl},
	"c-down":  {Code: tea.KeyDown, Mod: tea.ModCtrl},
}

// feed types keys into the editor: plain characters as themselves, <name> for the others.
func feed(m *Model, keys string) []tea.Cmd {
	var cmds []tea.Cmd
	rs := []rune(keys)
	for i := 0; i < len(rs); i++ {
		var k tea.KeyPressMsg
		if rs[i] == '<' {
			j := i
			for rs[j] != '>' {
				j++
			}
			name := string(rs[i+1 : j])
			var ok bool
			if k, ok = special[name]; !ok {
				panic("unknown key <" + name + ">")
			}
			i = j
		} else {
			k = tea.KeyPressMsg{Code: rs[i], Text: string(rs[i])}
		}
		if c := m.Update(k); c != nil {
			cmds = append(cmds, c)
		}
	}
	return cmds
}

// ed makes an editor holding text, in Normal mode with the cursor at the very start.
func ed(text string) *Model {
	m := New()
	m.SetValue(text)
	m.mode = Normal
	m.row, m.col = 0, 0
	m.clamp()
	m.setWant()
	return &m
}

func is(t *testing.T, m *Model, text string, row, col int) {
	t.Helper()
	if got := m.Value(); got != text {
		t.Errorf("text %q, want %q", got, text)
	}
	if c := m.Cursor(); c.Row != row || c.Col != col {
		t.Errorf("cursor %d,%d want %d,%d (text %q)", c.Row, c.Col, row, col, m.Value())
	}
}

func TestANewEditorIsInInsertModeSoYouCanTypeAtOnce(t *testing.T) {
	n := New()
	m := &n
	feed(m, "select 1")
	if m.Mode() != Insert || m.Value() != "select 1" {
		t.Errorf("%v %q", m.Mode(), m.Value())
	}
	feed(m, "<esc>")
	if m.Mode() != Normal || m.Cursor().Col != 7 {
		t.Errorf("esc leaves insert and steps back onto the last character: %v %v", m.Mode(), m.Cursor())
	}
}

func TestMotionsWithinALine(t *testing.T) {
	m := ed("hello brave new world")
	feed(m, "w")
	is(t, m, m.Value(), 0, 6)
	feed(m, "e")
	is(t, m, m.Value(), 0, 10)
	feed(m, "2w")
	is(t, m, m.Value(), 0, 16)
	feed(m, "b")
	is(t, m, m.Value(), 0, 12)
	feed(m, "0")
	is(t, m, m.Value(), 0, 0)
	feed(m, "$")
	is(t, m, m.Value(), 0, 20)
	feed(m, "^")
	is(t, m, m.Value(), 0, 0)
	feed(m, "3l")
	is(t, m, m.Value(), 0, 3)
	feed(m, "2h")
	is(t, m, m.Value(), 0, 1)
	feed(m, "fb")
	is(t, m, m.Value(), 0, 6)
	feed(m, "tw")
	is(t, m, m.Value(), 0, 13) // just before the w of "new"
	feed(m, "Fh")
	is(t, m, m.Value(), 0, 0)
	feed(m, "fe;")
	is(t, m, m.Value(), 0, 10) // the e of hello, then the one of brave
	feed(m, ",")
	is(t, m, m.Value(), 0, 1)
}

func TestPunctuationIsItsOwnWordUnlessItIsABigWord(t *testing.T) {
	m := ed("select a.b, c from t")
	feed(m, "w")
	is(t, m, m.Value(), 0, 7) // a
	feed(m, "w")
	is(t, m, m.Value(), 0, 8) // .
	feed(m, "w")
	is(t, m, m.Value(), 0, 9) // b
	feed(m, "w")
	is(t, m, m.Value(), 0, 10) // ,
	m = ed("select a.b, c from t")
	feed(m, "wW")
	is(t, m, m.Value(), 0, 12) // a.b, is one WORD
	feed(m, "B")
	is(t, m, m.Value(), 0, 7)
}

func TestMotionsAcrossLinesAndParagraphs(t *testing.T) {
	m := ed("select 1\nfrom t\n\nwhere x\n  and y\n\nlimit 2")
	feed(m, "j")
	is(t, m, m.Value(), 1, 0)
	feed(m, "G")
	is(t, m, m.Value(), 6, 0)
	feed(m, "gg")
	is(t, m, m.Value(), 0, 0)
	feed(m, "3G")
	is(t, m, m.Value(), 2, 0)
	feed(m, "gg}")
	is(t, m, m.Value(), 2, 0)
	feed(m, "}")
	is(t, m, m.Value(), 5, 0)
	feed(m, "{")
	is(t, m, m.Value(), 2, 0)
	feed(m, "gg<c-down>")
	is(t, m, m.Value(), 2, 0) // ctrl+down is }, as in the author's Neovim
	feed(m, "<c-down><c-up>")
	is(t, m, m.Value(), 2, 0)
	// w goes over the line end, and an empty line counts as a word.
	m = ed("a\n\nb")
	feed(m, "w")
	is(t, m, m.Value(), 1, 0)
	feed(m, "w")
	is(t, m, m.Value(), 2, 0)
}

func TestJAndKKeepTheWantedColumn(t *testing.T) {
	m := ed("abcdefgh\nab\nabcdefgh")
	feed(m, "$")
	feed(m, "j")
	is(t, m, m.Value(), 1, 1) // the short line
	feed(m, "j")
	is(t, m, m.Value(), 2, 7) // and back to the far column
	m = ed("abcdefgh\nab\nabcdefgh")
	feed(m, "4lj")
	is(t, m, m.Value(), 1, 1)
	feed(m, "j")
	is(t, m, m.Value(), 2, 4)
}

func TestDeleteWithMotionsAndCounts(t *testing.T) {
	m := ed("one two three four")
	feed(m, "dw")
	is(t, m, "two three four", 0, 0)
	feed(m, "2dw")
	is(t, m, "four", 0, 0)
	m = ed("one two three")
	feed(m, "wd$")
	is(t, m, "one ", 0, 3)
	m = ed("one two three")
	feed(m, "$db")
	is(t, m, "one two e", 0, 8)
	m = ed("one two three")
	feed(m, "de")
	is(t, m, " two three", 0, 0)
	m = ed("a,b,c")
	feed(m, "dt,")
	is(t, m, ",b,c", 0, 0)
	m = ed("a,b,c")
	feed(m, "df,")
	is(t, m, "b,c", 0, 0)
	m = ed("one two three")
	feed(m, "d0")
	is(t, m, "one two three", 0, 0)
	feed(m, "wd0")
	is(t, m, "two three", 0, 0)
}

func TestDeleteAtTheEndOfALineStopsThere(t *testing.T) {
	m := ed("one two\nthree")
	feed(m, "wdw") // the last word of the line: the line break stays
	is(t, m, "one \nthree", 0, 3)
	m = ed("one two\nthree")
	feed(m, "dd")
	is(t, m, "three", 0, 0)
}

func TestLinewiseOperators(t *testing.T) {
	m := ed("a\nb\nc\nd")
	feed(m, "dd")
	is(t, m, "b\nc\nd", 0, 0)
	feed(m, "2dd")
	is(t, m, "d", 0, 0)
	feed(m, "dd")
	is(t, m, "", 0, 0) // the last line leaves an empty one
	m = ed("a\nb\nc\nd")
	feed(m, "jdj")
	is(t, m, "a\nd", 1, 0)
	m = ed("a\nb\nc\nd")
	feed(m, "jdk")
	is(t, m, "c\nd", 0, 0)
	m = ed("a\nb\nc\nd")
	feed(m, "dG")
	is(t, m, "", 0, 0)
	m = ed("a\nb\nc\nd")
	feed(m, "jjdgg")
	is(t, m, "d", 0, 0)
	m = ed("a\nb\n\nc")
	feed(m, "d}")
	is(t, m, "\nc", 0, 0) // d} from the start of a line takes the whole lines
}

func TestChangeEntersInsertAndKeepsTheIndentOnWholeLines(t *testing.T) {
	m := ed("foo bar baz")
	feed(m, "cwX<esc>")
	is(t, m, "X bar baz", 0, 0)
	m = ed("foo bar baz")
	feed(m, "wcwXY<esc>")
	is(t, m, "foo XY baz", 0, 5)
	m = ed("foo bar baz")
	feed(m, "wc$!<esc>")
	is(t, m, "foo !", 0, 4)
	m = ed("a\n  indented\nb")
	feed(m, "jccnew<esc>")
	is(t, m, "a\n  new\nb", 1, 4)
	m = ed("foo bar")
	feed(m, "ciwX<esc>")
	is(t, m, "X bar", 0, 0)
	m = ed("foo bar")
	feed(m, "CX<esc>")
	is(t, m, "X", 0, 0)
	m = ed("foo bar")
	feed(m, "sX<esc>")
	is(t, m, "Xoo bar", 0, 0)
	m = ed("foo bar")
	feed(m, "SX<esc>")
	is(t, m, "X", 0, 0)
}

func TestSmallDeletesAndReplace(t *testing.T) {
	m := ed("abcdef")
	feed(m, "x")
	is(t, m, "bcdef", 0, 0)
	feed(m, "3x")
	is(t, m, "ef", 0, 0)
	feed(m, "$x")
	is(t, m, "e", 0, 0)
	m = ed("abcdef")
	feed(m, "$X")
	is(t, m, "abcdf", 0, 4)
	m = ed("abcdef")
	feed(m, "lD")
	is(t, m, "a", 0, 0)
	m = ed("abcdef")
	feed(m, "rX")
	is(t, m, "Xbcdef", 0, 0)
	feed(m, "3rY")
	is(t, m, "YYYdef", 0, 2)
	feed(m, "9rZ") // not enough characters: nothing
	is(t, m, "YYYdef", 0, 2)
	m = ed("aBc")
	feed(m, "3~")
	is(t, m, "AbC", 0, 2)
}

func TestInsertCommands(t *testing.T) {
	m := ed("  foo")
	feed(m, "iX<esc>")
	is(t, m, "X  foo", 0, 0)
	m = ed("  foo")
	feed(m, "IX<esc>")
	is(t, m, "  Xfoo", 0, 2)
	m = ed("  foo")
	feed(m, "AX<esc>")
	is(t, m, "  fooX", 0, 5)
	m = ed("  foo")
	feed(m, "aX<esc>")
	is(t, m, " X foo", 0, 1)
	m = ed("  foo\nbar")
	feed(m, "oX<esc>")
	is(t, m, "  foo\n  X\nbar", 1, 2) // autoindent
	m = ed("  foo\nbar")
	feed(m, "OX<esc>")
	is(t, m, "  X\n  foo\nbar", 0, 2)
	m = ed("")
	feed(m, "aX<esc>")
	is(t, m, "X", 0, 0)
}

func TestInsertModeEditing(t *testing.T) {
	n := New()
	m := &n
	feed(m, "select 1,2")
	feed(m, "<left><left><left>")
	feed(m, "<bs>")
	is(t, m, "select1,2", 0, 6)
	feed(m, "<enter>x")
	is(t, m, "select\nx1,2", 1, 1)
	feed(m, "<bs><bs>")
	is(t, m, "select1,2", 0, 6)
	feed(m, "<del>")
	is(t, m, "select,2", 0, 6)
	feed(m, "<end> and<tab>z")
	is(t, m, "select,2 and    z", 0, 17) // the tab went on to column 16
	feed(m, "<c-w>")
	is(t, m, "select,2 and    ", 0, 16)
	feed(m, "<c-bs>")
	is(t, m, "select,2 ", 0, 9)
	feed(m, "<home>XY<c-u>")
	is(t, m, "select,2 ", 0, 0)
	// Enter keeps the indent.
	n = New()
	m = &n
	feed(m, "  a<enter>b")
	is(t, m, "  a\n  b", 1, 3)
	// Backspace at the start of a line joins it to the one above.
	n = New()
	m = &n
	feed(m, "a<enter><bs>b")
	is(t, m, "ab", 0, 2)
	// Tab goes to the next tab stop (4), using spaces.
	n = New()
	m = &n
	feed(m, "a<tab>b<tab>c")
	is(t, m, "a   b   c", 0, 9)
}

func TestYankAndPaste(t *testing.T) {
	m := ed("one two\nthree")
	cmds := feed(m, "yw")
	if len(cmds) != 1 {
		t.Fatalf("a yank is sent to the clipboard: %d commands", len(cmds))
	}
	is(t, m, "one two\nthree", 0, 0)
	feed(m, "$p")
	is(t, m, "one twoone \nthree", 0, 10)
	m = ed("one two\nthree")
	feed(m, "yyjp")
	is(t, m, "one two\nthree\none two", 2, 0)
	m = ed("one two\nthree")
	feed(m, "yyP")
	is(t, m, "one two\none two\nthree", 0, 0)
	m = ed("one two\nthree")
	feed(m, "yy2p")
	is(t, m, "one two\none two\none two\nthree", 1, 0)
	m = ed("a b")
	feed(m, "dwp")
	is(t, m, "ba ", 0, 2) // deleted "a ", pasted after b: the cursor is on the last pasted character
	m = ed("one\ntwo")
	feed(m, "ddp")
	is(t, m, "two\none", 1, 0)
	m = ed("abc")
	feed(m, "xP")
	is(t, m, "abc", 0, 0)
}

func TestYankDoesNotMoveTheCursorForwardAndPastingNothingDoesNothing(t *testing.T) {
	m := ed("one two")
	feed(m, "wyb")
	is(t, m, "one two", 0, 0) // y moves the cursor to the start of what was yanked
	m = ed("x")
	feed(m, "p")
	is(t, m, "x", 0, 0)
}

func TestJoinAndShift(t *testing.T) {
	m := ed("select 1\n   from t\nwhere x")
	feed(m, "J")
	is(t, m, "select 1 from t\nwhere x", 0, 8)
	feed(m, "J")
	is(t, m, "select 1 from t where x", 0, 15)
	m = ed("a\nb\nc\nd")
	feed(m, "3J")
	is(t, m, "a b c\nd", 0, 3)
	m = ed("a\nb")
	feed(m, ">>")
	is(t, m, "  a\nb", 0, 2)
	feed(m, "<lt><lt>")
	is(t, m, "a\nb", 0, 0)
	m = ed("a\nb\nc")
	feed(m, ">j")
	is(t, m, "  a\n  b\nc", 0, 2)
}

func TestUndoAndRedo(t *testing.T) {
	m := ed("one two three")
	feed(m, "dw")
	feed(m, "dw")
	is(t, m, "three", 0, 0)
	feed(m, "u")
	is(t, m, "two three", 0, 0)
	feed(m, "u")
	is(t, m, "one two three", 0, 0)
	feed(m, "u") // nothing more to undo
	is(t, m, "one two three", 0, 0)
	feed(m, "<c-r>")
	is(t, m, "two three", 0, 0)
	feed(m, "<c-r><c-r>")
	is(t, m, "three", 0, 0)
	// All of an insert session is one change.
	m = ed("x")
	feed(m, "Aabc<enter>def<esc>")
	is(t, m, "xabc\ndef", 1, 2)
	feed(m, "u")
	is(t, m, "x", 0, 0)
	// So is a change command and the text typed after it.
	m = ed("foo bar")
	feed(m, "cwhello world<esc>")
	is(t, m, "hello world bar", 0, 10)
	feed(m, "u")
	is(t, m, "foo bar", 0, 0)
	// A new change after an undo drops the redo history.
	m = ed("a b")
	feed(m, "dwuxu")
	is(t, m, "a b", 0, 0)
	feed(m, "<c-r>")
	is(t, m, " b", 0, 0)
}

func TestPercentFindsTheMatchingBracket(t *testing.T) {
	m := ed("f(a, (b), c) + 1")
	feed(m, "f(%")
	is(t, m, m.Value(), 0, 11)
	feed(m, "%")
	is(t, m, m.Value(), 0, 1)
	feed(m, "ld%") // not on a bracket: % finds the next one on the line, (b), and deletes up to its match
	is(t, m, "f(, c) + 1", 0, 2)
}

func TestPendingStateIsClearedByEscAndByNonsense(t *testing.T) {
	m := ed("one two")
	feed(m, "d<esc>x")
	is(t, m, "ne two", 0, 0) // the d was dropped, x deleted a character
	m = ed("one two")
	feed(m, "dz")
	feed(m, "x")
	is(t, m, "ne two", 0, 0)
	m = ed("one two")
	feed(m, "2<esc>x")
	is(t, m, "ne two", 0, 0) // the count was dropped too
	m = ed("one two three")
	feed(m, "2d2w")
	is(t, m, "", 0, 0) // counts multiply: 4 words, only 3 here
}

func TestPasteGoesInAtTheCursor(t *testing.T) {
	n := New()
	m := &n
	feed(m, "ab")
	m.Update(tea.PasteMsg{Content: "X\r\nY\tZ"})
	is(t, m, "abX\nY    Z", 1, 6)
	m = ed("abc")
	m.Update(tea.PasteMsg{Content: "Q"})
	is(t, m, "Qabc", 0, 0)
}

func TestSetValueStartsAfresh(t *testing.T) {
	m := ed("one")
	feed(m, "x")
	m.SetValue("a\nb")
	is(t, m, "a\nb", 1, 0)
	feed(m, "u") // the undo history went with the old text
	is(t, m, "a\nb", 1, 0)
}

// ---- the view ---------------------------------------------------------------------------------

func lines(m *Model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

func TestViewIsExactlyItsSizeAndNumbersAreHybrid(t *testing.T) {
	m := ed("a\nb\nc\nd\ne")
	m.SetSize(20, 8)
	feed(m, "jj")
	for i, l := range strings.Split(m.View(), "\n") {
		if w := ansi.StringWidth(l); w != 20 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	got := lines(m)
	if len(got) != 8 {
		t.Fatalf("%d lines", len(got))
	}
	// The cursor's line is absolute (left-aligned), the others count away from it.
	wants := []string{"  2 a", "  1 b", " 3  c", "  1 d", "  2 e"}
	for i, w := range wants {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("line %d: %q, want it to start with %q", i, got[i], w)
		}
	}
}

func TestLongLinesWrapAndTheViewFollowsTheCursor(t *testing.T) {
	m := ed(strings.Repeat("abcdefghij ", 6))
	m.SetSize(24, 3)
	got := lines(m)
	if len(got) != 3 || !strings.Contains(got[0], "abcdefghij") {
		t.Errorf("%q", got)
	}
	// Many lines: the view scrolls to keep the cursor in.
	m = ed(strings.Repeat("x\n", 20) + "end")
	m.SetSize(20, 4)
	feed(m, "G")
	got = lines(m)
	if !strings.Contains(got[3], "end") {
		t.Errorf("the last line is shown after G: %q", got)
	}
	feed(m, "gg")
	if !strings.Contains(lines(m)[0], "x") || strings.Contains(strings.Join(lines(m), ""), "end") {
		t.Errorf("and the first after gg: %q", lines(m))
	}
}

func TestTheCursorCellIsGivenOnlyWhileFocusedAndFollowsTheText(t *testing.T) {
	m := ed("abc\nde")
	m.SetSize(20, 3)
	if _, _, ok := m.CursorCell(); ok {
		t.Error("no cursor while not focused")
	}
	m.SetFocused(true)
	g := m.gutterW()
	x, y, ok := m.CursorCell()
	if !ok || x != g || y != 0 {
		t.Errorf("at the start of the text: %d,%d %v (gutter %d)", x, y, ok, g)
	}
	feed(m, "ljl")
	if x, y, _ = m.CursorCell(); x != g+1 || y != 1 {
		t.Errorf("after l j l: %d,%d", x, y)
	}
	feed(m, "A") // Insert at the end of "de": the bar goes after the last character
	if x, y, _ = m.CursorCell(); x != g+2 || y != 1 {
		t.Errorf("at the end of a line in Insert mode: %d,%d", x, y)
	}
	// Wide characters take two cells.
	m = ed("a\u4e16b")
	m.SetSize(20, 3)
	m.SetFocused(true)
	feed(m, "ll")
	if x, _, _ = m.CursorCell(); x != m.gutterW()+3 {
		t.Errorf("after a double-width character: x=%d", x)
	}
	// Scrolled out of the way: nothing to show... the view follows the cursor, so it never is.
	m = ed(strings.Repeat("x\n", 30) + "end")
	m.SetSize(20, 4)
	m.SetFocused(true)
	feed(m, "G")
	if _, y, ok = m.CursorCell(); !ok || y != 3 {
		t.Errorf("the last visible row: %d %v", y, ok)
	}
}

func TestBarMotionGoesToAColumn(t *testing.T) {
	m := ed("select id from t")
	feed(m, "$|")
	is(t, m, m.Value(), 0, 0) // "|" alone is the start of the line
	feed(m, "8|")
	is(t, m, m.Value(), 0, 7)
	feed(m, "99|")
	is(t, m, m.Value(), 0, 15) // past the end: the last character
	m = ed("select id from t")
	feed(m, "7ld|")
	is(t, m, "id from t", 0, 0) // as an operator: up to the start of the line
	m = ed("a\nselect")
	feed(m, "j3|")
	is(t, m, m.Value(), 1, 2)
}

func TestClickPutsTheCursorWhereItWas(t *testing.T) {
	m := ed("hello world\nsecond")
	m.SetSize(30, 5)
	g := m.gutterW()
	m.Click(g+6, 0)
	is(t, m, m.Value(), 0, 6)
	m.Click(g+3, 1)
	is(t, m, m.Value(), 1, 3)
	m.Click(g+25, 1) // past the end of the line: on its last character in Normal mode
	is(t, m, m.Value(), 1, 5)
}

func TestCtrlAndShiftArrowsAreWordMotionsInNormalAndVisualMode(t *testing.T) {
	for _, pair := range [][2]string{{"<c-right>", "<c-left>"}, {"<s-right>", "<s-left>"}} {
		m := ed("select id, name from t")
		feed(m, pair[0])
		is(t, m, m.Value(), 0, 7) // the first letter of the next word
		feed(m, pair[0])
		is(t, m, m.Value(), 0, 9) // punctuation is a word, as with w
		feed(m, pair[0])
		is(t, m, m.Value(), 0, 11)
		feed(m, pair[1])
		is(t, m, m.Value(), 0, 9) // the first letter of the previous word
		feed(m, "2"+pair[1])
		is(t, m, m.Value(), 0, 0) // counts work
	}
	m := ed("one two three")
	feed(m, "<c-right>d<c-right>") // as an operator motion: d w
	is(t, m, "one three", 0, 4)
	m = ed("one two three")
	feed(m, "v<c-right><c-right>d")
	is(t, m, "hree", 0, 0)
	m = ed("a\nb c")
	feed(m, "<c-right>")
	is(t, m, m.Value(), 1, 0) // over the line end, as w does
}
