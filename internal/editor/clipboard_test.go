package editor

import "testing"

func TestPPastesFromTheSystemClipboard(t *testing.T) {
	clip := ""
	with := func(text string) *Model {
		m := ed(text)
		m.SetClipboard(func() (string, bool) { return clip, clip != "" }, func(s string) { clip = s })
		return m
	}
	m := with("ab")
	clip = "XY" // copied in another program
	feed(m, "p")
	if m.Value() != "aXYb" {
		t.Errorf("p: %q", m.Value())
	}
	m = with("ab")
	feed(m, "P")
	if m.Value() != "XYab" {
		t.Errorf("P: %q", m.Value())
	}
	m = with("ab")
	clip = "line one\r\nline two\n" // ends with a newline: whole lines
	feed(m, "p")
	if m.Value() != "ab\nline one\nline two" {
		t.Errorf("linewise: %q", m.Value())
	}
	m = with("one two")
	clip = "X"
	feed(m, "viwp")
	if m.Value() != "X two" {
		t.Errorf("over a selection: %q", m.Value())
	}
	m = with("ab\ncd")
	clip = ""
	feed(m, "yyp") // a yank goes to the clipboard and comes back linewise
	if m.Value() != "ab\nab\ncd" || clip != "ab\n" {
		t.Errorf("yank then paste: %q, clipboard %q", m.Value(), clip)
	}
	m = ed("ab\ncd")
	m.SetClipboard(func() (string, bool) { return "", false }, nil) // nothing to read
	feed(m, "yyp")
	if m.Value() != "ab\nab\ncd" {
		t.Errorf("the register alone: %q", m.Value())
	}
}
