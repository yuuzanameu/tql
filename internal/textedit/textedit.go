// Package textedit is the editing behind the single-line boxes (the table's
// filter, the JSON viewer's search): typing, a cursor, backspace and delete,
// word and line deletion. It turns one key into one of a few outcomes and leaves
// what to do about them (filter as you type, accept, cancel) to the caller.
package textedit

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yuuzanameu/tql/internal/theme"
)

// Outcome is what a key did.
type Outcome int

const (
	Ignored Outcome = iota // not an editing key
	Moved                  // the cursor moved
	Edited                 // the text changed
	Accept                 // enter
	Cancel                 // esc
	Leave                  // up, down or tab: hand the keyboard back without cancelling
)

// Input is a line of text and a cursor in it (counted in runes).
type Input struct {
	text []rune
	pos  int
}

// Value is the text.
func (in Input) Value() string { return string(in.text) }

// Pos is the cursor's place, 0 to len.
func (in Input) Pos() int { return min(in.pos, len(in.text)) }

// Set replaces the text and puts the cursor at its end.
func (in *Input) Set(s string) {
	in.text = []rune(s)
	in.pos = len(in.text)
}

// End puts the cursor after the last character.
func (in *Input) End() { in.pos = len(in.text) }

// Render is the text with the cursor's place marked (see theme.Caret): the cursor
// takes no room of its own.
func (in Input) Render() string { return marked(in.text, in.Pos()) }

// RenderMasked is Render with every character shown as a dot, for a secret.
func (in Input) RenderMasked(cursor bool) string {
	dots := []rune(strings.Repeat("•", len(in.text)))
	if !cursor {
		return string(dots)
	}
	return marked(dots, in.Pos())
}

func marked(text []rune, p int) string {
	if p >= len(text) {
		return string(text) + theme.Caret("")
	}
	return string(text[:p]) + theme.Caret(string(text[p])) + string(text[p+1:])
}

// Insert puts text (a paste) at the cursor. Line breaks are dropped: this is one line.
func (in *Input) Insert(s string) {
	s = strings.NewReplacer("\r\n", "", "\n", "", "\r", "").Replace(s)
	if s == "" {
		return
	}
	pos := in.Pos()
	ins := []rune(s)
	in.text = append(in.text[:pos:pos], append(ins, in.text[pos:]...)...)
	in.pos = pos + len(ins)
}

// Key applies one key press.
func (in *Input) Key(msg tea.KeyPressMsg) Outcome {
	pos := in.Pos()
	switch msg.String() {
	case "enter":
		return Accept
	case "esc":
		return Cancel
	case "down", "up", "tab":
		return Leave
	case "left":
		in.pos = max(pos-1, 0)
		return Moved
	case "right":
		in.pos = min(pos+1, len(in.text))
		return Moved
	case "home", "ctrl+a":
		in.pos = 0
		return Moved
	case "end", "ctrl+e":
		in.pos = len(in.text)
		return Moved
	case "backspace":
		if pos == 0 {
			return Moved
		}
		in.text = append(in.text[:pos-1:pos-1], in.text[pos:]...)
		in.pos = pos - 1
		return Edited
	case "delete":
		if pos >= len(in.text) {
			return Moved
		}
		in.text = append(in.text[:pos:pos], in.text[pos+1:]...)
		return Edited
	case "ctrl+u":
		in.text, in.pos = append([]rune(nil), in.text[pos:]...), 0
		return Edited
	case "ctrl+w", "alt+backspace", "ctrl+backspace", "ctrl+h":
		start := pos
		for start > 0 && in.text[start-1] == ' ' {
			start--
		}
		for start > 0 && in.text[start-1] != ' ' {
			start--
		}
		in.text = append(in.text[:start:start], in.text[pos:]...)
		in.pos = start
		return Edited
	}
	if msg.Text == "" {
		return Ignored // some other key: not text
	}
	ins := []rune(msg.Text)
	in.text = append(in.text[:pos:pos], append(ins, in.text[pos:]...)...)
	in.pos = pos + len(ins)
	return Edited
}
