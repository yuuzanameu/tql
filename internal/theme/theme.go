// Package theme holds what every part of the screen shares: the one colour
// that fills the whole app, and the pass that guarantees nothing is left
// unpainted.
//
// The app never changes the terminal's own background (Bubble Tea's
// View.BackgroundColor sends OSC 11, which redefines the terminal's *default*
// background). In a terminal with window opacity or blur that default is the
// part that turns translucent, so every cell is painted explicitly instead: an
// explicit colour stays opaque.
package theme

import (
	"image"
	"image/color"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// The palette is Solarized Dark, layered the way Beekeeper layers it: the
// panels around the work (the "chrome") are the lighter tone, the work itself
// sits on the darker ones. Hex strings are exported for packages that build
// their styles from strings.
const (
	HexBackground = "#00212A" // the app background: the rail and the empty space in the bench
	HexChrome     = "#073642" // panels: sidebar, tab bar, footer (Solarized base02)
	HexContent    = "#002B36" // the active tab and the table's even rows (Solarized base03)
	HexHeader     = "#0C343E" // the table header and the line numbers
	HexRaised     = "#1E4951" // what stands out on a panel: tooltips, the open item, selection
	HexHover      = "#0E3B47" // (older) the row under the pointer on a panel
	HexHighlight  = "#0F4A5A" // the highlighted row of a panel: pointer or keyboard cursor; the table's active cell colour
)

var (
	// Background is the darkest colour; everything else is drawn on top of it.
	Background color.Color = lipgloss.Color(HexBackground)
	Chrome     color.Color = lipgloss.Color(HexChrome)
	Content    color.Color = lipgloss.Color(HexContent)
	Header     color.Color = lipgloss.Color(HexHeader)
	Raised     color.Color = lipgloss.Color(HexRaised)
)

// Apply paints Background into every cell of the w×h screen that has no
// background of its own. Widgets colour what they draw; this guarantees there
// are no gaps between them (margins, padding, trailing space), and it does not
// depend on the terminal's own background.
// It also takes out the text cursor's mark (see Caret) and says where it was.
func Apply(content string, w, h int) (out string, caret image.Point, ok bool) {
	if w <= 0 || h <= 0 {
		return content, caret, false
	}
	canvas := paint(content, w, h, Background)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if cell := canvas.CellAt(x, y); cell != nil && isCaret(cell.Style.UnderlineColor) {
				plain := *cell
				plain.Style.UnderlineColor = nil
				canvas.SetCell(x, y, &plain)
				caret, ok = image.Pt(x, y), true // the last is the one on top
			}
		}
	}
	return canvas.Render(), caret, ok
}

// Paint gives bg to every cell of the w×h block that has no background yet.
// Colours a widget chose itself are kept.
func Paint(content string, w, h int, bg color.Color) string {
	if w <= 0 || h <= 0 {
		return content
	}
	return paint(content, w, h, bg).Render()
}

func paint(content string, w, h int, bg color.Color) *lipgloss.Canvas {
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewLayer(content))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := canvas.CellAt(x, y)
			switch {
			case cell == nil:
				canvas.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: bg}})
			case cell.Width > 0 && cell.Style.Bg == nil:
				filled := *cell
				filled.Style.Bg = bg
				canvas.SetCell(x, y, &filled)
			}
		}
	}
	return canvas
}
