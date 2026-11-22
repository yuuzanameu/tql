package table

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFitTextMatchesTheGeneralRoutine(t *testing.T) {
	inputs := []string{
		"", "a", "ab", "hello world", "x", strings.Repeat("long text ", 10),
		"tab\there", "line\nbreak", "cr\r\nlf", "é", "日本語のテキスト", "mixed é ascii", "emoji 😀 ok",
		"\x1b[31mcoloured\x1b[0m", "trailing space ", " leading", "a\x7fb",
	}
	for _, s := range inputs {
		for w := 0; w <= 14; w++ {
			want := ansi.Truncate(oneLine.Replace(s), w, ellipsis)
			got, gw := fitText(s, w)
			if got != want || gw != ansi.StringWidth(want) {
				t.Errorf("fitText(%q, %d) = %q (%d), want %q (%d)", s, w, got, gw, want, ansi.StringWidth(want))
			}
		}
	}
}

func TestPaintersEqualLipglossRendering(t *testing.T) {
	st := DefaultStyles()
	texts := []string{" x ", "   hello   ", " a  longer cell value  ", "  (NULL)  ", "…"}
	for base := lookBase(0); base < lookBases; base++ {
		for fg := fgKind(0); fg < fgKinds; fg++ {
			cache := newPaintCache()
			style := st.lookStyle(base, fg)
			for _, s := range texts {
				if got, want := cache.get(st, base, fg).wrap(s), style.Render(s); got != want {
					t.Errorf("base %d fg %d %q:\n got %q\nwant %q", base, fg, s, got, want)
				}
			}
		}
	}
	var nilCache *paintCache // a Model built without New has no cache: it still draws
	if got, want := nilCache.get(st, lookRow, fgNone).wrap(" x "), st.Row.Render(" x "); got != want {
		t.Errorf("no cache: %q vs %q", got, want)
	}
}

func TestSpaces(t *testing.T) {
	for _, n := range []int{-3, 0, 1, 7, 512, 513, 2000} {
		if got := spaces(n); got != strings.Repeat(" ", max(n, 0)) {
			t.Errorf("spaces(%d) has length %d", n, len(got))
		}
	}
}

// wholeLineCut is how a line was drawn before only the edge cells were cut: draw
// every cell that touches the viewport, then cut the joined line.
func wholeLineCut(m Model, r int) string {
	var sb strings.Builder
	var cells []Cell
	loaded := false
	if r >= 0 {
		cells, loaded = m.row(r)
	}
	first := -1
	for c := range m.cols {
		start := m.colStart[c]
		end := start + m.cols[c].Width + 2*cellPad
		if end <= m.xOff {
			continue
		}
		if start >= m.xOff+m.viewW {
			break
		}
		if first < 0 {
			first = start
		}
		sb.WriteString(m.renderCellIn(cells, loaded, r, c))
	}
	if first < 0 {
		return ""
	}
	return ansi.Cut(sb.String(), m.xOff-first, m.xOff-first+m.viewW)
}

func TestCuttingOnlyTheEdgeCellsDrawsTheSameLine(t *testing.T) {
	m := wideTable(9, 61)
	for _, row := range []int{-1, 0, 2} {
		for x := 0; x <= m.totalW; x += 3 {
			m.xOff = min(x, max(m.totalW-m.viewW, 0))
			got, want := m.renderLine(row), wholeLineCut(m, row)
			if ansi.Strip(got) != ansi.Strip(want) {
				t.Fatalf("row %d, xOff %d: text differs\n got %q\nwant %q", row, m.xOff, ansi.Strip(got), ansi.Strip(want))
			}
			if ansi.StringWidth(got) != ansi.StringWidth(want) {
				t.Fatalf("row %d, xOff %d: width %d, want %d", row, m.xOff, ansi.StringWidth(got), ansi.StringWidth(want))
			}
		}
	}
}
