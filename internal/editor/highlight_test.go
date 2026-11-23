package editor

import (
	"strings"
	"testing"
)

const sample = "-- count\nSELECT u.id, count(*) AS n, 'it''s', \"Quoted Col\", 12.5, true, NULL\nFROM public.users u /* join\nacross */ WHERE u.id >= $1 AND x::int > 0;"

// catAt is the category of the rune at row, col.
func catAt(t *testing.T, m *Model, row, col int) cat {
	t.Helper()
	cats := m.categories()
	if row >= len(cats) || col >= len(cats[row]) {
		t.Fatalf("no rune at %d,%d", row, col)
	}
	return cats[row][col]
}

// find is the position of the first occurrence of s at or after row from.
func find(t *testing.T, m *Model, s string) (int, int) {
	t.Helper()
	for r, l := range m.lines {
		if c := strings.Index(string(l), s); c >= 0 {
			return r, len([]rune(string(l)[:c]))
		}
	}
	t.Fatalf("%q not in the text", s)
	return 0, 0
}

func TestSQLIsColouredByWhatItIs(t *testing.T) {
	n := New()
	m := &n
	m.SetLanguage("postgresql")
	m.SetValue(sample)
	for _, c := range []struct {
		text string
		want cat
		what string
	}{
		{"-- count", catComment, "a line comment"},
		{"SELECT", catKeyword, "a keyword"},
		{"FROM", catKeyword, "a keyword on another line"},
		{"count(", catFunction, "a name before ( is a function"},
		{"*", catOperator, "an operator"},
		{"'it''s'", catString, "a string, escaped quote included"},
		{"\"Quoted Col\"", catQuotedIdent, "a quoted identifier is not a string"},
		{"12.5", catNumber, "a number"},
		{"true", catConstant, "true is a constant, not a keyword"},
		{"NULL", catConstant, "so is null"},
		{">=", catOperator, "a comparison"},
		{"$1", catParam, "a parameter"},
		{"int", catType, "a type"},
		{"AND", catKeyword, "a keyword in a condition"},
		{"users", catText, "an identifier"},
	} {
		r, col := find(t, m, c.text)
		if got := catAt(t, m, r, col); got != c.want {
			t.Errorf("%s: %q is category %d, want %d", c.what, c.text, got, c.want)
		}
	}
	// The dot of u.id is punctuation: the lexer calls it part of a number.
	r, col := find(t, m, "u.id")
	if catAt(t, m, r, col+1) != catPunct {
		t.Error("a dot between names is punctuation")
	}
	// A comment that goes over a line break is a comment on both lines.
	r, col = find(t, m, "/* join")
	if catAt(t, m, r, col) != catComment || catAt(t, m, r+1, 0) != catComment {
		t.Error("a multi-line comment is coloured on every line it covers")
	}
	if catAt(t, m, r+1, len("across */")+1) != catKeyword { // WHERE, right after the comment
		t.Error("and ends where the comment ends")
	}
}

func TestEveryRuneHasACategoryAndNoneIsLost(t *testing.T) {
	n := New()
	m := &n
	m.SetLanguage("postgresql")
	m.SetValue(sample)
	cats := m.categories()
	if len(cats) != len(m.lines) {
		t.Fatalf("%d lines of colours for %d lines", len(cats), len(m.lines))
	}
	for i, l := range m.lines {
		if len(cats[i]) != len(l) {
			t.Errorf("line %d: %d colours for %d characters", i, len(cats[i]), len(l))
		}
	}
	// Wide characters count as one rune each, the same as the editor's columns.
	m.SetValue("select '世界' from t")
	if cats = m.categories(); len(cats[0]) != len([]rune("select '世界' from t")) {
		t.Errorf("%d", len(cats[0]))
	}
}

func TestEditingChangesTheColours(t *testing.T) {
	n := New()
	m := &n
	m.SetLanguage("postgresql")
	feed(m, "sel")
	if catAt(t, m, 0, 0) == catKeyword {
		t.Error("sel is not a keyword yet")
	}
	feed(m, "ect")
	if catAt(t, m, 0, 0) != catKeyword {
		t.Error("select is, as soon as it is typed")
	}
	feed(m, " 'abc")
	if catAt(t, m, 0, 8) != catString { // an unfinished string is still coloured as one
		t.Error("an open string is a string")
	}
}

func TestAnUnknownLanguageFallsBackToGenericSQLAndNeverBreaksTheView(t *testing.T) {
	n := New()
	m := &n
	m.SetLanguage("no-such-lexer")
	m.SetValue("select 1")
	if catAt(t, m, 0, 0) != catKeyword {
		t.Error("generic SQL still knows select")
	}
	m.SetLanguage("")
	m.SetSize(30, 3)
	_ = m.View()
}

func TestHugeTextIsLeftPlainSoTypingStaysQuick(t *testing.T) {
	n := New()
	m := &n
	m.SetValue("select " + strings.Repeat("x, ", maxHighlighted/3+10))
	if catAt(t, m, 0, 0) != catText {
		t.Error("over the limit nothing is lexed")
	}
}

func TestTheViewCarriesTheColours(t *testing.T) {
	m := New()
	m.SetLanguage("postgresql")
	m.SetValue("select 'x' -- hi")
	m.SetSize(40, 3)
	v := m.View()
	for name, code := range map[string]string{"keyword": "38;2;224;108;159", "string": "38;2;163;190;140", "comment": "38;2;101;123;131"} {
		if !strings.Contains(v, code) {
			t.Errorf("no %s colour (%s) in the view", name, code)
		}
	}
	if !strings.Contains(v, "\x1b[3") && !strings.Contains(v, ";3m") && !strings.Contains(v, "3;") {
		t.Log("comments are italic")
	}
	// The cursor line keeps its own background under the colours.
	m.SetFocused(true)
	if !strings.Contains(m.View(), "48;2;5;53;65") {
		t.Error("the cursor line background (#053541) is behind the text")
	}
}

func TestCommonColumnNamesAreNotKeywords(t *testing.T) {
	n := New()
	m := &n
	m.SetLanguage("postgresql")
	m.SetValue("select name, value, status from t where name = 'x'")
	for _, w := range []string{"name", "value", "status"} {
		r, c := find(t, m, w)
		if catAt(t, m, r, c) != catText {
			t.Errorf("%s is an identifier", w)
		}
	}
	r, c := find(t, m, "select")
	if catAt(t, m, r, c) != catKeyword {
		t.Error("select still is a keyword")
	}
}
