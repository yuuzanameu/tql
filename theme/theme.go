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
	"image/color"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// Background fills the whole application: the rail, the sidebar, the divider,
// the tab bar, and every cell no widget painted itself. It is the darkest colour
// of the theme; everything else is drawn on top of it.
var Background color.Color = lipgloss.Color("#00212A")

// Apply paints Background into every cell of the w×h screen that has no
// background of its own. Widgets colour what they draw; this guarantees there
// are no gaps between them (a divider, margins, padding, trailing space), and it
// does not depend on the terminal's own background.
func Apply(content string, w, h int) string {
	if w <= 0 || h <= 0 {
		return content
	}
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewLayer(content))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cell := canvas.CellAt(x, y)
			switch {
			case cell == nil:
				canvas.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: Background}})
			case cell.Width > 0 && cell.Style.Bg == nil:
				filled := *cell
				filled.Style.Bg = Background
				canvas.SetCell(x, y, &filled)
			}
		}
	}
	return canvas.Render()
}
