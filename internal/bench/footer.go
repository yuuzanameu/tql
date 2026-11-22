package bench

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

// Footer is the bench's bottom line: pager on the left, row label next to it
// and a clickable "? help" on the right.
type Footer struct {
	Text               string
	HelpX0, HelpX1     int // the help button, relative to the footer's left edge; -1 if absent
	ViewerX0, ViewerX1 int // the { } button that toggles the JSON viewer; -1 if absent
}

// viewErr is the load error affecting the rows on the current page.
func (t *Tab) viewErr() error {
	lo, hi := 0, 1<<40 // everything, for continuously scrolled local sources
	if t.slice != nil {
		lo = t.pager.Start()
		hi = lo + t.pager.PerPage
	}
	return t.win.ErrIn(lo, hi)
}

// label is the status text: the last error, or where we are in the data.
func (t *Tab) label() (text string, style lipgloss.Style) {
	if err := t.viewErr(); err != nil {
		return "error: " + err.Error() + "  (r: retry)", warn
	}
	if t.editing {
		r := []rune(t.filterText)
		pos := min(t.filterPos, len(r))
		return "/ " + string(r[:pos]) + "▏" + string(r[pos:]), keyStyle
	}
	if t.status != "" {
		return t.status, keyStyle
	}
	if t.filterText != "" {
		shown, _ := t.filter.Len()
		where := ""
		if t.slice != nil {
			where = " on this page"
		}
		return fmt.Sprintf("filter %q: %s of %s rows%s  (esc clears)", t.filterText, commas(shown), commas(t.filter.Total()), where), keyStyle
	}
	n, exact := t.win.Len()
	approx := ""
	if !exact {
		approx = "~"
	}
	if t.slice != nil && t.pager.Visible() {
		start := t.pager.Start()
		count, _ := t.slice.Len()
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

// viewerButton is the { } toggle: lit while the viewer is open.
func viewerButton(open bool) (string, int) {
	if open {
		return warn.Bold(true).Render("{ }"), 3
	}
	return keyStyle.Render("{ }"), 3
}

// Footer composes the footer for the given width, dropping the viewer button, the
// label and the word "help" (in that order of mercy) when there is not enough room.
func (t *Tab) Footer(width int) Footer {
	pagerStr, pw := "", 0
	if t.slice != nil && t.pager.Visible() {
		pagerStr, pw = t.pager.View(), t.pager.Width()
	}
	gap := 0
	if pw > 0 {
		gap = 2
	}
	text, style := t.label()
	return compose(pagerStr, pw, gap, text, style, width, true, t.viewerOpen)
}

// emptyFooter is the footer when no tab is open: only the help button.
func emptyFooter(width int) Footer {
	return compose("", 0, 0, "", dim, width, false, false)
}

func compose(pagerStr string, pw, gap int, text string, style lipgloss.Style, width int, withViewer, viewerOn bool) Footer {
	for _, v := range []bool{withViewer, false} {
		for _, full := range []bool{true, false} {
			hb, hw := helpButton(full)
			vb, vw := "", 0
			if v {
				vb, vw = viewerButton(viewerOn)
				vw += 2 // and the gap before the help button
			}
			space := width - pw - gap - hw - vw - 1
			if space < minLabel && text != "" {
				continue
			}
			lbl := ""
			if text != "" {
				lbl = style.Render(ansi.Truncate(text, space, "…"))
			}
			used := pw + gap + ansi.StringWidth(ansi.Strip(lbl))
			if hw+vw+used > width {
				continue
			}
			f := Footer{HelpX0: width - hw, HelpX1: width, ViewerX0: -1, ViewerX1: -1}
			body := pagerStr + spaces(gap) + lbl + spaces(width-used-hw-vw)
			if v {
				f.ViewerX0, f.ViewerX1 = width-hw-vw, width-hw-vw+3
				body += vb + spaces(2)
			}
			f.Text = body + hb
			return f
		}
	}
	// No room for a label: pager and a bare "?" if they fit, else the pager alone.
	hb, hw := helpButton(false)
	if pw+hw+1 <= width {
		return Footer{Text: pagerStr + spaces(width-pw-hw) + hb, HelpX0: width - hw, HelpX1: width, ViewerX0: -1, ViewerX1: -1}
	}
	return Footer{Text: ansi.Truncate(pagerStr, width, ""), HelpX0: -1, HelpX1: -1, ViewerX0: -1, ViewerX1: -1}
}

// commas formats 1234567 as "1,234,567".
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
