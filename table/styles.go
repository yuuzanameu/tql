package table

import (
	"image/color"

	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"
)

// Styles holds every look the table can have. Each cell style is a complete
// style (foreground + background), so the table never has to layer styles.
type Styles struct {
	Header lipgloss.Style // column titles
	Row    lipgloss.Style // even rows
	AltRow lipgloss.Style // odd rows (zebra)
	Hover  lipgloss.Style // cell under the mouse pointer
	Active lipgloss.Style // the keyboard/click "active cell"

	// OutlineColor draws top and bottom edges on the active cell using
	// coloured underlines. Set it to nil to disable the outline.
	OutlineColor color.Color

	ScrollTrack lipgloss.Style
	ScrollThumb lipgloss.Style
	// ScrollThumbActive is the thumb while it is being dragged.
	ScrollThumbActive lipgloss.Style

	Help help.Styles
}

// DefaultStyles is a Beekeeper-flavoured dark teal theme.
func DefaultStyles() Styles {
	var (
		fg      = lipgloss.Color("#D7E3E6")
		rowBG   = lipgloss.Color("#042E38")
		altBG   = lipgloss.Color("#002B36")
		hoverBG = lipgloss.Color("#08323D")
		activBG = lipgloss.Color("#0C353E")
	)

	h := help.DefaultDarkStyles()
	key := lipgloss.NewStyle().Foreground(lipgloss.Color("#5C8D99"))
	desc := lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color("#2A4A53"))
	h.ShortKey, h.FullKey = key, key
	h.ShortDesc, h.FullDesc = desc, desc
	h.ShortSeparator, h.FullSeparator, h.Ellipsis = sep, sep, sep

	return Styles{
		Header: lipgloss.NewStyle().Inline(true).Bold(true).
			Foreground(lipgloss.Color("#7FA6B0")).Background(lipgloss.Color("#00212A")),
		Row:    lipgloss.NewStyle().Inline(true).Foreground(fg).Background(rowBG),
		AltRow: lipgloss.NewStyle().Inline(true).Foreground(fg).Background(altBG),
		Hover:  lipgloss.NewStyle().Inline(true).Foreground(fg).Background(hoverBG),
		Active: lipgloss.NewStyle().Inline(true).Bold(true).
			Foreground(lipgloss.Color("#FFD479")).Background(activBG),

		OutlineColor: lipgloss.Color("#B58A2B"),

		ScrollTrack:       lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#04242C")),
		ScrollThumb:       lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#2F6F7E")),
		ScrollThumbActive: lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#4F93A3")),

		Help: h,
	}
}
