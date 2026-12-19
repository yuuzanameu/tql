package textedit

import (
	"github.com/yuuzanameu/tql/internal/theme"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "ctrl+w":
		return tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	case "ctrl+a":
		return tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	case "ctrl+e":
		return tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func typeText(in *Input, s string) {
	for _, r := range s {
		in.Key(key(string(r)))
	}
}

func TestTypingAndCursor(t *testing.T) {
	var in Input
	typeText(&in, "hello")
	if in.Value() != "hello" || in.Pos() != 5 {
		t.Fatalf("%q %d", in.Value(), in.Pos())
	}
	in.Key(key("left"))
	in.Key(key("left"))
	typeText(&in, "XY")
	if in.Value() != "helXYlo" || in.Pos() != 5 {
		t.Errorf("insert in the middle: %q %d", in.Value(), in.Pos())
	}
	if in.Render() != "helXY"+theme.Caret("l")+"o" {
		t.Errorf("render %q", in.Render())
	}
	in.Key(key("home"))
	if in.Pos() != 0 {
		t.Error("home")
	}
	in.Key(key("end"))
	if in.Pos() != 7 {
		t.Error("end")
	}
	typeText(&in, "é名")
	if in.Value() != "helXYloé名" || in.Pos() != 9 {
		t.Errorf("runes, not bytes: %q %d", in.Value(), in.Pos())
	}
}

func TestDeleting(t *testing.T) {
	var in Input
	in.Set("one two  three")
	if out := in.Key(key("backspace")); out != Edited || in.Value() != "one two  thre" {
		t.Errorf("backspace: %q", in.Value())
	}
	in.Key(key("ctrl+w"))
	if in.Value() != "one two  " {
		t.Errorf("ctrl+w deletes a word: %q", in.Value())
	}
	in.Key(key("ctrl+w"))
	if in.Value() != "one " {
		t.Errorf("and the spaces before it: %q", in.Value())
	}
	in.Key(key("home"))
	if out := in.Key(key("backspace")); out != Moved || in.Value() != "one " {
		t.Error("backspace at the start does nothing")
	}
	if out := in.Key(key("delete")); out != Edited || in.Value() != "ne " {
		t.Errorf("delete: %q", in.Value())
	}
	in.End()
	if out := in.Key(key("delete")); out != Moved {
		t.Error("delete at the end does nothing")
	}
	in.Key(key("left"))
	in.Key(key("ctrl+u"))
	if in.Value() != " " || in.Pos() != 0 {
		t.Errorf("ctrl+u deletes to the start: %q %d", in.Value(), in.Pos())
	}
}

func TestOutcomes(t *testing.T) {
	var in Input
	for s, want := range map[string]Outcome{"enter": Accept, "esc": Cancel, "up": Leave, "tab": Leave, "left": Moved, "a": Edited} {
		if got := in.Key(key(s)); got != want {
			t.Errorf("%s: %v, want %v", s, got, want)
		}
	}
	if got := in.Key(tea.KeyPressMsg{Code: tea.KeyF5}); got != Ignored {
		t.Errorf("a function key is not text: %v", got)
	}
}

func TestInsertAndMask(t *testing.T) {
	var in Input
	in.Set("ab")
	in.Key(key("left"))
	in.Insert("XY\r\nZ")
	if in.Value() != "aXYZb" || in.Pos() != 4 {
		t.Errorf("a paste goes at the cursor, line breaks dropped: %q %d", in.Value(), in.Pos())
	}
	if in.RenderMasked(true) != "••••"+theme.Caret("•") || in.RenderMasked(false) != "•••••" {
		t.Errorf("masked: %q %q", in.RenderMasked(true), in.RenderMasked(false))
	}
	in.Insert("")
	in.Insert("\n")
	if in.Value() != "aXYZb" {
		t.Error("an empty paste changes nothing")
	}
	var empty Input
	if empty.RenderMasked(true) != theme.Caret("") {
		t.Errorf("%q", empty.RenderMasked(true))
	}
}
