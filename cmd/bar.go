package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	keyStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#5C8D99"))
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("#3F6671"))
	warn     = lipgloss.NewStyle().Foreground(lipgloss.Color("#E5A15B"))
)

// minLabel is the least space worth giving the row label before dropping it.
const minLabel = 6

// barLayout is the bottom line: pager on the left, row label next to it and a
// clickable "? help" on the right.
type barLayout struct {
	text           string
	helpX0, helpX1 int // the help button, relative to the bar's left edge; -1 if absent
}

// viewErr is the load error affecting the rows on the current page.
func (m model) viewErr() error {
	lo, hi := 0, 1<<40 // everything, for continuously scrolled local sources
	if m.slice != nil {
		lo = m.pager.Start()
		hi = lo + m.pager.PerPage
	}
	return m.win.ErrIn(lo, hi)
}

// label is the status text: the last error, or where we are in the data.
func (m model) label() (text string, style lipgloss.Style) {
	if err := m.viewErr(); err != nil {
		return "error: " + err.Error() + "  (r: retry)", warn
	}
	n, exact := m.win.Len()
	approx := ""
	if !exact {
		approx = "~"
	}
	if m.slice != nil && m.pager.Visible() {
		start := m.pager.Start()
		count, _ := m.slice.Len()
		return fmt.Sprintf("rows %s–%s of %s%s", commas(start+1), commas(start+count), approx, commas(n)), dim
	}
	noun := "rows"
	if n == 1 && exact {
		noun = "row"
	}
	return fmt.Sprintf("%s%s %s", approx, commas(n), noun), dim
}

func helpButton(full bool) (string, int) {
	if full {
		return keyStyle.Render("?") + " " + dim.Render("help"), 6
	}
	return keyStyle.Render("?"), 1
}

func spaces(n int) string { return strings.Repeat(" ", max(n, 0)) }

// barLayout composes the bar for the given width, dropping the label and then
// the word "help" when there is not enough room.
func (m model) barLayout(width int) barLayout {
	pagerStr, pw := "", 0
	if m.slice != nil && m.pager.Visible() {
		pagerStr, pw = m.pager.View(), m.pager.Width()
	}
	gap := 0
	if pw > 0 {
		gap = 2
	}
	text, style := m.label()

	for _, full := range []bool{true, false} {
		hb, hw := helpButton(full)
		space := width - pw - gap - hw - 1
		if space < minLabel {
			continue
		}
		lbl := style.Render(ansi.Truncate(text, space, "…"))
		used := pw + gap + ansi.StringWidth(ansi.Strip(lbl))
		return barLayout{
			text:   pagerStr + spaces(gap) + lbl + spaces(width-used-hw) + hb,
			helpX0: width - hw, helpX1: width,
		}
	}
	// No room for a label: pager and a bare "?" if they fit, else the pager alone.
	hb, hw := helpButton(false)
	if pw+hw+1 <= width {
		return barLayout{text: pagerStr + spaces(width-pw-hw) + hb, helpX0: width - hw, helpX1: width}
	}
	return barLayout{text: ansi.Truncate(pagerStr, width, ""), helpX0: -1, helpX1: -1}
}

// commas formats 1234567 as "1,234,567".
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
