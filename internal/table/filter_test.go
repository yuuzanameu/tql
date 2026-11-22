package table

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func people() [][]string {
	return [][]string{
		{"1", "Ann Lee", "lima"},
		{"2", "bob", "Oslo"},
		{"3", "Cy", "lima"},
		{"4", "dee", "OSLO"},
	}
}

func rowsOf(f *Filter) []string {
	var out []string
	n, _ := f.Len()
	for i := 0; i < n; i++ {
		c, _ := f.Row(i)
		out = append(out, c[0].Text)
	}
	return out
}

func TestFilterIsTransparentWithoutAQuery(t *testing.T) {
	f := NewFilter(NewStaticData(people()), nil)
	if f.Active() {
		t.Error("no query, not active")
	}
	if n, _ := f.Len(); n != 4 || fmt.Sprint(rowsOf(f)) != "[1 2 3 4]" {
		t.Errorf("all rows: %v", rowsOf(f))
	}
	if src, ok := f.Source(2); !ok || src != 2 {
		t.Error("identity mapping")
	}
}

func TestFilterMatchesAnyCellIgnoringCase(t *testing.T) {
	f := NewFilter(NewStaticData(people()), nil)
	f.SetQuery("OSLO")
	if got := fmt.Sprint(rowsOf(f)); got != "[2 4]" {
		t.Errorf("oslo in any case: %s", got)
	}
	f.SetQuery("ann")
	if got := fmt.Sprint(rowsOf(f)); got != "[1]" {
		t.Errorf("a substring of a cell: %s", got)
	}
	f.SetQuery("3")
	if got := fmt.Sprint(rowsOf(f)); got != "[3]" {
		t.Errorf("any column, including the id: %s", got)
	}
	f.SetQuery("zzz")
	if n, exact := f.Len(); n != 0 || !exact {
		t.Errorf("nothing matches: %d", n)
	}
	if f.Total() != 4 {
		t.Error("the total is the unfiltered count")
	}
	f.SetQuery("")
	if n, _ := f.Len(); n != 4 {
		t.Error("clearing restores every row")
	}
}

func TestFilterMapsRowsBackToTheSource(t *testing.T) {
	f := NewFilter(NewStaticData(people()), nil)
	f.SetQuery("lima")
	for i, want := range []int{0, 2} {
		if src, ok := f.Source(i); !ok || src != want {
			t.Errorf("filtered row %d is source row %d, got %d", i, want, src)
		}
	}
	if _, ok := f.Source(2); ok {
		t.Error("past the end")
	}
	if f.RowBase() != 0 {
		t.Error("a filtered view numbers its rows from 1")
	}
}

func TestFilterRebuildsWhenTheRowsChange(t *testing.T) {
	d := &growing{rows: [][]Cell{{{Text: "apple"}}}}
	ver := 0
	f := NewFilter(d, func() int { return ver })
	f.SetQuery("ap")
	if n, _ := f.Len(); n != 1 {
		t.Fatal("one match")
	}
	d.rows = append(d.rows, []Cell{{Text: "grape"}})
	if n, _ := f.Len(); n != 1 {
		t.Error("nothing told it the rows changed: the cached answer stands")
	}
	ver++
	if n, _ := f.Len(); n != 2 {
		t.Errorf("a new version rebuilds: %d", n)
	}
}

func TestFilterSkipsRowsThatHaveNotLoaded(t *testing.T) {
	d := &growing{rows: [][]Cell{{{Text: "apple"}}, nil, {{Text: "apricot"}}}, missing: map[int]bool{1: true}}
	f := NewFilter(d, nil)
	f.SetQuery("ap")
	if got := fmt.Sprint(rowsOf(f)); got != "[apple apricot]" {
		t.Errorf("only loaded rows can match: %v", got)
	}
}

func TestFilterIgnoresNulls(t *testing.T) {
	d := &growing{rows: [][]Cell{{{Null: true, Text: "match"}}, {{Text: "match"}}}}
	f := NewFilter(d, nil)
	f.SetQuery("match")
	if n, _ := f.Len(); n != 1 {
		t.Errorf("a NULL cell has no text to match: %d rows", n)
	}
}

// growing is a Data whose rows a test can change.
type growing struct {
	rows    [][]Cell
	missing map[int]bool
}

func (g *growing) Len() (int, bool) { return len(g.rows), true }
func (g *growing) Row(i int) ([]Cell, bool) {
	if i < 0 || i >= len(g.rows) || g.missing[i] {
		return nil, false
	}
	return g.rows[i], true
}
func (g *growing) Want(int, int) tea.Cmd { return nil }

func TestMatchColFindsTheFirstMatchingCellOfARow(t *testing.T) {
	f := NewFilter(NewStaticData(people()), nil)
	f.SetQuery("lima")
	if col, ok := f.MatchCol(0); !ok || col != 2 {
		t.Errorf("Ann's lima is column 2: %d %v", col, ok)
	}
	f.SetQuery("3")
	if col, ok := f.MatchCol(0); !ok || col != 0 {
		t.Errorf("the id column: %d %v", col, ok)
	}
	if _, ok := f.MatchCol(5); ok {
		t.Error("no such row")
	}
	f.SetQuery("")
	if _, ok := f.MatchCol(0); ok {
		t.Error("no filter, no match")
	}
	f.SetQuery("OSLO")
	if !f.Matches("Oslo, Norway") || f.Matches("lima") {
		t.Error("Matches is a case-insensitive substring test")
	}
}
