package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// Every way a terminal (or a multiplexer in front of it) can say "shift+4": the bytes
// are decoded by the same parser the program uses, and the key that comes out must be
// what the shifted key types.
func TestShiftedKeysAreWhatTheyTypeWhicheverWayTheyArrive(t *testing.T) {
	cases := []struct{ name, bytes, want string }{
		{"typed", "$", "$"},
		{"kitty: key 4 + shift", "\x1b[52;2u", "$"},
		{"kitty: with the shifted key", "\x1b[52:36;2u", "$"},
		{"kitty: with text", "\x1b[52;2;36u", "$"},
		{"kitty: the char + shift", "\x1b[36;2u", "$"},
		{"modifyOtherKeys: 4 + shift", "\x1b[27;2;52~", "$"},
		{"kitty: a + shift", "\x1b[97;2u", "A"},
		{"modifyOtherKeys: a + shift", "\x1b[27;2;97~", "A"},
		{"typed A", "A", "A"},
		{"kitty: backslash + shift", "\x1b[92;2u", "|"},
		{"modifyOtherKeys: backslash + shift", "\x1b[27;2;92~", "|"},
		{"typed |", "|", "|"},
		{"kitty: / + shift", "\x1b[47;2u", "?"},
		{"kitty: 1 + shift", "\x1b[49;2u", "!"},
	}
	for _, c := range cases {
		var d uv.EventDecoder
		_, ev := d.Decode([]byte(c.bytes))
		k, ok := ev.(uv.KeyPressEvent)
		if !ok {
			t.Errorf("%s: decoded as %T", c.name, ev)
			continue
		}
		got := shiftedKey(tea.KeyPressMsg(k))
		if got.String() != c.want {
			t.Errorf("%s: %q, want %q", c.name, got.String(), c.want)
		}
	}
}

func TestKeysThatAreNotShiftedLettersOrSymbolsAreLeftAlone(t *testing.T) {
	for name, k := range map[string]tea.KeyPressMsg{
		"shift+left":   {Code: tea.KeyLeft, Mod: tea.ModShift},
		"shift+tab":    {Code: tea.KeyTab, Mod: tea.ModShift},
		"ctrl+shift+a": {Code: 'a', Mod: tea.ModCtrl | tea.ModShift},
		"alt+a":        {Code: 'a', Mod: tea.ModAlt},
		"plain 4":      {Code: '4', Text: "4"},
		"enter":        {Code: tea.KeyEnter},
	} {
		if got := shiftedKey(k); got != k {
			t.Errorf("%s changed: %+v -> %+v", name, k, got)
		}
	}
}
