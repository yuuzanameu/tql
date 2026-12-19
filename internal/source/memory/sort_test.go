package memory

import (
	"context"
	"strings"
	"testing"

	"github.com/yuuzanameu/tql/internal/source"
)

// col returns column j of the rows of a sorted fetch, as text ("NULL" for nulls).
func col(t *testing.T, s *Source, j int, keys ...source.SortKey) []string {
	t.Helper()
	p, err := s.Fetch(context.Background(), source.Query{Sort: keys})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range p.Rows {
		if r[j].Null {
			out = append(out, "NULL")
		} else {
			out = append(out, r[j].Text)
		}
	}
	return out
}

func asc(c string) source.SortKey  { return source.SortKey{Column: c} }
func desc(c string) source.SortKey { return source.SortKey{Column: c, Desc: true} }

func join(v []string) string { return strings.Join(v, " ") }

func TestSortTextIsCaseInsensitive(t *testing.T) {
	s := load(t, "name\nbanana\nApple\ncherry\napple\n")
	if got := join(col(t, s, 0, asc("name"))); got != "Apple apple banana cherry" {
		t.Errorf("asc: %s", got)
	}
	if got := join(col(t, s, 0, desc("name"))); got != "cherry banana apple Apple" {
		t.Errorf("desc: %s", got)
	}
}

func TestNumbersInTextColumnsSortNumerically(t *testing.T) {
	s := load(t, "id,code\n10,x\n2,y\n1,z\n,w\n33,v\n")
	// Every non-empty id parses as a number, so 2 comes before 10, and the
	// empty cell is last in both directions.
	if got := join(col(t, s, 0, asc("id"))); got != "1 2 10 33 " {
		t.Errorf("asc: %q", got)
	}
	if got := join(col(t, s, 0, desc("id"))); got != "33 10 2 1 " {
		t.Errorf("desc: %q", got)
	}
	// One non-number makes the column text again: lexical order.
	s = load(t, "id\n10\n2\nn/a\n")
	if got := join(col(t, s, 0, asc("id"))); got != "10 2 n/a" {
		t.Errorf("mixed column stays lexical: %s", got)
	}
}

func TestNullsAreLastInBothDirections(t *testing.T) {
	sch := source.Schema{Columns: []source.Column{{Name: "v", Kind: source.KindText, Flags: source.Sortable}}, KeyCol: -1}
	s := New(sch, [][]source.Value{{{Text: "b"}}, {{Null: true}}, {{Text: "a"}}, {{Null: true}}, {{Text: "c"}}})
	if got := join(col(t, s, 0, asc("v"))); got != "a b c NULL NULL" {
		t.Errorf("asc: %s", got)
	}
	if got := join(col(t, s, 0, desc("v"))); got != "c b a NULL NULL" {
		t.Errorf("desc: %s", got)
	}
	// A declared number column sorts numerically, and unparseable values count as NULL.
	sch.Columns[0].Kind = source.KindNumber
	s = New(sch, [][]source.Value{{{Text: "10"}}, {{Text: "oops"}}, {{Text: "9"}}, {{Text: "100"}}})
	if got := join(col(t, s, 0, asc("v"))); got != "9 10 100 oops" {
		t.Errorf("number column: %s", got)
	}
}

func TestMultiKeySortIsStable(t *testing.T) {
	s := load(t, "city,name,n\nB,x,1\nA,y,2\nB,w,3\nA,y,4\nB,x,5\n")
	if got := join(col(t, s, 2, asc("city"), desc("name"))); got != "2 4 1 5 3" {
		// A: y,y (ties keep file order 2,4); B: x,x (1,5) then w (3)
		t.Errorf("city asc, name desc: %s", got)
	}
	// Ties keep the original order: sorting by city alone leaves each group as in the file.
	if got := join(col(t, s, 2, asc("city"))); got != "2 4 1 3 5" {
		t.Errorf("city only: %s", got)
	}
	// No keys: the original order.
	if got := join(col(t, s, 2)); got != "1 2 3 4 5" {
		t.Errorf("unsorted: %s", got)
	}
}

func TestSortPagesAreConsistent(t *testing.T) {
	var b strings.Builder
	b.WriteString("n\n")
	for _, v := range []string{"5", "3", "9", "1", "7", "2", "8"} {
		b.WriteString(v + "\n")
	}
	s := load(t, b.String())
	var got []string
	for off := 0; off < 7; off += 3 {
		p, err := s.Fetch(context.Background(), source.Query{Sort: []source.SortKey{asc("n")}, Offset: off, Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range p.Rows {
			got = append(got, r[0].Text)
		}
	}
	if join(got) != "1 2 3 5 7 8 9" {
		t.Errorf("paged sorted order: %v", got)
	}
}

func TestSortErrors(t *testing.T) {
	s := load(t, "a,b,c,d\n1,2,3,4\n")
	ctx := context.Background()
	bad := [][]source.SortKey{
		{asc("nope")},
		{asc("a"), asc("a")},
		{asc("a"), asc("b"), asc("c"), asc("d")}, // more than MaxSortKeys
	}
	for _, keys := range bad {
		if _, err := s.Fetch(ctx, source.Query{Sort: keys}); err == nil {
			t.Errorf("sort %v should fail", keys)
		}
	}
}

func TestSortDoesNotDisturbTheOriginalOrder(t *testing.T) {
	s := load(t, "n\n3\n1\n2\n")
	col(t, s, 0, asc("n"))
	if got := join(col(t, s, 0)); got != "3 1 2" {
		t.Errorf("unsorted after a sorted fetch: %s", got)
	}
	sch, _ := s.Schema(context.Background())
	if sch.Columns[0].Flags&source.Sortable == 0 {
		t.Error("CSV columns are sortable")
	}
	if s.Caps().MaxSortKeys != MaxSortKeys {
		t.Error("caps should advertise sorting")
	}
}
