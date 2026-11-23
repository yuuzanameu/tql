package editor

import (
	"strings"
	"testing"
)

// ---- text objects -------------------------------------------------------------------------

func TestWordObjects(t *testing.T) {
	m := ed("foo bar baz")
	feed(m, "wdiw")
	is(t, m, "foo  baz", 0, 4)
	m = ed("foo bar baz")
	feed(m, "wdaw")
	is(t, m, "foo baz", 0, 4)
	m = ed("foo bar baz")
	feed(m, "$daw") // the last word has no space after it: the one before goes
	is(t, m, "foo bar", 0, 6)
	m = ed("foo bar baz")
	feed(m, "2daw")
	is(t, m, "baz", 0, 0)
	m = ed("a.b c")
	feed(m, "diW")
	is(t, m, " c", 0, 0)
	m = ed("a.b c")
	feed(m, "diw")
	is(t, m, ".b c", 0, 0)
	m = ed("foo bar")
	feed(m, "ciwX<esc>")
	is(t, m, "X bar", 0, 0)
	m = ed("foo   bar")
	feed(m, "4ldiw") // on the blanks
	is(t, m, "foobar", 0, 3)
	m = ed("foo bar")
	feed(m, "yiwP")
	is(t, m, "foofoo bar", 0, 2) // on the last pasted character
}

func TestQuoteObjectsKnowSQLEscapes(t *testing.T) {
	m := ed("select 'a b' from t")
	feed(m, "8ldi'")
	is(t, m, "select '' from t", 0, 8)
	m = ed("select 'a b' from t")
	feed(m, "di'") // the cursor is before the string: the next pair on the line
	is(t, m, "select '' from t", 0, 8)
	m = ed("select 'a b' from t")
	feed(m, "8lci'X<esc>")
	is(t, m, "select 'X' from t", 0, 8)
	m = ed("select 'a b' from t")
	feed(m, "8lda'") // the quotes and the space after them
	is(t, m, "select from t", 0, 7)
	m = ed("x = 'it''s ok' and y")
	feed(m, "9ldi'") // a doubled quote is an escape, not the end of the string
	is(t, m, "x = '' and y", 0, 5)
	m = ed(`select "a" , "b" from t`)
	feed(m, `wdi"`)
	is(t, m, `select "" , "b" from t`, 0, 8)
	m = ed("a '' b")
	feed(m, "2lci'X<esc>") // empty quotes: still a place to type
	is(t, m, "a 'X' b", 0, 3)
	m = ed("no quotes here")
	feed(m, "di'")
	is(t, m, "no quotes here", 0, 0)
	m = ed("`a`")
	feed(m, "ldi`")
	is(t, m, "``", 0, 1)
}

func TestBracketObjects(t *testing.T) {
	m := ed("f(a, (b), c)")
	feed(m, "6ldi(")
	is(t, m, "f(a, (), c)", 0, 6)
	m = ed("f(a, (b), c)")
	feed(m, "6l2di(")
	is(t, m, "f()", 0, 2)
	m = ed("f(a, (b), c)")
	feed(m, "6lda(")
	is(t, m, "f(a, , c)", 0, 5)
	m = ed("f(a, (b), c)")
	feed(m, "5ldib") // on the ( itself
	is(t, m, "f(a, (), c)", 0, 6)
	m = ed("f(a, (b), c)")
	feed(m, "7ldib") // on the )
	is(t, m, "f(a, (), c)", 0, 6)
	m = ed("f(a, (b), c)")
	feed(m, "di(") // not inside any
	is(t, m, "f(a, (b), c)", 0, 0)
	m = ed("a[1] b")
	feed(m, "2ldi[")
	is(t, m, "a[] b", 0, 2)
	m = ed("{ a }")
	feed(m, "2ldiB")
	is(t, m, "{}", 0, 1)
	m = ed("f(\n  a,\n  b\n)")
	feed(m, "jdi(") // ( ends its line and ) starts one: the lines between
	is(t, m, "f(\n)", 1, 0)
	m = ed("{\n  a\n  b\n}")
	feed(m, "jci{X<esc>")
	is(t, m, "{\n  X\n}", 1, 2)
	m = ed("{\n  a\n}")
	feed(m, "jda{")
	is(t, m, "", 0, 0)
	m = ed("(a)")
	feed(m, "ldi)") // the closing bracket names the pair too
	is(t, m, "()", 0, 1)
}

func TestParagraphObjects(t *testing.T) {
	m := ed("a\nb\n\nc\nd")
	feed(m, "dip")
	is(t, m, "\nc\nd", 0, 0)
	m = ed("a\nb\n\nc\nd")
	feed(m, "dap")
	is(t, m, "c\nd", 0, 0)
	m = ed("a\nb\n\nc\nd")
	feed(m, "Gdap") // the last paragraph takes the blank line before it
	is(t, m, "a\nb", 1, 0)
	m = ed("a\n\n\nb")
	feed(m, "jdip") // on blank lines: the run of them
	is(t, m, "a\nb", 1, 0)
	m = ed("a\nb\n\nc")
	feed(m, "yipGp")
	is(t, m, "a\nb\n\nc\na\nb", 4, 0)
}

// ---- Visual mode -----------------------------------------------------------------------------

func TestVisualCharwise(t *testing.T) {
	m := ed("hello world")
	feed(m, "vlld")
	is(t, m, "lo world", 0, 0)
	m = ed("hello world")
	feed(m, "wveyP")
	is(t, m, "hello worldworld", 0, 10)
	m = ed("ab\ncd")
	feed(m, "vjd") // across the line break: the end is included
	is(t, m, "d", 0, 0)
	m = ed("hello")
	feed(m, "ll")
	feed(m, "v$d")
	is(t, m, "he", 0, 1)
	m = ed("hello world")
	feed(m, "viwU")
	is(t, m, "HELLO world", 0, 0)
	m = ed("Hello")
	feed(m, "v$u")
	is(t, m, "hello", 0, 0)
	m = ed("abC")
	feed(m, "v$~")
	is(t, m, "ABc", 0, 0)
	m = ed("abc")
	feed(m, "vlrX")
	is(t, m, "XXc", 0, 0)
	m = ed("foo bar")
	feed(m, "vecX<esc>")
	is(t, m, "X bar", 0, 0)
	m = ed("abcdef")
	feed(m, "llvloh") // o puts the cursor at the other end, h extends from there
	is(t, m, m.Value(), 0, 1)
	feed(m, "d")
	is(t, m, "aef", 0, 1)
	m = ed("hello world")
	feed(m, "vlld")
	feed(m, "u")
	is(t, m, "hello world", 0, 0)
	m = ed("abcdef")
	feed(m, "v3ld")
	is(t, m, "ef", 0, 0)
}

func TestVisualLinewiseAndModeSwitching(t *testing.T) {
	m := ed("a\nb\nc")
	feed(m, "Vjd")
	is(t, m, "c", 0, 0)
	m = ed("a\nb\nc")
	feed(m, "Vjy")
	is(t, m, "a\nb\nc", 0, 0)
	feed(m, "Gp")
	is(t, m, "a\nb\nc\na\nb", 3, 0)
	m = ed("a\nb\nc")
	feed(m, "Vj>")
	is(t, m, "  a\n  b\nc", 0, 2)
	m = ed("a\nb\nc")
	feed(m, "VjJ")
	is(t, m, "a b\nc", 0, 1)
	m = ed("a\nb\nc")
	feed(m, "VjX") // X, D, Y, C and S work on whole lines in Visual mode too
	is(t, m, "c", 0, 0)
	m = ed("abc")
	feed(m, "v")
	if m.Mode() != Visual {
		t.Fatal("v")
	}
	feed(m, "V")
	if m.Mode() != VisualLine {
		t.Error("V from Visual switches to the linewise one")
	}
	feed(m, "v")
	if m.Mode() != Visual {
		t.Error("and v switches back")
	}
	feed(m, "v")
	if m.Mode() != Normal {
		t.Error("v again leaves")
	}
	feed(m, "V<esc>")
	if m.Mode() != Normal {
		t.Error("esc leaves")
	}
	if m.Mode().Name() != "NORMAL" || VisualLine.Name() != "V-LINE" || Visual.Name() != "VISUAL" {
		t.Error("names")
	}
}

func TestVisualReplaceWithTheRegister(t *testing.T) {
	m := ed("foo bar")
	feed(m, "yiwwviwp")
	is(t, m, "foo foo", 0, 6)
	feed(m, "0P") // what was replaced is in the register now
	is(t, m, "barfoo foo", 0, 2)
	m = ed("a\nb\nc")
	feed(m, "yyjVp")
	is(t, m, "a\na\nc", 1, 0)
}

func TestVisualTextObjectsAndSearch(t *testing.T) {
	m := ed("select 'a b' from t")
	feed(m, "8lvi'd")
	is(t, m, "select '' from t", 0, 8)
	m = ed("a\nb\n\nc")
	feed(m, "vipd")
	is(t, m, "\nc", 0, 0)
	m = ed("foo bar baz")
	feed(m, "v/bar<enter>d")
	is(t, m, "ar baz", 0, 0)
}

func TestVisualCommentToggle(t *testing.T) {
	m := ed("a\nb\nc")
	feed(m, "Vj<sp>/")
	is(t, m, "-- a\n-- b\nc", 0, 0)
	if m.Mode() != Normal {
		t.Error("leaves Visual mode")
	}
}

// ---- search --------------------------------------------------------------------------------------

func TestSearchForwardBackwardAndRepeat(t *testing.T) {
	m := ed("foo bar foo baz foo")
	feed(m, "/foo<enter>")
	is(t, m, m.Value(), 0, 8)
	feed(m, "n")
	is(t, m, m.Value(), 0, 16)
	feed(m, "n") // wraps round
	is(t, m, m.Value(), 0, 0)
	feed(m, "N")
	is(t, m, m.Value(), 0, 16)
	m = ed("foo bar foo baz foo")
	feed(m, "?foo<enter>")
	is(t, m, m.Value(), 0, 16)
	feed(m, "n") // n repeats in the direction of the search
	is(t, m, m.Value(), 0, 8)
	feed(m, "N")
	is(t, m, m.Value(), 0, 16)
	m = ed("a foo\nb\nc foo")
	feed(m, "/foo<enter>")
	is(t, m, m.Value(), 0, 2)
	feed(m, "n")
	is(t, m, m.Value(), 2, 2)
	feed(m, "n")
	is(t, m, m.Value(), 0, 2)
	m = ed("foo x foo y foo")
	feed(m, "2/foo<enter>")
	is(t, m, m.Value(), 0, 12)
}

func TestStarAndHashSearchTheWholeWordUnderTheCursor(t *testing.T) {
	m := ed("foo foobar foo")
	feed(m, "*")
	is(t, m, m.Value(), 0, 11) // not the foo in foobar
	feed(m, "#")
	is(t, m, m.Value(), 0, 0)
	m = ed("a  b")
	feed(m, "l*") // on blanks: the next word, searched for from here
	is(t, m, "a  b", 0, 3)
	if m.srch.pattern == "" {
		t.Error("the word after the cursor is searched")
	}
}

func TestSearchPromptCancelAndIncrementalMatching(t *testing.T) {
	m := ed("foo bar baz")
	feed(m, "/baz") // not entered yet: the cursor shows where it matches
	is(t, m, m.Value(), 0, 8)
	if m.cmd == nil {
		t.Fatal("the prompt is open")
	}
	feed(m, "<esc>")
	is(t, m, m.Value(), 0, 0)
	if m.cmd != nil || m.srch.on {
		t.Error("esc closes it and takes the highlight away")
	}
	feed(m, "/<bs>") // backspace on an empty prompt cancels
	if m.cmd != nil {
		t.Error("closed")
	}
	feed(m, "/bax<bs>z<enter>")
	is(t, m, m.Value(), 0, 8)
	// A pattern that finds nothing says so and leaves the cursor.
	m = ed("foo")
	feed(m, "/zzz<enter>")
	is(t, m, "foo", 0, 0)
	if m.Message() != "Pattern not found: zzz" {
		t.Errorf("%q", m.Message())
	}
	feed(m, "x")
	if m.Message() != "" {
		t.Error("the message goes at the next key")
	}
	// n with no pattern yet.
	m = ed("foo")
	feed(m, "n")
	if m.Message() != "No previous search pattern" {
		t.Errorf("%q", m.Message())
	}
	// Enter on an empty prompt searches for the last pattern again.
	m = ed("a x a x a")
	feed(m, "/x<enter>")
	is(t, m, m.Value(), 0, 2)
	feed(m, "/<enter>")
	is(t, m, m.Value(), 0, 6)
}

func TestSearchPatternsAreRegexpsAndBadOnesAreText(t *testing.T) {
	m := ed("foo bar")
	feed(m, "/b.r<enter>")
	is(t, m, m.Value(), 0, 4)
	m = ed("a[b c")
	feed(m, "/[<enter>") // not a valid regexp: the text "["
	is(t, m, m.Value(), 0, 1)
	m = ed("世界 foo 世界")
	feed(m, "/世<enter>")
	is(t, m, m.Value(), 0, 7) // by character, not byte
}

func TestOperatorsTakeASearchAsTheirMotion(t *testing.T) {
	m := ed("foo bar baz")
	feed(m, "d/baz<enter>")
	is(t, m, "baz", 0, 0)
	m = ed("foo bar")
	feed(m, "c/bar<enter>X<esc>")
	is(t, m, "Xbar", 0, 0)
	m = ed("foo bar")
	feed(m, "y/bar<enter>")
	if got := string(m.reg.lines[0]); got != "foo " {
		t.Errorf("yanked %q", got)
	}
	m = ed("foo bar baz")
	feed(m, "d/zzz<enter>") // no match: nothing is deleted
	is(t, m, "foo bar baz", 0, 0)
	m = ed("foo bar baz")
	feed(m, "wdn") // no pattern yet: nothing
	is(t, m, "foo bar baz", 0, 4)
	m = ed("foo bar baz")
	feed(m, "/baz<enter>0dn") // n is a motion too
	is(t, m, "baz", 0, 0)
}

func TestSpaceHClearsTheHighlightAndSpaceSlashTogglesComments(t *testing.T) {
	m := ed("foo foo")
	feed(m, "/foo<enter>")
	if !m.srch.on {
		t.Fatal("matches are highlighted")
	}
	feed(m, "<sp>h")
	if m.srch.on {
		t.Error("space h clears it")
	}
	feed(m, "n") // and n brings it back
	if !m.srch.on {
		t.Error("highlighted again")
	}
	m = ed("select 1\nfrom t")
	feed(m, "<sp>/")
	is(t, m, "-- select 1\nfrom t", 0, 0)
	feed(m, "<sp>/")
	is(t, m, "select 1\nfrom t", 0, 0)
	feed(m, "2<sp>/")
	is(t, m, "-- select 1\n-- from t", 0, 0)
	feed(m, "2<sp>/")
	is(t, m, "select 1\nfrom t", 0, 0)
	m = ed("  a\n    b\n\n  c")
	feed(m, "4<sp>/") // at the shallowest indent, blank lines left alone
	is(t, m, "  -- a\n  --   b\n\n  -- c", 0, 0)
	feed(m, "4<sp>/")
	is(t, m, "  a\n    b\n\n  c", 0, 0)
	m = ed("a")
	feed(m, "<sp>z") // not a leader command: dropped
	is(t, m, "a", 0, 0)
	feed(m, "u")
	is(t, m, "a", 0, 0)
}

// ---- dot repeat -------------------------------------------------------------------------------------

func TestDotRepeatsTheLastChange(t *testing.T) {
	m := ed("one two three")
	feed(m, "dw.")
	is(t, m, "three", 0, 0)
	m = ed("abcd")
	feed(m, "x..")
	is(t, m, "d", 0, 0)
	m = ed("foo bar baz")
	feed(m, "cwX<esc>w.")
	is(t, m, "X X baz", 0, 2)
	m = ed("a\nb")
	feed(m, "A;<esc>j.")
	is(t, m, "a;\nb;", 1, 1)
	m = ed("a\nb\nc\nd")
	feed(m, "dd.")
	is(t, m, "c\nd", 0, 0)
	m = ed("x")
	feed(m, "ofoo<esc>.")
	is(t, m, "x\nfoo\nfoo", 2, 2)
	m = ed("abcdefgh")
	feed(m, "3x.")
	is(t, m, "gh", 0, 0) // the count is part of the change
	m = ed("a b c")
	feed(m, "ciwX<esc>w.w.")
	is(t, m, "X X X", 0, 4)
	m = ed("ab")
	feed(m, "Axy<bs>z<esc>.")
	is(t, m, "abxzxz", 0, 5) // typed keys, backspace included, are replayed
}

func TestDotSurvivesMovementsAndUndoAndNeedsAChange(t *testing.T) {
	m := ed("ab")
	feed(m, ".") // nothing to repeat yet
	is(t, m, "ab", 0, 0)
	feed(m, "x")
	is(t, m, "b", 0, 0)
	feed(m, "u")
	feed(m, ".")
	is(t, m, "b", 0, 0) // u does not become "the last change"
	m = ed("ab cd")
	feed(m, "xw.") // a motion in between does not replace the last change
	is(t, m, "b d", 0, 2)
	m = ed("a b c d")
	feed(m, "x")
	feed(m, "vld") // a Visual change is not repeated: . still does the x
	is(t, m, " c d", 0, 0)
	feed(m, ".")
	is(t, m, "c d", 0, 0)
	m = ed("a foo b foo c")
	feed(m, "d/foo<enter>.")
	is(t, m, "foo c", 0, 0) // the search is typed again, from where the cursor is now
}

// ---- how it looks ------------------------------------------------------------------------------------

func TestTheViewShowsSelectionsMatchesAndThePrompt(t *testing.T) {
	m := ed("foo bar foo")
	m.SetSize(30, 4)
	m.SetFocused(true)
	selCode, matchCode := "48;2;31;87;102", "48;2;92;74;0"
	if strings.Contains(m.View(), selCode) || strings.Contains(m.View(), matchCode) {
		t.Error("nothing highlighted yet")
	}
	feed(m, "vl")
	if !strings.Contains(m.View(), selCode) {
		t.Error("the selection is highlighted")
	}
	feed(m, "<esc>/foo<enter>")
	if !strings.Contains(m.View(), matchCode) {
		t.Error("the matches are highlighted")
	}
	feed(m, "<sp>h")
	if strings.Contains(m.View(), matchCode) {
		t.Error("and not after space h")
	}
	feed(m, "/ba")
	last := lines(m)[3]
	if !strings.HasPrefix(last, "/ba") {
		t.Errorf("the prompt is the last row: %q", last)
	}
	x, y, ok := m.CursorCell()
	if !ok || y != 3 || x != 3 || !m.BarCursor() {
		t.Errorf("the cursor is in the prompt, as a bar: %d,%d %v", x, y, ok)
	}
	if h := len(lines(m)); h != 4 {
		t.Errorf("still exactly its height: %d", h)
	}
	feed(m, "<esc>")
	if m.BarCursor() {
		t.Error("a block again")
	}
	feed(m, "/zz<enter>")
	if !strings.HasPrefix(lines(m)[3], "Pattern not found: zz") {
		t.Errorf("the message: %q", lines(m)[3])
	}
	for _, l := range strings.Split(m.View(), "\n") {
		if w := len([]rune(stripANSI(l))); w != 30 {
			t.Errorf("a row is %d wide", w)
		}
	}
}

func stripANSI(s string) string { return strings.Join(lines2(s), "") }

func lines2(s string) []string {
	var out []string
	in := false
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x1b:
			in = true
		case in && r == 'm':
			in = false
		case in:
		default:
			b.WriteRune(r)
		}
	}
	return append(out, b.String())
}
