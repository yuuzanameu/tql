// Package fake is a deterministic, configurable Source for development and
// tests: any number of rows, artificial latency, failure injection and a
// record of every query it served.
package fake

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yuuzanameu/tql/internal/source"
)

// MaxLimit mimics a remote source with a page cap (Typesense serves at most 250).
const MaxLimit = 250

// Source generates rows on demand; nothing is stored, so 5M rows cost nothing.
type Source struct {
	Rows    int
	Cols    int // number of columns; 0 means the default of 8
	Latency time.Duration
	// Fail, if set, is consulted on every Fetch; a non-nil error is returned.
	Fail func(source.Query) error

	mu    sync.Mutex
	calls []source.Query
}

var _ source.Source = (*Source)(nil)

func New(rows int) *Source { return &Source{Rows: rows} }

// Calls returns a copy of every query Fetch has received, in order.
func (s *Source) Calls() []source.Query {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]source.Query(nil), s.calls...)
}

// baseColumns carry the metadata a real source would: key flags, type labels,
// nullability, so headers and NULL styling can be exercised.
var baseColumns = []source.Column{
	{Name: "id", Label: "int64", Kind: source.KindNumber, Flags: source.PrimaryKey | source.Sortable},
	{Name: "name", Label: "string", Kind: source.KindText},
	{Name: "email", Label: "string", Kind: source.KindText},
	{Name: "city", Label: "string", Kind: source.KindText, Flags: source.Reference, Ref: "cities.name"},
	{Name: "amount", Label: "float", Kind: source.KindNumber},
	{Name: "notes", Label: "string", Kind: source.KindText, Flags: source.Nullable},
	{Name: "active", Label: "bool", Kind: source.KindBool},
	{Name: "created", Label: "date", Kind: source.KindTime},
}

func (s *Source) numCols() int {
	if s.Cols > 0 {
		return s.Cols
	}
	return len(baseColumns)
}

func (s *Source) Schema(context.Context) (source.Schema, error) {
	cols := make([]source.Column, s.numCols())
	for i := range cols {
		if i < len(baseColumns) {
			cols[i] = baseColumns[i]
		} else {
			cols[i] = source.Column{Name: fmt.Sprintf("field_%d", i+1), Label: "string", Kind: source.KindText}
		}
	}
	return source.Schema{Columns: cols, KeyCol: 0}, nil
}

// Caps: it can sort by id only (the one column whose order is cheap to
// generate for millions of rows), one key at a time.
func (s *Source) Caps() source.Caps { return source.Caps{MaxLimit: MaxLimit, MaxSortKeys: 1} }

func (s *Source) Fetch(ctx context.Context, q source.Query) (source.Page, error) {
	s.mu.Lock()
	s.calls = append(s.calls, q)
	s.mu.Unlock()

	if q.Limit <= 0 || q.Limit > MaxLimit {
		return source.Page{}, fmt.Errorf("fake source: limit %d outside 1..%d", q.Limit, MaxLimit)
	}
	if q.Offset < 0 {
		return source.Page{}, fmt.Errorf("fake source: negative offset %d", q.Offset)
	}
	desc := false
	if len(q.Sort) > 0 {
		if len(q.Sort) > 1 || q.Sort[0].Column != "id" {
			return source.Page{}, fmt.Errorf("fake source: can only sort by id, got %v", q.Sort)
		}
		desc = q.Sort[0].Desc
	}
	if s.Fail != nil {
		if err := s.Fail(q); err != nil {
			return source.Page{}, err
		}
	}
	if s.Latency > 0 {
		select {
		case <-time.After(s.Latency):
		case <-ctx.Done():
			return source.Page{}, ctx.Err()
		}
	}

	lo := min(q.Offset, s.Rows)
	hi := min(lo+q.Limit, s.Rows)
	rows := make([][]source.Value, 0, hi-lo)
	for i := lo; i < hi; i++ {
		idx := i
		if desc {
			idx = s.Rows - 1 - i // sorting by id descending just reverses the generated order
		}
		rows = append(rows, row(idx, s.numCols()))
	}
	return source.Page{Rows: rows, Offset: lo, Total: source.Total{N: s.Rows, Exact: true, Known: true}}, nil
}

var (
	first  = []string{"Asha", "Ben", "Chen", "Dara", "Eli", "Farah", "Gus", "Hana"}
	last   = []string{"Iyer", "Jones", "Khan", "Lopez", "Mori", "Nair", "Okafor", "Park"}
	cities = []string{"Bengaluru", "Chennai", "Delhi", "Mumbai", "Pune", "Hyderabad"}
	base   = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
)

// row is a pure function of i, so tests can predict any cell.
func row(i, ncols int) []source.Value {
	f, l := first[i%len(first)], last[(i/len(first))%len(last)]
	notes := fmt.Sprintf("Row %d. %s", i+1, strings.Repeat("lorem ipsum dolor sit amet ", 1+i%4))
	vals := []string{
		fmt.Sprint(i + 1),
		f + " " + l,
		strings.ToLower(f+"."+l) + "@example.com",
		cities[i%len(cities)],
		fmt.Sprintf("%d.%02d", (i*37)%10000, (i*13)%100),
		strings.TrimSpace(notes),
		fmt.Sprint(i%3 != 0),
		base.AddDate(0, 0, i%3650).Format("2006-01-02"),
	}
	out := make([]source.Value, ncols)
	defer func() {
		if ncols > 5 && i%7 == 0 {
			out[5] = source.Value{Null: true} // every 7th note is NULL
		}
	}()
	for j := range out {
		switch {
		case j < len(vals):
			out[j] = source.Value{Text: vals[j]}
		default: // extra columns: varied widths so column sizing is exercised
			out[j] = source.Value{Text: fmt.Sprintf("r%d.c%d %s", i+1, j+1, strings.Repeat("x", (i+j)%9))}
		}
	}
	return out
}
