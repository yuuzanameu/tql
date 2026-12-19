package app

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/yuuzanameu/tql/internal/source/memory"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := t.TempDir() + "/" + name
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ---- the whole app on a JSON file ------------------------------------------

func jsonHarness(t *testing.T) *harness {
	t.Helper()
	data, err := os.ReadFile("../../testdata/example.json")
	if err != nil {
		t.Fatal(err)
	}
	src, err := memory.Open(writeFile(t, "example.json", string(data)), "")
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, src, 150, 30)
	h.collapseSidebar() // eight 28-wide columns need the room
	return h
}

func TestJSONFileInTheApp(t *testing.T) {
	h := jsonHarness(t)

	// Columns in first-appearance order across all objects; no type labels or
	// keys (a JSON file has none), but every column sortable.
	line := h.headerLine()
	last := -1
	for _, name := range []string{"id", "name", "city", "score", "active", "tags", "address", "notes"} {
		i := strings.Index(line, name)
		if i < 0 || i < last {
			t.Fatalf("column %q missing or out of order in %q", name, line)
		}
		last = i
	}
	if strings.Count(line, "▲") != 8 {
		t.Errorf("every column is sortable: %q", line)
	}
	if strings.ContainsAny(line, "⚷⚿") {
		t.Errorf("a JSON file has no keys: %q", line)
	}

	// Cells format themselves; missing keys and nulls are NULL; nested values are compact JSON.
	h.wantText("Asha Iyer")
	h.wantText("91.5")
	h.wantText("true")
	h.wantText(`["admin","beta"]`)
	h.wantText(`{"zip":"560001","country":`) // compact (the cell is cut at the column cap with …)
	if n := strings.Count(h.text(), "(NULL)"); n < 6 {
		t.Errorf("expected NULLs for missing and null values, saw %d", n)
	}
	h.wantText("[]") // an empty array is shown, not NULL
	h.wantNoText("pager")
	h.wantText("5 rows")
	h.wantNoText("‹") // a file is not paginated

	// Numbers are right-aligned: the single-digit id sits against the column's right edge.
	var idLine string
	for _, l := range h.screen() {
		if strings.Contains(l, "Asha Iyer") {
			idLine = strings.ReplaceAll(ansi.Cut(l, h.m.Shell().Rects().Bench.Min.X, ansi.StringWidth(l)), "▎", " ")
		}
	}
	f := strings.Fields(idLine)
	gap := strings.Index(idLine, "Asha") - (strings.Index(idLine, f[1]) + len(f[1]))
	if f[1] != "1" || gap < 3 {
		t.Errorf("id should be right aligned, line: %q", idLine)
	}
}

func TestSortingAJSONFile(t *testing.T) {
	h := jsonHarness(t)
	names := []string{"Asha", "Ben", "Chen", "Dara", "eli"}
	if got := h.order(names...); got != "Asha Ben Chen Dara eli" {
		t.Fatalf("file order: %s", got)
	}

	// id: numbers sort numerically (9 before 10), first click descending.
	h.clickArrow("id", 0)
	if got := h.order(names...); got != "Dara eli Chen Ben Asha" { // 10, 9, 3, 2, 1
		t.Errorf("id desc: %s", got)
	}
	h.clickArrow("id", 0)
	if got := h.order(names...); got != "Asha Ben Chen eli Dara" { // 1, 2, 3, 9, 10
		t.Errorf("id asc: %s", got)
	}
	h.unsort("id")
	if got := h.order(names...); got != "Asha Ben Chen Dara eli" {
		t.Errorf("id sort cleared: %s", got)
	}

	// score: NULL stays last in both directions.
	h.clickArrow("score", 0)
	if got := h.order(names...); got != "Asha eli Ben Dara Chen" { // 91.5, 88, 78, 64.25, NULL
		t.Errorf("score desc: %s", got)
	}
	h.clickArrow("score", 0)
	if got := h.order(names...); got != "Dara Ben eli Asha Chen" { // 64.25, 78, 88, 91.5, NULL
		t.Errorf("score asc: %s", got)
	}
	h.unsort("score")

	// Text sorts case-insensitively ("eli" among the capitalised names).
	h.clickArrow("name", 0)
	if got := h.order(names...); got != "eli Dara Chen Ben Asha" {
		t.Errorf("name desc: %s", got)
	}
	h.clickArrow("name", 0)
	if got := h.order(names...); got != "Asha Ben Chen Dara eli" {
		t.Errorf("name asc: %s", got)
	}
}

func TestRowCountLabelIsGrammatical(t *testing.T) {
	for _, c := range []struct {
		doc  string
		want string
	}{
		{`[{"a":1}]`, "1 row"},
		{`[{"a":1},{"a":2}]`, "2 rows"},
	} {
		src, err := memory.Open(writeFile(t, "x.json", c.doc), "")
		if err != nil {
			t.Fatal(err)
		}
		h := start(t, src, 100, 20)
		text := h.text()
		if !strings.Contains(text, c.want) || (c.want == "1 row" && strings.Contains(text, "1 rows")) {
			t.Errorf("want %q on screen:\n%s", c.want, text)
		}
	}
}
