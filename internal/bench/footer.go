package bench

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/schemaview"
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
	SchemaX0, SchemaX1 int // the "schema" button; -1 if absent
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
	if t.notice != "" {
		return t.notice, warn
	}
	if t.query != nil {
		text, style = t.queryFooter()
		if t.EditorFocused() && t.benchFocused { // the mode, as Vim shows it
			text = strings.TrimRight(t.EditorMode()+"  "+text, " ")
		}
		return text, style
	}
	return t.dataLabel()
}

// queryFooter is what a query tab's footer says apart from the editor's mode.
func (t *Tab) queryFooter() (text string, style lipgloss.Style) {
	if t.status != "" && !t.query.running { // "copied 3 rows", "nothing to run"
		return t.status, keyStyle
	}
	if text, style, ok := t.queryLabel(); ok {
		return text, style
	}
	text, style = t.dataLabel()
	return text + t.querySuffix(), style
}

// dataLabel is the label of a tab that shows data.
func (t *Tab) dataLabel() (text string, style lipgloss.Style) {
	if err := t.viewErr(); err != nil {
		return "error: " + err.Error() + "  (r: retry)", warn
	}
	if t.schemaOpen {
		if t.status != "" {
			return t.status, keyStyle
		}
		if t.schemaView.State() == schemaview.Failed {
			return t.schemaView.Summary(), warn
		}
		return t.schemaView.Summary(), dim
	}
	if t.editing {
		return "/ " + t.filterIn.Render(), keyStyle
	}
	if t.status != "" {
		return t.status, keyStyle
	}
	if t.filterIn.Value() != "" {
		shown, _ := t.filter.Len()
		where := ""
		if t.slice != nil {
			where = " on this page"
		}
		return fmt.Sprintf("filter %q: %s of %s rows%s  (esc clears)", t.filterIn.Value(), commas(shown), commas(t.filter.Total()), where), keyStyle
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

// schemaButton shows the object's structure: lit while it is showing.
func schemaButton(open bool) (string, int) {
	if open {
		return warn.Bold(true).Render("schema"), 6
	}
	return keyStyle.Render("schema"), 6
}

// Footer composes the footer for the given width. When there is not enough room it
// drops, in this order of mercy: the { } button, the schema button, the label and the
// word "help".
func (t *Tab) Footer(width int) Footer {
	pagerStr, pw := "", 0
	if !t.schemaOpen && t.slice != nil && t.pager.Visible() {
		pagerStr, pw = t.pager.View(), t.pager.Width()
	}
	gap := 0
	if pw > 0 {
		gap = 2
	}
	text, style := t.label()
	b := buttons{viewer: !t.schemaOpen, viewerOn: t.viewerOpen, schema: true, schemaOn: t.schemaOpen}
	if t.query != nil { // no structure to show; the viewer needs a result
		b.schema, b.viewer = false, t.query.shown
	}
	return compose(pagerStr, pw, gap, text, style, width, b)
}

// emptyFooter is the footer when no tab is open: only the help button.
func emptyFooter(width int) Footer { return noticeFooter(width, "") }

// noticeFooter is the footer with no tab open, saying something if there is a notice.
func noticeFooter(width int, notice string) Footer {
	return compose("", 0, 0, notice, warn, width, buttons{})
}

// buttons says which of the footer's buttons are wanted and whether they are lit.
type buttons struct{ viewer, viewerOn, schema, schemaOn bool }

func compose(pagerStr string, pw, gap int, text string, style lipgloss.Style, width int, want buttons) Footer {
	variants := []buttons{want}
	if want.viewer {
		v := want
		v.viewer = false
		variants = append(variants, v)
	}
	if want.schema {
		v := want
		v.viewer, v.schema = false, false
		variants = append(variants, v)
	}
	for _, b := range variants {
		for _, full := range []bool{true, false} {
			hb, hw := helpButton(full)
			vb, vw := "", 0
			if b.viewer {
				vb, vw = viewerButton(b.viewerOn)
				vw += 2 // and the gap after it
			}
			sb, sw := "", 0
			if b.schema {
				sb, sw = schemaButton(b.schemaOn)
				sw += 2
			}
			space := width - pw - gap - hw - vw - sw - 1
			if space < minLabel && text != "" {
				continue
			}
			lbl := ""
			if text != "" {
				lbl = style.Render(ansi.Truncate(text, space, "…"))
			}
			used := pw + gap + ansi.StringWidth(ansi.Strip(lbl))
			if hw+vw+sw+used > width {
				continue
			}
			f := Footer{HelpX0: width - hw, HelpX1: width, ViewerX0: -1, ViewerX1: -1, SchemaX0: -1, SchemaX1: -1}
			body := pagerStr + spaces(gap) + lbl + spaces(width-used-hw-vw-sw)
			if b.schema {
				f.SchemaX0, f.SchemaX1 = width-hw-vw-sw, width-hw-vw-sw+6
				body += sb + spaces(2)
			}
			if b.viewer {
				f.ViewerX0, f.ViewerX1 = width-hw-vw, width-hw-vw+3
				body += vb + spaces(2)
			}
			f.Text = body + hb
			return f
		}
	}
	// No room for a label: pager and a bare "?" if they fit, else the pager alone.
	hb, hw := helpButton(false)
	none := Footer{HelpX0: -1, HelpX1: -1, ViewerX0: -1, ViewerX1: -1, SchemaX0: -1, SchemaX1: -1}
	if pw+hw+1 <= width {
		none.Text, none.HelpX0, none.HelpX1 = pagerStr+spaces(width-pw-hw)+hb, width-hw, width
		return none
	}
	none.Text = ansi.Truncate(pagerStr, width, "")
	return none
}

// commas formats 1234567 as "1,234,567".
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
