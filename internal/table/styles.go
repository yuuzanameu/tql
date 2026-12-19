package table

import (
	"image/color"

	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"

	"github.com/yuuzanameu/tql/internal/theme"
)

// Styles holds every look the table can have. Each cell style is a complete
// style (foreground + background), so the table never has to layer styles.
type Styles struct {
	Header lipgloss.Style // column titles
	Row    lipgloss.Style // even rows
	AltRow lipgloss.Style // odd rows (zebra)
	Hover  lipgloss.Style // cell under the mouse pointer
	Active lipgloss.Style // the keyboard/click "active cell"

	// Gutter is the frozen line-number column; GutterActive marks the active row.
	Gutter       lipgloss.Style
	GutterActive lipgloss.Style

	// PlaceholderFG colours the "…" shown in rows that have not loaded yet.
	PlaceholderFG color.Color

	// Header decorations and value styles.
	HeaderLabel color.Color // the type label after a column name
	KeyPK       color.Color // primary-key glyph
	KeyFK       color.Color // foreign-key glyph
	SortActive  color.Color // the arrow of a sorted column
	SortIdle    color.Color // the faint ↕ on sortable headers, and the multi-sort digit
	SortHover   color.Color // that ↕ while the pointer is over the header
	NullFG      color.Color // "(NULL)"

	// ActiveEdge, if set, is a one-cell glyph drawn in the active cell's left
	// padding (an accent bar) in EdgeColor.
	ActiveEdge string
	EdgeColor  color.Color

	// A column selected by clicking its header: the header gets ColHeader and
	// every cell in the column gets ColSelected.
	ColHeader   lipgloss.Style
	ColSelected lipgloss.Style

	// MatchFG colours the text of a cell that matches a standing filter.
	MatchFG color.Color

	// Selected is a cell inside a v / V selection (the active cell keeps Active).
	Selected lipgloss.Style

	// StripBG fills the empty half of the row that holds the thin horizontal
	// scrollbar: set it to the colour of what is directly below the table.
	StripBG color.Color

	ScrollTrack lipgloss.Style
	// ScrollThumbActive is the thumb while it is being dragged.
	ScrollThumb       lipgloss.Style
	ScrollThumbActive lipgloss.Style

	Help help.Styles
}

// Beekeeper-flavoured dark teal palette.
const (
	colText   = "#D7E3E6"
	colRow    = "#042E38"
	colAltRow = "#002B36"
	colHover  = "#0F4A5A"
)

func cell(fg, bg string) lipgloss.Style {
	return lipgloss.NewStyle().Inline(true).Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg))
}

// DefaultStyles is the Beekeeper-flavoured dark teal theme.
func DefaultStyles() Styles {
	h := help.DefaultDarkStyles()
	key := lipgloss.NewStyle().Foreground(lipgloss.Color("#5C8D99"))
	desc := lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color("#2A4A53"))
	h.ShortKey, h.FullKey = key, key
	h.ShortDesc, h.FullDesc = desc, desc
	h.ShortSeparator, h.FullSeparator, h.Ellipsis = sep, sep, sep

	return Styles{
		Header: cell("#93A1A1", theme.HexHeader).Bold(true),
		Row:    cell(colText, colRow),
		AltRow: cell(colText, colAltRow),
		Hover:  cell(colText, colHover),

		PlaceholderFG: lipgloss.Color("#2F5560"),

		HeaderLabel: lipgloss.Color("#4F7480"),
		KeyPK:       lipgloss.Color("#5FA8D3"), // blue-teal
		KeyFK:       lipgloss.Color("#FFB454"), // amber
		SortActive:  lipgloss.Color("#FFD479"),
		SortIdle:    lipgloss.Color("#3F6671"),
		SortHover:   lipgloss.Color("#7FA6B0"),
		NullFG:      lipgloss.Color("#3F6671"),

		Gutter:       cell("#657B83", theme.HexHeader),
		GutterActive: cell("#FFD479", theme.HexHeader).Bold(true),

		// Brighter teal fill + amber accent bar on the left.
		Active:     cell("#FFE08A", "#0F4A5A").Bold(true),
		ActiveEdge: "▎",
		EdgeColor:  lipgloss.Color("#FFB454"),

		// Faint column tint + amber header.
		ColHeader:   cell("#FFD479", theme.HexRaised).Bold(true),
		ColSelected: cell(colText, "#073A46"),
		Selected:    cell("#EEE8D5", "#0A4455"),
		MatchFG:     lipgloss.Color("#FFC857"),

		StripBG: theme.Chrome,

		ScrollTrack:       lipgloss.NewStyle().Inline(true).Background(lipgloss.Color(theme.HexChrome)),
		ScrollThumb:       lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#2F6F7E")),
		ScrollThumbActive: lipgloss.NewStyle().Inline(true).Background(lipgloss.Color("#4F93A3")),

		Help: h,
	}
}
