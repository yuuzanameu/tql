package app

import (
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// usShift is what shift makes of the keys that are not letters, on a US layout. It
// is only the fallback for a terminal (or a multiplexer in front of one) that reports
// "the 4 key, with shift held" and never says it typed "$".
var usShift = map[rune]rune{
	'1': '!', '2': '@', '3': '#', '4': '$', '5': '%', '6': '^', '7': '&', '8': '*', '9': '(', '0': ')',
	'-': '_', '=': '+', '[': '{', ']': '}', '\\': '|', ';': ':', '\'': '"', ',': '<', '.': '>', '/': '?', '`': '~',
}

// shiftedKey gives a shifted printable key the character it types. Terminals differ:
// some send the character ("$"), some send the key and the shift ("4" + shift, which the
// parser then reads as the plain "4"), some send both. After this they all look alike,
// so "$", "A", "|", "?" and the other shifted bindings match whatever is in between.
func shiftedKey(k tea.KeyPressMsg) tea.KeyPressMsg {
	if k.Mod != tea.ModShift || k.Code < 0x20 || k.Code > unicode.MaxRune {
		return k
	}
	// The text the terminal gave is the key's own, unshifted, or none.
	if k.Text != "" && k.Text != string(k.Code) {
		return k
	}
	want := k.ShiftedCode
	if want == 0 {
		switch {
		case unicode.IsLower(k.Code):
			want = unicode.ToUpper(k.Code)
		case usShift[k.Code] != 0:
			want = usShift[k.Code]
		default:
			return k // nothing known to make of it (already shifted, or a key without a pair)
		}
	}
	k.Code, k.Text, k.Mod, k.ShiftedCode = want, string(want), 0, 0
	return k
}
