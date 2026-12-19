package theme

import "image/color"

// A one-line box says where its text cursor is by marking the cell the cursor is
// just before, and the program puts the terminal's real cursor there: a bar that
// takes no cell of its own. The mark is an underline colour with no underline, so
// it shows as nothing, measures as nothing, and unlike a style can be put inside
// text that another style is wrapped around. Apply takes it out again.
const (
	caretOn  = "\x1b[58;2;1;2;3m"
	caretOff = "\x1b[59m"
)

// Caret marks cell (one character; "" for the end of the text) as the cursor's.
func Caret(cell string) string {
	if cell == "" {
		cell = " "
	}
	return caretOn + cell + caretOff
}

func isCaret(c color.Color) bool {
	if c == nil {
		return false
	}
	r, g, b, _ := c.RGBA()
	return r>>8 == 1 && g>>8 == 2 && b>>8 == 3
}
